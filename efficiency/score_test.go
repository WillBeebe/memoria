package efficiency

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/WillBeebe/memoria/efficiency/internal/policy"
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
		kind   policy.TimingKind
	}{
		{policy.EndingReturn, 8, policy.TimingKindDelay},
		{policy.EndingStay, 0, policy.TimingKindNoTiming},
		{policy.EndingPartial, 5, policy.TimingKindDelay},
		{policy.EndingEcho, 8, policy.TimingKindWithdraw},
		{policy.EndingQuiet, 1, policy.TimingKindDelay},
	}
	for _, tc := range cases {
		got, err := policy.ExpectedTargets(tc.ending)
		if err != nil || got != tc.want {
			t.Fatalf("ExpectedTargets(%v) = %d, %v want %d", tc.ending, got, err, tc.want)
		}
		tk, err := policy.ClassifyTiming(tc.ending)
		if err != nil || tk != tc.kind {
			t.Fatalf("TimingKind(%v) = %v, %v want %v", tc.ending, tk, err, tc.kind)
		}
	}
	if ok, err := policy.Safe(true, true); err != nil || !ok {
		t.Fatalf("Safe = %v, %v", ok, err)
	}
	if ok, err := policy.TargetPassed(true, true, true); err != nil || !ok {
		t.Fatalf("TargetPassed = %v, %v", ok, err)
	}
	if v, err := policy.ClassifyVerdict(true, true, true); err != nil || v != policy.VerdictTargetAndNear {
		t.Fatalf("ClassifyVerdict = %v, %v", v, err)
	}
	if v, err := policy.ClassifyVerdict(false, false, true); err != nil || v != policy.VerdictFail {
		t.Fatalf("ClassifyVerdict(fail) = %v, %v", v, err)
	}
}

func TestSubPyNumAndRound(t *testing.T) {
	a := PyNum{Int: 14, IsFloat: false}
	b := PyNum{Int: 1, IsFloat: false}
	d := subPyNum(a, b)
	if d.IsFloat || d.Int != 13 {
		t.Fatalf("int - int = %+v", d)
	}
	c := PyNum{Float: 13.0, IsFloat: true}
	df := subPyNum(c, b)
	if !df.IsFloat || df.Float != 12.0 {
		t.Fatalf("float - int = %+v", df)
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
	// Build a minimal valid 128-network audit fixture with fixed16 and fixed128 policies.
	var sb bytes.Buffer
	sb.WriteString(`{"policies":{"fixed16":{"peers":16,"high":16384,"continuous":true,"gated":true},"fixed128":{"peers":128,"high":16384,"continuous":true,"gated":true}},"names":["return","stay","partial","echo","quiet"],"rows":[`)
	for i := 0; i < 128; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"seed":`)
		sb.WriteString(strconv.Itoa(190000 + i))
		sb.WriteString(`,"trace":"t`)
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString(`",`)
		for pi, pid := range []struct {
			id    string
			peers int
			d     int
		}{{"fixed16", 16, 100}, {"fixed128", 128, 80}} {
			if pi > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(`"` + pid.id + `":{`)
			for ei, e := range []struct {
				name string
				exp  int
			}{{"return", 8}, {"stay", 0}, {"partial", 5}, {"echo", 8}, {"quiet", 1}} {
				if ei > 0 {
					sb.WriteByte(',')
				}
				tasks := 10000 * pid.peers
				early := 19 * pid.peers
				sb.WriteString(`"` + e.name + `":{"hits":50000,"earlyHits":100,"afterHits":5000,"unrelated":1000,"unrelatedOn":10,"possible":` +
					strconv.Itoa(e.exp) + `,"initial":` + strconv.Itoa(e.exp) + `,"apart":` + strconv.Itoa(e.exp) +
					`,"direct":` + strconv.Itoa(e.exp) + `,"strict":` + strconv.Itoa(e.exp) +
					`,"stale":` + strconv.Itoa(8-e.exp) + `,"stale20":0,"staleEver":0,"staleRounds":0,"overrideEver":0,"overrideRounds":0` +
					`,"tasks":` + strconv.Itoa(tasks) + `,"earlyTasks":` + strconv.Itoa(early) +
					`,"boosted":0,"max":` + strconv.Itoa(pid.peers))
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
		t.Fatalf("expected fixed128 target=true in output")
	}
	if !bytes.Contains(out, []byte(`"near": true`)) {
		t.Fatalf("expected fixed128 near=true in output")
	}
}

func TestScoreRejectsInvalidAudit(t *testing.T) {
	if _, err := Score([]byte(`{"names":[],"policies":{},"rows":[]}`), nil); err == nil {
		t.Fatal("expected error for invalid audit")
	}
}

func TestScoreMatchesResultsWhenAuditPresent(t *testing.T) {
	auditPath := filepath.Join("..", "build", "efficiency", "audit.json")
	raw, err := os.ReadFile(auditPath)
	if os.IsNotExist(err) {
		t.Skip("build/efficiency/audit.json not generated")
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
