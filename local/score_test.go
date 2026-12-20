package local

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/WillBeebe/memoria/local/internal/policy"
)

func TestPolicySourceSHA256(t *testing.T) {
	raw, err := os.ReadFile("policy.fari")
	if err != nil {
		t.Fatalf("read policy.fari: %v", err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != policy.SourceSHA256 {
		t.Fatalf("policy_gen.go out of sync: policy.fari=%s SourceSHA256=%s", got, policy.SourceSHA256)
	}
}

func TestPolicyRules(t *testing.T) {
	cases := []struct {
		ending policy.Ending
		want   uint64
		kind   policy.DelayKind
	}{
		{policy.EndingReturn, 8, policy.DelayKindDelay},
		{policy.EndingStay, 0, policy.DelayKindNoDelay},
		{policy.EndingPartial, 5, policy.DelayKindDelay},
		{policy.EndingEcho, 8, policy.DelayKindWithdraw},
		{policy.EndingQuiet, 1, policy.DelayKindDelay},
		{policy.EndingIsolated, 1, policy.DelayKindDelay},
		{policy.EndingApart, 0, policy.DelayKindNoDelay},
	}
	for _, tc := range cases {
		got, err := policy.ExpectedTargets(tc.ending)
		if err != nil || got != tc.want {
			t.Fatalf("ExpectedTargets(%v) = %d, %v want %d", tc.ending, got, err, tc.want)
		}
		dk, err := policy.ClassifyDelay(tc.ending)
		if err != nil || dk != tc.kind {
			t.Fatalf("DelayKind(%v) = %v, %v want %v", tc.ending, dk, err, tc.kind)
		}
	}
	if pk, err := policy.ClassifyPolicy(true, false); err != nil || pk != policy.PolicyKindSparse {
		t.Fatalf("PolicyKind(sparse) = %v, %v", pk, err)
	}
	if pk, err := policy.ClassifyPolicy(false, true); err != nil || pk != policy.PolicyKindBurst {
		t.Fatalf("PolicyKind(burst) = %v, %v", pk, err)
	}
	if pk, err := policy.ClassifyPolicy(false, false); err != nil || pk != policy.PolicyKindFixed {
		t.Fatalf("PolicyKind(fixed) = %v, %v", pk, err)
	}
	if ok, err := policy.SafeControls(true, true, true); err != nil || !ok {
		t.Fatalf("SafeControls = %v, %v", ok, err)
	}
	if ok, err := policy.TargetPassed(true, true, true, true, true, true); err != nil || !ok {
		t.Fatalf("TargetPassed = %v, %v", ok, err)
	}
	if ok, err := policy.TargetPassed(true, false, true, true, true, true); err != nil || ok {
		t.Fatalf("TargetPassed(over budget) = %v, %v", ok, err)
	}
}

func TestMT19937GoldenVectors(t *testing.T) {
	want := []int{27, 118, 20, 3, 82, 103, 46, 102, 46, 89, 45, 70, 73, 19, 87, 77, 17, 65, 65, 108}
	rng := newPyRandomInt(2027)
	for i, w := range want {
		got := rng.randBelow(128)
		if got != w {
			t.Fatalf("draw[%d] = %d, want %d", i, got, w)
		}
	}
}

func TestScoreSynthetic(t *testing.T) {
	var sb bytes.Buffer
	sb.WriteString(`{"policies":{"local":{"low":10,"peak":128},"global":{"peers":32,"burst":{"peak":96,"opening":512}},"fixed128":{"peers":128}},"names":["return","stay","partial","echo","quiet","isolated","apart"],"rows":[`)
	for i := 0; i < 128; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"seed":` + strconv.Itoa(210000+i) + `,"trace":"t` + strconv.Itoa(i) + `",`)
		for pi, pid := range []struct {
			id     string
			sparse bool
			peers  int
			d      int
		}{{"local", true, 10, 75}, {"global", false, 32, 80}, {"fixed128", false, 128, 80}} {
			if pi > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(`"` + pid.id + `":{`)
			for ei, e := range []struct {
				name string
				exp  int
			}{{"return", 8}, {"stay", 0}, {"partial", 5}, {"echo", 8}, {"quiet", 1}, {"isolated", 1}, {"apart", 0}} {
				if ei > 0 {
					sb.WriteByte(',')
				}
				tasks := 10000 * pid.peers
				early := 19 * pid.peers
				signs := 8 * tasks
				earlySigns := 8 * early
				sb.WriteString(`"` + e.name + `":{"hits":50000,"earlyHits":100,"afterHits":5000,"unrelated":1000,"unrelatedOn":10,"possible":` +
					strconv.Itoa(e.exp) + `,"initial":` + strconv.Itoa(e.exp) + `,"apart":` + strconv.Itoa(e.exp) +
					`,"direct":` + strconv.Itoa(e.exp) + `,"strict":` + strconv.Itoa(e.exp) +
					`,"stale":` + strconv.Itoa(8-e.exp) + `,"stale20":0,"staleEver":0,"staleRounds":0,"overrideEver":0,"overrideRounds":0` +
					`,"tasks":` + strconv.Itoa(tasks) + `,"earlyTasks":` + strconv.Itoa(early) +
					`,"signs":` + strconv.Itoa(signs) + `,"earlySigns":` + strconv.Itoa(earlySigns) +
					`,"all":0,"any":0,"endpoints":0`)
				if pid.sparse {
					sb.WriteString(`,"alerts":0,"earlyAll":0,"earlyAwake":0,"lateTasks":10000,"lateSigns":80000,"max":10`)
				} else {
					sb.WriteString(`,"boosted":0,"max":` + strconv.Itoa(pid.peers))
				}
				if e.name == "echo" {
					sb.WriteString(`,"withdraw":[`)
					for k := 0; k < e.exp; k++ {
						if k > 0 {
							sb.WriteByte(',')
						}
						sb.WriteString(strconv.Itoa(pid.d))
					}
					sb.WriteByte(']')
				} else if e.exp > 0 {
					sb.WriteString(`,"delay":[`)
					for k := 0; k < e.exp; k++ {
						if k > 0 {
							sb.WriteByte(',')
						}
						sb.WriteString(strconv.Itoa(pid.d))
					}
					sb.WriteByte(']')
				}
				sb.WriteByte('}')
			}
			sb.WriteByte('}')
		}
		sb.WriteByte('}')
	}
	sb.WriteString(`]}`)

	out, err := Score(sb.Bytes(), nil)
	if err != nil {
		t.Fatalf("synthetic Score failed: %v", err)
	}
	if !bytes.Contains(out, []byte(`"target": true`)) {
		t.Fatalf("expected local target=true in output")
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, err := Score([]byte(`{"names":[],"policies":{},"rows":[]}`), nil); err == nil {
		t.Fatal("expected error for invalid audit")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	auditPath := filepath.Join("..", "build", "local", "audit.json")
	raw, err := os.ReadFile(auditPath)
	if os.IsNotExist(err) {
		t.Skip("build/local/audit.json not generated")
	}
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	got, err := Score(raw, nil)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	want, err := os.ReadFile(filepath.Join("results", "score.json"))
	if err != nil {
		t.Fatalf("read results/score.json: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("score.json differs from results/score.json (got %d bytes, want %d bytes)", len(got), len(want))
	}
}
