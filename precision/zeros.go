package precision

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/WillBeebe/memoria/precision/internal/rules"
)

var pctRE = regexp.MustCompile(`(\d+)%`)

// PadZeros creates the formatting-control zeros.json next to jobsPath by padding
// rounded integer percentages from the first 256 game-panel rows with fixed
// trailing zeroes (0..5 decimal places). Returns the SHA-256 hex digest of the
// written file.
func PadZeros(jobsPath string) (string, error) {
	raw, err := os.ReadFile(jobsPath)
	if err != nil {
		return "", fmt.Errorf("precision: read %s: %w", jobsPath, err)
	}
	var data [][]string
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", fmt.Errorf("precision: decode %s: %w", jobsPath, err)
	}
	if len(data) != 544 {
		return "", fmt.Errorf("precision: expected 544 job rows, got %d", len(data))
	}
	padded := make([][]string, 0, 256)
	for i, variants := range data {
		inGame, err := rules.IsGamePanel(uint64(i))
		if err != nil {
			return "", err
		}
		if !inGame {
			break
		}
		if len(variants) == 0 {
			return "", fmt.Errorf("precision: empty variant row %d", i)
		}
		base := variants[0]
		row := make([]string, 6)
		for d := 0; d < 6; d++ {
			suffix := "%"
			if d > 0 {
				suffix = "." + strings.Repeat("0", d) + "%"
			}
			row[d] = pctRE.ReplaceAllString(base, "${1}"+suffix)
		}
		padded = append(padded, row)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(padded); err != nil {
		return "", fmt.Errorf("precision: encode zeros: %w", err)
	}
	outBytes := buf.Bytes()
	outPath := filepath.Join(filepath.Dir(jobsPath), "zeros.json")
	if err := os.WriteFile(outPath, outBytes, 0o644); err != nil {
		return "", fmt.Errorf("precision: write %s: %w", outPath, err)
	}
	sum := sha256.Sum256(outBytes)
	return hex.EncodeToString(sum[:]), nil
}
