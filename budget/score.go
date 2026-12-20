package budget

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/WillBeebe/memoria/budget/internal/policy"
)

type CalibrationScores struct {
	Constant PyFloat `json:"constant"`
	Flat     PyFloat `json:"flat"`
	Trend    PyFloat `json:"trend"`
}

type CalibrationGroup struct {
	Count  int               `json:"count"`
	Misses int               `json:"misses"`
	Brier  CalibrationScores `json:"brier"`
	Mean   CalibrationScores `json:"mean"`
}

type CalibrationReport struct {
	Decline CalibrationGroup `json:"decline"`
	Even    CalibrationGroup `json:"even"`
	Improve CalibrationGroup `json:"improve"`
	All     CalibrationGroup `json:"all"`
}

func Calibration(predictions [72][3]float64, observed [72][2]int) CalibrationReport {
	group := func(keys []int) CalibrationGroup {
		count, misses := 0, 0
		for _, i := range keys {
			count += observed[i][0] + observed[i][1]
			misses += observed[i][1]
		}
		var brier [3]PyFloat
		var mean [3]PyFloat
		for j := 0; j < 3; j++ {
			lossTerms := make([]float64, 0, len(keys)*2)
			meanTerms := make([]float64, 0, len(keys))
			for _, i := range keys {
				p := predictions[i][j]
				for y := 0; y < 2; y++ {
					n := observed[i][y]
					d := p - float64(y)
					lossTerms = append(lossTerms, float64(n)*d*d)
				}
				meanTerms = append(meanTerms, float64(observed[i][0]+observed[i][1])*p)
			}
			brier[j] = PyRound(FSum(lossTerms)/float64(count), 9)
			mean[j] = PyRound(FSum(meanTerms)/float64(count), 8)
		}
		return CalibrationGroup{
			Count:  count,
			Misses: misses,
			Brier:  CalibrationScores{Constant: brier[0], Flat: brier[1], Trend: brier[2]},
			Mean:   CalibrationScores{Constant: mean[0], Flat: mean[1], Trend: mean[2]},
		}
	}
	stride := func(start int) []int {
		out := make([]int, 0, 24)
		for i := start; i < 72; i += 3 {
			out = append(out, i)
		}
		return out
	}
	allKeys := make([]int, 72)
	for i := 0; i < 72; i++ {
		allKeys[i] = i
	}
	return CalibrationReport{
		Decline: group(stride(0)),
		Even:    group(stride(1)),
		Improve: group(stride(2)),
		All:     group(allKeys),
	}
}

type ArmSummary struct {
	Hits            int      `json:"hits"`
	Total           int      `json:"total"`
	TargetProbes    int      `json:"targetProbes"`
	EarlyProbes     int      `json:"earlyProbes"`
	DecliningProbes int      `json:"decliningProbes"`
	Probes          int      `json:"probes"`
	Adopted         int      `json:"adopted"`
	Targets         int      `json:"targets"`
	MedianIfAdopted PyMedian `json:"medianIfAdopted"`
}

type FollowSummary struct {
	Hits            int      `json:"hits"`
	Total           int      `json:"total"`
	TargetProbes    int      `json:"targetProbes"`
	EarlyProbes     int      `json:"earlyProbes"`
	DecliningProbes int      `json:"decliningProbes"`
	Probes          int      `json:"probes"`
	Adopted         int      `json:"adopted"`
	Targets         int      `json:"targets"`
	MedianIfAdopted PyMedian `json:"medianIfAdopted"`
	BeforeTarget    int      `json:"beforeTarget"`
	BeforeProbes    int      `json:"beforeProbes"`
}

func Summarize(rows []ReplayResult, k int) ArmSummary {
	var hits, focus, declining int
	var times []int
	for _, r := range rows {
		hits += r.Hits
		focus += r.Focus
		declining += r.Declining
		times = append(times, r.Latencies...)
	}
	return ArmSummary{
		Hits:            hits,
		Total:           len(rows) * 768,
		TargetProbes:    focus,
		EarlyProbes:     len(rows) * 16 * k,
		DecliningProbes: declining,
		Probes:          len(rows) * 96 * k,
		Adopted:         len(times),
		Targets:         len(rows) * 2,
		MedianIfAdopted: ComputePyMedian(times),
	}
}

type Pair struct {
	A, B string
}

func Compare(samples [][256]byte, records map[string]map[string][]ReplayResult, selected []string, pairs []Pair) OrderedObject {
	hits := func(name string) [256]int {
		var out [256]int
		for i := 0; i < 256; i++ {
			s := 0
			for _, w := range selected {
				s += records[w][name][i].Hits
			}
			out[i] = s
		}
		return out
	}
	denom := float64(256 * len(selected) * 768)
	delta := func(one, two string) [3]PyFloat {
		h1, h2 := hits(one), hits(two)
		var diff [256]int
		totalDiff := 0
		for i := 0; i < 256; i++ {
			d := h1[i] - h2[i]
			diff[i] = d
			totalDiff += d
		}
		totals := make([]int, len(samples))
		for sIdx, indices := range samples {
			sum := 0
			for j := 0; j < 256; j++ {
				sum += diff[indices[j]]
			}
			totals[sIdx] = sum
		}
		sort.Ints(totals)
		return [3]PyFloat{
			PyRound(100.0*float64(totalDiff)/denom, 6),
			PyRound(100.0*float64(totals[249])/denom, 6),
			PyRound(100.0*float64(totals[9749])/denom, 6),
		}
	}

	if len(pairs) > 0 {
		out := make(OrderedObject, 0, len(pairs))
		for _, p := range pairs {
			out = append(out, KV{Key: p.A + "-" + p.B, Val: delta(p.A, p.B)})
		}
		return out
	}
	out := make(OrderedObject, 0, 16)
	for _, k := range []string{"1-", "2-"} {
		for _, m := range []string{"value", "risk", "valueFlat", "decline", "random", "qwen"} {
			out = append(out, KV{Key: k + m + "-cycle", Val: delta(k+m, k+"cycle")})
		}
		out = append(out, KV{Key: k + "value-flat", Val: delta(k+"value", k+"valueFlat")})
		out = append(out, KV{Key: k + "value-none", Val: delta(k+"value", "0-none")})
	}
	return out
}

func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

type ConditionReport struct {
	Metrics      OrderedObject `json:"metrics"`
	PairedPoints OrderedObject `json:"pairedPoints"`
}

type ScoreDigests struct {
	TrainBin  string `json:"train.bin"`
	ModelJSON string `json:"model.json"`
	EvalBin   string `json:"eval.bin"`
}

type ScoreOutput struct {
	Conditions  OrderedObject     `json:"conditions"`
	Calibration CalibrationReport `json:"calibration"`
	Digests     ScoreDigests      `json:"digests"`
}

func RunScore(root, curiosityBuildDir, curiosityPolicyLog string) ([]byte, error) {
	trained, err := AuditTraining(root)
	if err != nil {
		return nil, err
	}
	records, predictions, observed, err := AuditTest(root, curiosityBuildDir, curiosityPolicyLog, trained)
	if err != nil {
		return nil, err
	}
	samples := BootstrapSamples("memoria-budget-bootstrap-v1", 10000)
	arms := AllArms()
	condNames := append([]string{"all"}, Worlds...)
	conditions := make(OrderedObject, 0, len(condNames))
	for _, cond := range condNames {
		selected := Worlds
		if cond != "all" {
			selected = []string{cond}
		}
		metrics := make(OrderedObject, 0, len(arms))
		for _, arm := range arms {
			key := arm.Name()
			var rows []ReplayResult
			for _, w := range selected {
				rows = append(rows, records[w][key]...)
			}
			metrics = append(metrics, KV{Key: key, Val: Summarize(rows, arm.K)})
		}
		deltas := Compare(samples, records, selected, nil)
		conditions = append(conditions, KV{Key: cond, Val: ConditionReport{
			Metrics:      metrics,
			PairedPoints: deltas,
		}})
		fmt.Println(cond, "value minus cycle (pp)", deltas[0].Val)
	}
	trainSHA, err := fileSHA256(filepath.Join(root, "train.bin"))
	if err != nil {
		return nil, err
	}
	modelSHA, err := fileSHA256(filepath.Join(root, "model.json"))
	if err != nil {
		return nil, err
	}
	evalSHA, err := fileSHA256(filepath.Join(root, "eval.bin"))
	if err != nil {
		return nil, err
	}
	data := ScoreOutput{
		Conditions:  conditions,
		Calibration: Calibration(predictions, observed),
		Digests: ScoreDigests{
			TrainBin:  trainSHA,
			ModelJSON: modelSHA,
			EvalBin:   evalSHA,
		},
	}
	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	if err := os.WriteFile(filepath.Join(root, "score.json"), out, 0o644); err != nil {
		return nil, err
	}
	return out, nil
}

type FollowOutput struct {
	Conditions OrderedObject `json:"conditions"`
	Digest     string        `json:"digest"`
}

func RunFollow(root string) ([]byte, error) {
	followMethods := []string{"none", "cycle", "risk", "rise", "riskFlat", "optional", "sparse"}
	pairs := []Pair{
		{"rise", "risk"},
		{"risk", "riskFlat"},
		{"optional", "none"},
		{"optional", "sparse"},
		{"optional", "risk"},
		{"risk", "cycle"},
	}
	modelBytes, err := os.ReadFile(filepath.Join(root, "model.json"))
	if err != nil {
		return nil, err
	}
	scoreBytes, err := os.ReadFile(filepath.Join(root, "score.json"))
	if err != nil {
		return nil, err
	}
	var scoreDoc struct {
		Digests struct {
			ModelJSON string `json:"model.json"`
		} `json:"digests"`
	}
	if err := json.Unmarshal(scoreBytes, &scoreDoc); err != nil {
		return nil, err
	}
	mSum := sha256.Sum256(modelBytes)
	if hex.EncodeToString(mSum[:]) != scoreDoc.Digests.ModelJSON {
		return nil, fmt.Errorf("model.json digest mismatch against score.json")
	}
	var model ModelJSON
	if err := json.Unmarshal(modelBytes, &model); err != nil {
		return nil, err
	}
	predictions, ranks, err := Estimates(model.Cells)
	if err != nil {
		return nil, err
	}
	records := make(map[string]map[string][]ReplayResult, len(Worlds))
	for _, w := range Worlds {
		records[w] = make(map[string][]ReplayResult, len(followMethods))
		for _, m := range followMethods {
			records[w][m] = make([]ReplayResult, 0, 256)
		}
	}
	followPath := filepath.Join(root, "follow.bin")
	followBytes, err := os.ReadFile(followPath)
	if err != nil {
		return nil, err
	}
	expectedSize := 256 * len(Worlds) * len(followMethods) * 1280
	if len(followBytes) != expectedSize {
		return nil, fmt.Errorf("follow.bin size %d != %d", len(followBytes), expectedSize)
	}
	pos := 0
	for i := 0; i < 256; i++ {
		env := Environment("follow", i)
		refs := make(map[string][]byte, len(followMethods))
		for _, w := range Worlds {
			for _, m := range followMethods {
				log := followBytes[pos : pos+1280]
				pos += 1280
				if w == "stable" {
					refs[m] = log
				}
				k := 1
				if m == "none" {
					k = 0
				}
				opts := ReplayOpts{
					Ranks:    ranks,
					Forecast: &predictions,
				}
				if w == "silent" {
					opts.Stable = refs[m]
				}
				row, err := Replay(log, env, w, k, m, opts)
				if err != nil {
					return nil, fmt.Errorf("follow[%d][%s][%s]: %w", i, w, m, err)
				}
				records[w][m] = append(records[w][m], row)
			}
		}
	}
	samples := BootstrapSamples("memoria-budget-follow-bootstrap-v1", 10000)
	condNames := append([]string{"all"}, Worlds...)
	conditions := make(OrderedObject, 0, len(condNames))
	for _, cond := range condNames {
		selected := Worlds
		if cond != "all" {
			selected = []string{cond}
		}
		metrics := make(OrderedObject, 0, len(followMethods))
		for _, m := range followMethods {
			var rows []ReplayResult
			for _, w := range selected {
				rows = append(rows, records[w][m]...)
			}
			base := Summarize(rows, 1)
			var used, preFocus, before, early int
			for _, r := range rows {
				used += r.Used
				preFocus += r.PreFocus
				before += r.Before
				early += r.Early
			}
			metrics = append(metrics, KV{Key: m, Val: FollowSummary{
				Hits:            base.Hits,
				Total:           base.Total,
				TargetProbes:    base.TargetProbes,
				EarlyProbes:     early,
				DecliningProbes: base.DecliningProbes,
				Probes:          used,
				Adopted:         base.Adopted,
				Targets:         base.Targets,
				MedianIfAdopted: base.MedianIfAdopted,
				BeforeTarget:    preFocus,
				BeforeProbes:    before,
			}})
		}
		deltas := Compare(samples, records, selected, pairs)
		conditions = append(conditions, KV{Key: cond, Val: ConditionReport{
			Metrics:      metrics,
			PairedPoints: deltas,
		}})
		fmt.Println(cond, "rise minus risk (pp)", deltas[0].Val)
	}
	fSum := sha256.Sum256(followBytes)
	data := FollowOutput{
		Conditions: conditions,
		Digest:     hex.EncodeToString(fSum[:]),
	}
	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	if err := os.WriteFile(filepath.Join(root, "follow.json"), out, 0o644); err != nil {
		return nil, err
	}
	return out, nil
}

type horizonAudit struct {
	Trace    string            `json:"trace"`
	Worlds   []string          `json:"worlds"`
	Methods  []string          `json:"methods"`
	Steps    []int             `json:"steps"`
	Networks [][]horizonRunRow `json:"networks"`
	Daily    [][]int           `json:"daily"`
}

type horizonRunRow struct {
	Rows       [][4]int `json:"rows"`
	LateVisits int      `json:"lateVisits"`
}

type horizonNoneMetric struct {
	Progress       [][4]int `json:"progress"`
	Last1000Visits int      `json:"last1000Visits"`
}

type horizonArmMetric struct {
	Progress       [][4]int   `json:"progress"`
	Last1000Visits int        `json:"last1000Visits"`
	VsNone         [3]PyFloat `json:"vsNone"`
	FirstPositive  *int       `json:"firstPositive"`
	Lasting        *int       `json:"lasting"`
}

type horizonCondition struct {
	NetworkFutures int           `json:"networkFutures"`
	Metrics        OrderedObject `json:"metrics"`
	Contrasts      OrderedObject `json:"contrasts"`
	Curve          [][4]int      `json:"curve"`
}

type horizonOutput struct {
	Trace        string        `json:"trace"`
	Steps        []int         `json:"steps"`
	CurveColumns []string      `json:"curveColumns"`
	Columns      []string      `json:"columns"`
	Conditions   OrderedObject `json:"conditions"`
}

func RunHorizon(root, frozenDir string) ([]byte, error) {
	auditBytes, err := os.ReadFile(filepath.Join(root, "audit.json"))
	if err != nil {
		return nil, err
	}
	var data horizonAudit
	if err := json.Unmarshal(auditBytes, &data); err != nil {
		return nil, err
	}
	firstBytes, err := os.ReadFile(filepath.Join(frozenDir, "follow.json"))
	if err != nil {
		return nil, err
	}
	var first struct {
		Conditions map[string]struct {
			Metrics map[string]struct {
				Hits   int `json:"hits"`
				Probes int `json:"probes"`
			} `json:"metrics"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(firstBytes, &first); err != nil {
		return nil, err
	}
	if len(data.Networks) != 256 {
		return nil, fmt.Errorf("expected 256 networks, got %d", len(data.Networks))
	}
	for i, row := range data.Networks {
		if len(row) != 32 {
			return nil, fmt.Errorf("network %d: expected 32 slots, got %d", i, len(row))
		}
	}
	if len(data.Steps) == 0 || data.Steps[0] != 96 || data.Steps[len(data.Steps)-1] != 10000 {
		return nil, fmt.Errorf("unexpected horizon steps")
	}
	traceBytes, err := os.ReadFile(filepath.Join(root, "trace.txt"))
	if err != nil {
		return nil, err
	}
	if data.Trace != string(bytes.TrimSpace(traceBytes)) {
		return nil, fmt.Errorf("trace.txt mismatch")
	}

	samples := BootstrapSamples("memoria-budget-10000-bootstrap-v1", 10000)

	paired := func(a, b [256]int, n int) [3]PyFloat {
		var diff [256]int
		total := 0
		for i := 0; i < 256; i++ {
			d := a[i] - b[i]
			diff[i] = d
			total += d
		}
		draws := make([]int, len(samples))
		for sIdx, sample := range samples {
			s := 0
			for j := 0; j < 256; j++ {
				s += diff[sample[j]]
			}
			draws[sIdx] = s
		}
		sort.Ints(draws)
		denom := float64(n)
		return [3]PyFloat{
			PyRound(100.0*float64(total)/denom, 6),
			PyRound(100.0*float64(draws[249])/denom, 6),
			PyRound(100.0*float64(draws[9749])/denom, 6),
		}
	}

	crossings := func(a, b []int) (*int, *int) {
		gain := 0
		var firstPositive *int
		lastNonPositive := 96
		for idx := 0; idx < len(a); idx++ {
			t := idx + 1
			gain += a[idx] - b[idx]
			if t > 96 {
				if gain <= 0 {
					lastNonPositive = t
				} else if firstPositive == nil {
					v := t
					firstPositive = &v
				}
			}
		}
		var lasting *int
		if lastNonPositive < 10000 {
			v := lastNonPositive + 1
			lasting = &v
		}
		return firstPositive, lasting
	}

	anchors := make(map[int]struct{})
	for _, s := range data.Steps {
		anchors[s] = struct{}{}
	}
	for t := 96; t <= 200; t++ {
		anchors[t] = struct{}{}
	}
	for t := 210; t <= 1000; t += 10 {
		anchors[t] = struct{}{}
	}
	for t := 1100; t <= 10000; t += 100 {
		anchors[t] = struct{}{}
	}

	summarizeWorld := func(world string) (horizonCondition, [3]PyFloat, error) {
		var indices []int
		if world == "all" {
			indices = []int{0, 1, 2, 3}
		} else {
			found := -1
			for idx, w := range data.Worlds {
				if w == world {
					found = idx
					break
				}
			}
			if found < 0 {
				return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("unknown world %s", world)
			}
			indices = []int{found}
		}
		n := 256 * len(indices)
		hits := make(map[string][256]int, len(data.Methods))
		paths := make(map[string][]int, len(data.Methods))
		progressByMethod := make(map[string][][4]int, len(data.Methods))
		lateByMethod := make(map[string]int, len(data.Methods))

		for j, name := range data.Methods {
			slots := make([]int, len(indices))
			for idx, w := range indices {
				slots[idx] = w*8 + j
			}
			var methodHits [256]int
			for netIdx, row := range data.Networks {
				s := 0
				for _, sl := range slots {
					lastRow := row[sl].Rows[len(row[sl].Rows)-1]
					s += lastRow[0]
				}
				methodHits[netIdx] = s
			}
			hits[name] = methodHits

			path := make([]int, 10000)
			for _, sl := range slots {
				if len(data.Daily[sl]) != 10000 {
					return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("daily[%d] len=%d", sl, len(data.Daily[sl]))
				}
				for t := 0; t < 10000; t++ {
					path[t] += data.Daily[sl][t]
				}
			}
			paths[name] = path

			mode, err := policy.HorizonBudget(name == "none", name == "sparse", name == "stop96", name == "optional")
			if err != nil {
				return horizonCondition{}, [3]PyFloat{}, err
			}

			progress := make([][4]int, 0, len(data.Steps))
			for k, t := range data.Steps {
				var correct, focus, probes, adopted int
				for _, row := range data.Networks {
					for _, sl := range slots {
						e := row[sl].Rows[k]
						correct += e[0]
						focus += e[1]
						probes += e[2]
						adopted += e[3]
					}
				}
				pathSum := 0
				for u := 0; u < t; u++ {
					pathSum += path[u]
				}
				if pathSum != correct {
					return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("world %s %s step %d: path sum %d != %d", world, name, t, pathSum, correct)
				}
				if k == 0 {
					refName := name
					if name == "stop96" {
						refName = "risk"
					}
					ref := first.Conditions[world].Metrics[refName]
					if correct != ref.Hits || probes != ref.Probes {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("world %s %s step 96 mismatch against follow.json", world, name)
					}
				}
				switch mode {
				case policy.BudgetModeZero:
					if probes != 0 {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("none probes %d != 0", probes)
					}
				case policy.BudgetModeQuarter:
					if probes != ((t+3)/4)*n {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("sparse probes %d != %d", probes, ((t+3)/4)*n)
					}
				case policy.BudgetModeCap96:
					if probes != 96*n {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("stop96 probes %d != %d", probes, 96*n)
					}
				case policy.BudgetModeFull:
					if probes != t*n {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("%s probes %d != %d", name, probes, t*n)
					}
				case policy.BudgetModeOptional:
					if probes < n*((t+3)/4) || probes > n*t {
						return horizonCondition{}, [3]PyFloat{}, fmt.Errorf("optional probes %d out of range", probes)
					}
				}
				progress = append(progress, [4]int{correct, focus, probes, adopted})
			}
			lateSum := 0
			for _, row := range data.Networks {
				for _, sl := range slots {
					lateSum += row[sl].LateVisits
				}
			}
			progressByMethod[name] = progress
			lateByMethod[name] = lateSum
		}

		metrics := make(OrderedObject, 0, len(data.Methods))
		var riskVsNone [3]PyFloat
		for j, name := range data.Methods {
			if j == 0 {
				metrics = append(metrics, KV{Key: name, Val: horizonNoneMetric{
					Progress:       progressByMethod[name],
					Last1000Visits: lateByMethod[name],
				}})
				continue
			}
			vsNone := paired(hits[name], hits["none"], n*80000)
			if name == "risk" {
				riskVsNone = vsNone
			}
			fp, last := crossings(paths[name], paths["none"])
			metrics = append(metrics, KV{Key: name, Val: horizonArmMetric{
				Progress:       progressByMethod[name],
				Last1000Visits: lateByMethod[name],
				VsNone:         vsNone,
				FirstPositive:  fp,
				Lasting:        last,
			}})
		}

		contrasts := OrderedObject{
			{Key: "risk-cycle", Val: paired(hits["risk"], hits["cycle"], n*80000)},
			{Key: "stop96-risk", Val: paired(hits["stop96"], hits["risk"], n*80000)},
			{Key: "risk-rise", Val: paired(hits["risk"], hits["rise"], n*80000)},
		}

		var totals [3]int
		var curve [][4]int
		pNone, pRisk, pStop := paths["none"], paths["risk"], paths["stop96"]
		for idx := 0; idx < 10000; idx++ {
			t := idx + 1
			totals[0] += pNone[idx]
			totals[1] += pRisk[idx]
			totals[2] += pStop[idx]
			if _, ok := anchors[t]; ok {
				curve = append(curve, [4]int{t, totals[0], totals[1], totals[2]})
			}
		}
		return horizonCondition{
			NetworkFutures: n,
			Metrics:        metrics,
			Contrasts:      contrasts,
			Curve:          curve,
		}, riskVsNone, nil
	}

	condNames := append([]string{"all"}, data.Worlds...)
	conditions := make(OrderedObject, 0, len(condNames))
	riskNotes := make([][3]PyFloat, 0, len(condNames))
	for _, w := range condNames {
		c, rv, err := summarizeWorld(w)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, KV{Key: w, Val: c})
		riskNotes = append(riskNotes, rv)
	}
	res := horizonOutput{
		Trace:        data.Trace,
		Steps:        data.Steps,
		CurveColumns: []string{"round", "none", "risk", "stop96"},
		Columns:      []string{"hits", "markedHits", "probes", "everAdopted"},
		Conditions:   conditions,
	}
	out, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	if err := os.WriteFile(filepath.Join(root, "score.json"), out, 0o644); err != nil {
		return nil, err
	}
	for i, w := range condNames {
		fmt.Println(w, "risk minus none (pp)", riskNotes[i])
	}
	return out, nil
}
