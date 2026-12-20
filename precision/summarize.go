package precision

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/precision/internal/rules"
)

// Pinned upstream model revisions and dataset SHA-256 digests.
var Revs = map[string]string{
	"8B":  "b968826d9c46dd6066d109eabc6255188de91218",
	"14B": "40c069824f4251a91eefaf281ebe4c544efd3e18",
}

const (
	JobsDigest  = "49028c9e2174da4a93e921d852239f136e37db2a9debc0b6ebd090e86d197963"
	ZerosDigest = "3c7f129edf4f8c37391fa16fb66f93aae6a44086868f046244291d652ece6327"
	MLXRev      = "545dc4251c05440727734bcd94334791f6ab0192"
)

var ModelNames = []string{"8b-bf16", "14b-bf16", "8b-4bit"}

// pyFloat marshals a float64 identically to Python json.dumps (always including a decimal point).
type pyFloat float64

func (f pyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		return []byte("0.0"), nil
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

// pyMean marshals an integer if exact, otherwise a Python-formatted float rounded to 3 decimals.
type pyMean struct {
	sum int
	n   int
}

func (m pyMean) MarshalJSON() ([]byte, error) {
	if m.n > 0 && m.sum%m.n == 0 {
		return []byte(strconv.Itoa(m.sum / m.n)), nil
	}
	return pyFloat(pyRound(float64(m.sum)/float64(m.n), 3)).MarshalJSON()
}

func pyRound(x float64, digits int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := new(big.Rat).SetFloat64(x)
	if r == nil {
		return x
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)), nil)
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(pow))
	num := new(big.Int).Set(scaled.Num())
	den := scaled.Denom()
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	cmp := new(big.Int).Lsh(rem, 1).Cmp(den)
	if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	out := new(big.Rat).SetFrac(q, pow)
	f, _ := out.Float64()
	return f
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type Label struct {
	Panel  string `json:"panel"`
	Index  int    `json:"index"`
	Counts []int  `json:"counts"`
	Best   int    `json:"best"`
	Actual int    `json:"actual"`
	Room   string `json:"room"`
	Needed *int   `json:"needed,omitempty"`
}

type predEntry struct {
	pick   int
	tokens int
	probs  [3]float64
	tie    bool
}

type batchLine struct {
	D  int         `json:"d"`
	I  []int       `json:"i"`
	MS float64     `json:"ms"`
	N  []int       `json:"n"`
	Z  [][]float64 `json:"z"`
}

type metaFields struct {
	Model    string `json:"model"`
	Batch    int    `json:"batch"`
	Inputs   string `json:"inputs"`
	Revision string `json:"revision"`
}

type SubsetSummary struct {
	N          int     `json:"n"`
	Correct    int     `json:"correct"`
	Leader     int     `json:"leader"`
	Loss       pyFloat `json:"loss"`
	MeanTokens pyMean  `json:"meanTokens"`
	Ties       int     `json:"ties"`
}

type CompareResult struct {
	Change   int     `json:"change"`
	P        pyFloat `json:"p"`
	Switches int     `json:"switches"`
}

type RowSummary struct {
	N          int            `json:"n"`
	Correct    int            `json:"correct"`
	Leader     int            `json:"leader"`
	Loss       pyFloat        `json:"loss"`
	MeanTokens pyMean         `json:"meanTokens"`
	Ties       int            `json:"ties"`
	Digits     int            `json:"digits"`
	MS         pyFloat        `json:"ms"`
	Batches    int            `json:"batches"`
	VsInteger  CompareResult  `json:"vsInteger"`
	Subset96   *SubsetSummary `json:"subset96,omitempty"`
	Padding    *SubsetSummary `json:"padding,omitempty"`
	VsPadding  *CompareResult `json:"vsPadding,omitempty"`
	Stress     []int          `json:"stress,omitempty"`
}

type ModelReport struct {
	Meta json.RawMessage `json:"meta"`
	Rows []RowSummary    `json:"rows"`
}

type VoteSummary struct {
	Correct int `json:"correct"`
	Leader  int `json:"leader"`
	Ties    int `json:"ties"`
}

type ArmSummary struct {
	Correct   int           `json:"correct"`
	Rank      int           `json:"rank"`
	VsTeacher CompareResult `json:"vsTeacher"`
}

type OrderedVotes struct {
	Large5 VoteSummary `json:"large5"`
	Large0 VoteSummary `json:"large0"`
	Peer5  VoteSummary `json:"peer5"`
}

type OrderedArms struct {
	Large5  ArmSummary `json:"large5"`
	Large0  ArmSummary `json:"large0"`
	Peer5   ArmSummary `json:"peer5"`
	Wrong   ArmSummary `json:"wrong"`
	Uniform ArmSummary `json:"uniform"`
	Bare    ArmSummary `json:"bare"`
	Counts  ArmSummary `json:"counts"`
	Counts2 ArmSummary `json:"counts2"`
}

type TransferSummary struct {
	Digest     string       `json:"digest"`
	Covered    int          `json:"covered"`
	Candidates int          `json:"candidates"`
	OneVote    int          `json:"oneVote"`
	Distinct   int          `json:"distinct"`
	Votes      OrderedVotes `json:"votes"`
	Arms       OrderedArms  `json:"arms"`
}

type Summary struct {
	Model8B  ModelReport     `json:"8b-bf16"`
	Model14B ModelReport     `json:"14b-bf16"`
	Model4B  ModelReport     `json:"8b-4bit"`
	Transfer TransferSummary `json:"transfer"`
}

type summarizer struct {
	root   string
	build  string
	labels []Label
}

func (s *summarizer) readModel(name string, zeros bool) (json.RawMessage, [6]map[int]predEntry, [6][]float64, error) {
	var preds [6]map[int]predEntry
	var times [6][]float64
	for d := 0; d < 6; d++ {
		preds[d] = make(map[int]predEntry)
	}
	suffix := ".jsonl"
	if zeros {
		suffix = "-zeros.jsonl"
	}
	raw, err := os.ReadFile(filepath.Join(s.root, "precision", "results", name+suffix))
	if err != nil {
		return nil, preds, times, err
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) < 2 {
		return nil, preds, times, fmt.Errorf("precision: empty log %s", name)
	}
	metaRaw := json.RawMessage(strings.TrimSpace(lines[0]))
	var meta metaFields
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		return nil, preds, times, err
	}
	srcName := "jobs.json"
	if zeros {
		srcName = "zeros.json"
	}
	srcBytes, err := os.ReadFile(filepath.Join(s.build, srcName))
	if err != nil {
		return nil, preds, times, err
	}
	if meta.Inputs != sha256Hex(srcBytes) {
		return nil, preds, times, fmt.Errorf("precision: inputs digest mismatch for %s", name)
	}
	small := name == "8b-4bit"
	expBatch, err := rules.BatchSize(small)
	if err != nil {
		return nil, preds, times, err
	}
	if uint64(meta.Batch) != expBatch {
		return nil, preds, times, fmt.Errorf("precision: batch %d != expected %d", meta.Batch, expBatch)
	}
	expectedModel := map[string]string{"8b-4bit": "mlx8", "8b-bf16": "8B", "14b-bf16": "14B"}[name]
	if meta.Model != expectedModel {
		return nil, preds, times, fmt.Errorf("precision: model %q != expected %q", meta.Model, expectedModel)
	}
	expRev := MLXRev
	if !small {
		expRev = Revs[expectedModel]
	}
	if meta.Revision != expRev {
		return nil, preds, times, fmt.Errorf("precision: revision mismatch for %s", name)
	}

	target := make(map[int]struct{})
	if small {
		for i := 0; i < 256; i++ {
			ok, err := rules.IsStudentCluster(uint64(i / 32))
			if err != nil {
				return nil, preds, times, err
			}
			if ok {
				target[i] = struct{}{}
			}
		}
	} else {
		limit := len(s.labels)
		if zeros {
			limit = 256
		}
		for i := 0; i < limit; i++ {
			target[i] = struct{}{}
		}
	}

	for _, line := range lines[1:] {
		var b batchLine
		if err := json.Unmarshal([]byte(line), &b); err != nil {
			return nil, preds, times, err
		}
		okBatch, err := rules.ValidBatch(uint64(b.D), uint64(len(b.I)), expBatch, b.MS > 0)
		if err != nil || !okBatch {
			return nil, preds, times, fmt.Errorf("precision: invalid batch in %s (d=%d len=%d ms=%v)", name, b.D, len(b.I), b.MS)
		}
		if len(b.I) != len(b.N) || len(b.I) != len(b.Z) {
			return nil, preds, times, fmt.Errorf("precision: mismatched batch lengths in %s", name)
		}
		maxIdx := b.I[0]
		for _, idx := range b.I[1:] {
			if idx > maxIdx {
				maxIdx = idx
			}
		}
		inGame, err := rules.IsGamePanel(uint64(maxIdx))
		if err != nil {
			return nil, preds, times, err
		}
		if inGame {
			times[b.D] = append(times[b.D], b.MS)
		}
		for k := range b.I {
			idx := b.I[k]
			toks := b.N[k]
			z := b.Z[k]
			allFinite := true
			for _, v := range z {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					allFinite = false
				}
			}
			_, seen := preds[b.D][idx]
			okRow, err := rules.ValidLogitRow(uint64(len(z)), allFinite, !seen)
			if err != nil || !okRow {
				return nil, preds, times, fmt.Errorf("precision: invalid logit row %d in %s", idx, name)
			}
			maxZ := z[0]
			pick := 0
			for j := 1; j < 3; j++ {
				if z[j] > maxZ {
					maxZ = z[j]
					pick = j
				}
			}
			tieCount := 0
			var exps [3]float64
			sumExp := 0.0
			for j := 0; j < 3; j++ {
				if z[j] == maxZ {
					tieCount++
				}
				exps[j] = math.Exp(z[j] - maxZ)
				sumExp += exps[j]
			}
			var probs [3]float64
			for j := 0; j < 3; j++ {
				probs[j] = exps[j] / sumExp
			}
			preds[b.D][idx] = predEntry{
				pick:   pick,
				tokens: toks,
				probs:  probs,
				tie:    tieCount > 1,
			}
		}
	}
	for d := 0; d < 6; d++ {
		if len(preds[d]) != len(target) {
			return nil, preds, times, fmt.Errorf("precision: %s d=%d count %d != %d", name, d, len(preds[d]), len(target))
		}
		for idx := range target {
			if _, ok := preds[d][idx]; !ok {
				return nil, preds, times, fmt.Errorf("precision: %s d=%d missing index %d", name, d, idx)
			}
		}
	}
	return metaRaw, preds, times, nil
}

func (s *summarizer) summarizeRows(rows map[int]predEntry, ids []int) SubsetSummary {
	sorted := append([]int(nil), ids...)
	sort.Ints(sorted)
	actual, leader, ties, tokSum := 0, 0, 0, 0
	lossSum := 0.0
	for _, i := range sorted {
		r := rows[i]
		lbl := s.labels[i]
		if r.pick == lbl.Actual {
			actual++
		}
		if r.pick == lbl.Best {
			leader++
		}
		lossSum += -math.Log(r.probs[lbl.Actual])
		tokSum += r.tokens
		if r.tie {
			ties++
		}
	}
	n := len(sorted)
	return SubsetSummary{
		N:          n,
		Correct:    actual,
		Leader:     leader,
		Loss:       pyFloat(pyRound(lossSum/float64(n), 5)),
		MeanTokens: pyMean{sum: tokSum, n: n},
		Ties:       ties,
	}
}

func (s *summarizer) compare(a, b map[int]predEntry, ids []int) (CompareResult, error) {
	var gains [16]int
	switches := 0
	for _, i := range ids {
		lbl := s.labels[i]
		roomNum, err := strconv.Atoi(lbl.Room[len(lbl.Room)-2:])
		if err != nil {
			return CompareResult{}, err
		}
		cluster := roomNum / 2
		if a[i].pick == lbl.Actual {
			gains[cluster]++
		}
		if b[i].pick == lbl.Actual {
			gains[cluster]--
		}
		if a[i].pick != b[i].pick {
			switches++
		}
	}
	total := 0
	for _, g := range gains {
		total += g
	}
	dist := map[int]int{0: 1}
	for _, x := range gains {
		nxt := make(map[int]int, len(dist)*2)
		for k, n := range dist {
			nxt[k-x] += n
			nxt[k+x] += n
		}
		dist = nxt
	}
	absTotal := total
	if absTotal < 0 {
		absTotal = -absTotal
	}
	extreme := 0
	for k, n := range dist {
		ak := k
		if ak < 0 {
			ak = -ak
		}
		if ak >= absTotal {
			extreme += n
		}
	}
	return CompareResult{
		Change:   total,
		P:        pyFloat(pyRound(float64(extreme)/65536.0, 6)),
		Switches: switches,
	}, nil
}

func medianFloat(vals []float64) float64 {
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2.0
}

func (s *summarizer) reportModel(name string, w io.Writer) (ModelReport, error) {
	meta, pred, times, err := s.readModel(name, false)
	if err != nil {
		return ModelReport{}, err
	}
	var zerosPred [6]map[int]predEntry
	hasZeros := name != "8b-4bit"
	if hasZeros {
		_, zerosPred, _, err = s.readModel(name, true)
		if err != nil {
			return ModelReport{}, err
		}
	}
	var game []int
	for i := range pred[0] {
		inGame, err := rules.IsGamePanel(uint64(i))
		if err != nil {
			return ModelReport{}, err
		}
		if inGame {
			game = append(game, i)
		}
	}
	sort.Ints(game)
	var subset96IDs []int
	for _, i := range game {
		ok, err := rules.IsStudentCluster(uint64(i / 32))
		if err != nil {
			return ModelReport{}, err
		}
		if ok {
			subset96IDs = append(subset96IDs, i)
		}
	}
	records := make([]RowSummary, 0, 6)
	for d := 0; d < 6; d++ {
		rows := pred[d]
		base := s.summarizeRows(rows, game)
		vsInt, err := s.compare(rows, pred[0], game)
		if err != nil {
			return ModelReport{}, err
		}
		rec := RowSummary{
			N:          base.N,
			Correct:    base.Correct,
			Leader:     base.Leader,
			Loss:       base.Loss,
			MeanTokens: base.MeanTokens,
			Ties:       base.Ties,
			Digits:     d,
			MS:         pyFloat(pyRound(medianFloat(times[d]), 3)),
			Batches:    len(times[d]),
			VsInteger:  vsInt,
		}
		if hasZeros {
			sub := s.summarizeRows(rows, subset96IDs)
			pad := s.summarizeRows(zerosPred[d], game)
			vsPad, err := s.compare(rows, zerosPred[d], game)
			if err != nil {
				return ModelReport{}, err
			}
			stress := make([]int, 6)
			for needed := 0; needed < 6; needed++ {
				groupCount := 0
				hits := 0
				for i := range rows {
					if s.labels[i].Needed != nil && *s.labels[i].Needed == needed {
						groupCount++
						if rows[i].pick == s.labels[i].Best {
							hits++
						}
					}
				}
				if groupCount != 48 {
					return ModelReport{}, fmt.Errorf("precision: stress group %d len %d != 48", needed, groupCount)
				}
				stress[needed] = hits
			}
			rec.Subset96 = &sub
			rec.Padding = &pad
			rec.VsPadding = &vsPad
			rec.Stress = stress
		}
		records = append(records, rec)
	}
	if w != nil {
		fmt.Fprintf(w, "%s digits / correct / rank / loss / tokens / batch ms / padded / stress\n", name)
		for _, r := range records {
			padStr := "None"
			if r.Padding != nil {
				padStr = strconv.Itoa(r.Padding.Correct)
			}
			fmt.Fprintf(w, "%d %d %d %v %v %v %s %v\n", r.Digits, r.Correct, r.Leader, r.Loss, r.MeanTokens, r.MS, padStr, r.Stress)
		}
	}
	return ModelReport{Meta: meta, Rows: records}, nil
}

type transferRow struct {
	I       int    `json:"i"`
	Support int    `json:"support"`
	Large5  string `json:"large5"`
	Wrong   string `json:"wrong"`
	Large0  string `json:"large0"`
	Peer5   string `json:"peer5"`
	Uniform string `json:"uniform"`
}

type transferFile struct {
	Digest string        `json:"digest"`
	Rows   []transferRow `json:"rows"`
}

type teacherData struct {
	Cells map[string][]int `json:"cells"`
}

type teacherLibrary struct {
	Teachers map[string]teacherData `json:"teachers"`
}

type queryEntry struct {
	Prefix string `json:"prefix"`
	Room   string `json:"room"`
}

type featureEntry struct {
	Plain string `json:"plain"`
}

func loadKeyedLogits(path string) (map[string]predEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	result := make(map[string]predEntry)
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		var tup []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tup); err != nil || len(tup) != 3 {
			return nil, fmt.Errorf("precision: malformed logit line in %s", path)
		}
		var key string
		var n int
		var z []float64
		if err := json.Unmarshal(tup[0], &key); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tup[1], &n); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tup[2], &z); err != nil {
			return nil, err
		}
		allFinite := true
		for _, v := range z {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				allFinite = false
			}
		}
		_, seen := result[key]
		okRow, err := rules.ValidLogitRow(uint64(len(z)), allFinite, !seen)
		if err != nil || !okRow {
			return nil, fmt.Errorf("precision: invalid keyed logit %s in %s", key, path)
		}
		pick := 0
		for j := 1; j < 3; j++ {
			if z[j] > z[pick] {
				pick = j
			}
		}
		result[key] = predEntry{pick: pick, tokens: n}
	}
	return result, nil
}

func (s *summarizer) transfer(w io.Writer) (TransferSummary, error) {
	folder := filepath.Join(s.build, "build")
	var data transferFile
	raw, err := os.ReadFile(filepath.Join(folder, "transfer.json"))
	if err != nil {
		return TransferSummary{}, err
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return TransferSummary{}, err
	}
	libBytes, err := os.ReadFile(filepath.Join(folder, data.Digest+".json"))
	if err != nil {
		return TransferSummary{}, err
	}
	if sha256Hex(libBytes) != data.Digest {
		return TransferSummary{}, fmt.Errorf("precision: library digest mismatch")
	}
	var library teacherLibrary
	if err := json.Unmarshal(libBytes, &library); err != nil {
		return TransferSummary{}, err
	}
	qBytes, err := os.ReadFile(filepath.Join(s.root, "build", "queries.json"))
	if err != nil {
		return TransferSummary{}, err
	}
	var queries []queryEntry
	if err := json.Unmarshal(qBytes, &queries); err != nil {
		return TransferSummary{}, err
	}
	pBytes, err := os.ReadFile(filepath.Join(folder, "prompts.json"))
	if err != nil {
		return TransferSummary{}, err
	}
	var tasks [][2]string
	if err := json.Unmarshal(pBytes, &tasks); err != nil {
		return TransferSummary{}, err
	}
	taskMap := make(map[string]string, len(tasks))
	for _, t := range tasks {
		if sha256Hex([]byte(t[1])) != t[0] {
			return TransferSummary{}, fmt.Errorf("precision: prompt digest mismatch %s", t[0])
		}
		taskMap[t[0]] = t[1]
	}
	student, err := loadKeyedLogits(filepath.Join(s.root, "precision", "results", "student.jsonl"))
	if err != nil {
		return TransferSummary{}, err
	}
	if len(student) != len(taskMap) {
		return TransferSummary{}, fmt.Errorf("precision: student logits count %d != %d", len(student), len(taskMap))
	}
	for k := range taskMap {
		if _, ok := student[k]; !ok {
			return TransferSummary{}, fmt.Errorf("precision: missing student logit %s", k)
		}
	}
	plain, err := loadKeyedLogits(filepath.Join(s.root, "results", "confirm", "logits.jsonl"))
	if err != nil {
		return TransferSummary{}, err
	}
	fBytes, err := os.ReadFile(filepath.Join(s.root, "build", "features.json"))
	if err != nil {
		return TransferSummary{}, err
	}
	var features []featureEntry
	if err := json.Unmarshal(fBytes, &features); err != nil {
		return TransferSummary{}, err
	}
	_, localPred, _, err := s.readModel("8b-4bit", false)
	if err != nil {
		return TransferSummary{}, err
	}
	ids := make([]int, 0, len(data.Rows))
	seenIDs := make(map[int]struct{}, len(data.Rows))
	oneVote := 0
	for _, r := range data.Rows {
		if _, dup := seenIDs[r.I]; dup {
			return TransferSummary{}, fmt.Errorf("precision: duplicate transfer row %d", r.I)
		}
		if _, ok := localPred[0][r.I]; !ok {
			return TransferSummary{}, fmt.Errorf("precision: transfer row %d not in local", r.I)
		}
		seenIDs[r.I] = struct{}{}
		ids = append(ids, r.I)
		if r.Support == 1 {
			oneVote++
		}
	}
	if len(ids) != 42 {
		return TransferSummary{}, fmt.Errorf("precision: expected 42 transfer rows, got %d", len(ids))
	}

	makeArm := func(pickKey func(transferRow) string) map[int]predEntry {
		m := make(map[int]predEntry, len(data.Rows))
		for _, r := range data.Rows {
			m[r.I] = student[pickKey(r)]
		}
		return m
	}
	armLarge5 := makeArm(func(r transferRow) string { return r.Large5 })
	armLarge0 := makeArm(func(r transferRow) string { return r.Large0 })
	armPeer5 := makeArm(func(r transferRow) string { return r.Peer5 })
	armWrong := makeArm(func(r transferRow) string { return r.Wrong })
	armUniform := makeArm(func(r transferRow) string { return r.Uniform })
	armBare := make(map[int]predEntry, len(ids))
	for _, i := range ids {
		armBare[i] = plain[features[i].Plain]
	}

	scoreArm := func(pred map[int]predEntry) (ArmSummary, error) {
		correct, rank := 0, 0
		for _, i := range ids {
			if pred[i].pick == s.labels[i].Actual {
				correct++
			}
			if pred[i].pick == s.labels[i].Best {
				rank++
			}
		}
		vs, err := s.compare(pred, armLarge5, ids)
		if err != nil {
			return ArmSummary{}, err
		}
		return ArmSummary{Correct: correct, Rank: rank, VsTeacher: vs}, nil
	}

	var arms OrderedArms
	if arms.Large5, err = scoreArm(armLarge5); err != nil {
		return TransferSummary{}, err
	}
	if arms.Large0, err = scoreArm(armLarge0); err != nil {
		return TransferSummary{}, err
	}
	if arms.Peer5, err = scoreArm(armPeer5); err != nil {
		return TransferSummary{}, err
	}
	if arms.Wrong, err = scoreArm(armWrong); err != nil {
		return TransferSummary{}, err
	}
	if arms.Uniform, err = scoreArm(armUniform); err != nil {
		return TransferSummary{}, err
	}
	if arms.Bare, err = scoreArm(armBare); err != nil {
		return TransferSummary{}, err
	}
	if arms.Counts, err = scoreArm(localPred[0]); err != nil {
		return TransferSummary{}, err
	}
	if arms.Counts2, err = scoreArm(localPred[2]); err != nil {
		return TransferSummary{}, err
	}

	scoreVotes := func(name string) (VoteSummary, error) {
		teacher := library.Teachers[name]
		direct, ties, rank := 0, 0, 0
		for _, i := range ids {
			q := queries[i]
			base, err := strconv.ParseInt(q.Prefix[len(q.Prefix)-2:], 3, 64)
			if err != nil {
				return VoteSummary{}, err
			}
			j := int(base) * 3
			counts := teacher.Cells[q.Room][j : j+3]
			pick := 0
			for k := 1; k < 3; k++ {
				if counts[k] > counts[pick] {
					pick = k
				}
			}
			maxC := counts[pick]
			tieCount := 0
			for _, v := range counts {
				if v == maxC {
					tieCount++
				}
			}
			if pick == s.labels[i].Actual {
				direct++
			}
			if pick == s.labels[i].Best {
				rank++
			}
			if tieCount > 1 {
				ties++
			}
		}
		return VoteSummary{Correct: direct, Leader: rank, Ties: ties}, nil
	}

	var votes OrderedVotes
	if votes.Large5, err = scoreVotes("large5"); err != nil {
		return TransferSummary{}, err
	}
	if votes.Large0, err = scoreVotes("large0"); err != nil {
		return TransferSummary{}, err
	}
	if votes.Peer5, err = scoreVotes("peer5"); err != nil {
		return TransferSummary{}, err
	}
	if w != nil {
		fmt.Fprintf(w, "Student %d of %d large5=%d counts2=%d\n", len(ids), len(localPred[0]), arms.Large5.Correct, arms.Counts2.Correct)
	}
	return TransferSummary{
		Digest:     data.Digest,
		Covered:    len(ids),
		Candidates: len(localPred[0]),
		OneVote:    oneVote,
		Distinct:   len(tasks),
		Votes:      votes,
		Arms:       arms,
	}, nil
}

// Summarize computes the precision benchmark summary from root (the memoria repo
// root) and writes build/precision/summary.json, returning the serialized JSON bytes.
func Summarize(root string, w io.Writer) ([]byte, error) {
	buildDir := filepath.Join(root, "build", "precision")
	lblBytes, err := os.ReadFile(filepath.Join(buildDir, "labels.json"))
	if err != nil {
		return nil, fmt.Errorf("precision: read labels: %w", err)
	}
	var labels []Label
	if err := json.Unmarshal(lblBytes, &labels); err != nil {
		return nil, fmt.Errorf("precision: decode labels: %w", err)
	}
	s := &summarizer{root: root, build: buildDir, labels: labels}
	var out Summary
	if out.Model8B, err = s.reportModel("8b-bf16", w); err != nil {
		return nil, err
	}
	if out.Model14B, err = s.reportModel("14b-bf16", w); err != nil {
		return nil, err
	}
	if out.Model4B, err = s.reportModel("8b-4bit", w); err != nil {
		return nil, err
	}
	if out.Transfer, err = s.transfer(w); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	outBytes := buf.Bytes()
	if err := os.WriteFile(filepath.Join(buildDir, "summary.json"), outBytes, 0o644); err != nil {
		return nil, err
	}
	return outBytes, nil
}
