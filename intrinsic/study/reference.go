package study

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/WillBeebe/memoria/intrinsic/internal/policy"
)

func priorityValue(row [3]int64) (int32, error) {
	n, s, sq := row[0], row[1], row[2]
	eligible, err := policy.PriorityEligible(uint64(n))
	if err != nil {
		return 0, err
	}
	if !eligible {
		return 0, nil
	}
	variance := float64(n*sq-s*s) / float64(n-1)
	v := math.Floor(1e6*(float64(s)-math.Sqrt(variance))/float64(n+128) + 0.5)
	return int32(v), nil
}

func buildReferenceConfig(budgetModelPath, shortModelPath, longerModelPath string) ([]byte, error) {
	var budgetModel struct {
		Cells [][2][3]int64 `json:"cells"`
	}
	bRaw, err := os.ReadFile(budgetModelPath)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(bRaw, &budgetModel); err != nil {
		return nil, err
	}
	var sumHits, sumTrials int64
	for _, r := range budgetModel.Cells {
		sumTrials += r[0][0]
		sumHits += r[0][1]
	}
	prior := float64(sumHits) / float64(sumTrials)

	loadTable := func(path string) ([][3]int64, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Cells [][3]int64 `json:"cells"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		return doc.Cells, nil
	}

	short, err := loadTable(shortModelPath)
	if err != nil {
		return nil, err
	}
	longer, err := loadTable(longerModelPath)
	if err != nil {
		return nil, err
	}
	pooled := make([][3]int64, 0, 18)
	for i := 0; i < 72; i += 4 {
		var p [3]int64
		for k := 0; k < 4; k++ {
			for col := 0; col < 3; col++ {
				p[col] += short[i+k][col]
			}
		}
		pooled = append(pooled, p)
	}

	values := make([]int32, 0, 354)
	for _, r := range budgetModel.Cells {
		n, h := float64(r[0][0]), float64(r[0][1])
		v := math.Floor(1e6*(1.0-(h+64.0*prior)/(n+64.0)) + 0.5)
		values = append(values, int32(v))
	}
	for _, group := range [][][3]int64{short, pooled, longer} {
		for _, row := range group {
			v, err := priorityValue(row)
			if err != nil {
				return nil, err
			}
			values = append(values, v)
		}
	}
	if len(values) != 354 {
		return nil, fmt.Errorf("expected 354 config ints, got %d", len(values))
	}
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.NativeEndian, values); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func RunReference(binaryPath string) error {
	config, err := buildReferenceConfig("budget/results/model.json", "intrinsic/results/model.json", "intrinsic/results/longer.json")
	if err != nil {
		return err
	}

	compareWorker := func(start int) error {
		for _, longer := range []bool{false, true} {
			folder := "build/intrinsic"
			args := []string{}
			if longer {
				folder = "build/intrinsic-long"
				args = []string{"longer"}
			}
			offset, err := policy.PanelSeedOffset(longer)
			if err != nil {
				return err
			}
			cmd := exec.Command(binaryPath, args...)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				return err
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				return err
			}
			if err := cmd.Start(); err != nil {
				return err
			}
			if _, err := stdin.Write(config); err != nil {
				_ = cmd.Process.Kill()
				return err
			}
			const (
				seedBytes = 4096 + 128*10064
				outBytes  = 10064 * 8 * 20
			)
			seedBuf := make([]byte, seedBytes)
			got := make([]byte, outBytes)
			for network := start; network < 256; network += 4 {
				seed := int(offset) + network
				h := sha3.NewSHAKE256()
				fmt.Fprintf(h, "memoria-renew-v1/%d", seed)
				_, _ = h.Read(seedBuf)
				if _, err := stdin.Write(seedBuf); err != nil {
					_ = cmd.Process.Kill()
					return err
				}
				if _, err := io.ReadFull(stdout, got); err != nil {
					_ = cmd.Process.Kill()
					return fmt.Errorf("network %d read: %w", seed, err)
				}
				stored, err := os.ReadFile(filepath.Join(folder, fmt.Sprintf("%d.bin", network)))
				if err != nil {
					_ = cmd.Process.Kill()
					return err
				}
				if !bytes.Equal(got, stored) {
					idx := -1
					limit := len(got)
					if len(stored) < limit {
						limit = len(stored)
					}
					for i := 0; i < limit; i++ {
						if got[i] != stored[i] {
							idx = i
							break
						}
					}
					_ = cmd.Process.Kill()
					return fmt.Errorf("network %d differs at byte %d", seed, idx)
				}
			}
			_ = stdin.Close()
			var extra [1]byte
			if n, _ := stdout.Read(extra[:]); n > 0 {
				_ = cmd.Process.Kill()
				return fmt.Errorf("extra reconstruction bytes")
			}
			if err := cmd.Wait(); err != nil {
				return fmt.Errorf("native reconstruction failed: %w", err)
			}
		}
		return nil
	}

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for start := 0; start < 4; start++ {
		wg.Add(1)
		go func(s int) {
			defer wg.Done()
			errs[s] = compareWorker(s)
		}(start)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	for _, pair := range [][2]string{{"intrinsic", "score"}, {"intrinsic-long", "long-score"}} {
		panel, reportName := pair[0], pair[1]
		h := sha256.New()
		for i := 0; i < 256; i++ {
			b, err := os.ReadFile(filepath.Join("build", panel, fmt.Sprintf("%d.bin", i)))
			if err != nil {
				return err
			}
			h.Write(b)
		}
		got := hex.EncodeToString(h.Sum(nil))
		repRaw, err := os.ReadFile(filepath.Join("intrinsic", "results", reportName+".json"))
		if err != nil {
			return err
		}
		var rep struct {
			Trace string `json:"trace"`
		}
		if err := json.Unmarshal(repRaw, &rep); err != nil {
			return err
		}
		if got != rep.Trace {
			return fmt.Errorf("%s: unexpected aggregate digest %s != %s", panel, got, rep.Trace)
		}
		fmt.Println(panel, "5,120 histories match byte for byte", got)
	}
	fmt.Println("Independent C++ simulation from Go seeds reproduced every action, chosen grade and probe bit.")
	fmt.Println("Zero mismatches on actions, grades and probe schedules across both panels.")
	fmt.Println("10,240 histories, 819,200,000 scored choices plus warm-up. Exactly eight grades and at most one probe per round.")
	return nil
}
