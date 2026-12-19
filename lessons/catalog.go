// Package lessons is a read-only index of experimental findings. These
// aggregates never enter the bank as observed events or training examples.
package lessons

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/WillBeebe/memoria/lessons/internal/policy"
)

// Record contains no training cases or raw transcripts. Evidence and
// Protocol are paths relative to Source. Library is a reuse hint.
type Record struct {
	ID       string `json:"id"`
	Room     string `json:"room"`
	Status   string `json:"status"`
	Finding  string `json:"finding"`
	Library  string `json:"library,omitempty"`
	Source   string `json:"source"`
	Protocol string `json:"protocol,omitempty"`
	Evidence string `json:"evidence"`
	SHA256   string `json:"sha256"`
}

//go:embed records.json
var data []byte

var catalog = decode(data)

func decode(b []byte) []Record {
	var r []Record
	if err := json.Unmarshal(b, &r); err != nil {
		panic(err)
	}
	seen := make(map[string]bool)
	for _, v := range r {
		h, err := hex.DecodeString(v.SHA256)
		if err != nil || len(h) != sha256.Size || v.ID == "" || seen[v.ID] || v.Room == "" || v.Finding == "" ||
			!fs.ValidPath(v.Evidence) || v.Evidence == "." || (v.Protocol != "" && !fs.ValidPath(v.Protocol)) ||
			(v.Status != "Baseline" && v.Status != "Control" && v.Status != "Study" && v.Status != "Hold") ||
			(v.Source != "nectere" && v.Source != "memoria" && v.Source != "cogitamus") {
			panic("invalid embedded lesson " + v.ID)
		}
		seen[v.ID] = true
	}
	return r
}

// Find selects an exact room and a case-insensitive substring. Either filter
// can be empty. Returned values are independent copies, including failures.
func Find(room, term string) []Record {
	term = strings.ToLower(term)
	var out []Record
	for _, v := range catalog {
		if room != "" && room != v.Room {
			continue
		}
		if term == "" || strings.Contains(strings.ToLower(strings.Join([]string{v.ID, v.Room, v.Status, v.Finding, v.Library, v.Source, v.Protocol, v.Evidence}, " ")), term) {
			out = append(out, v)
		}
	}
	return out
}

type Use = policy.Use

const (
	Withhold  = policy.UseWithhold
	Study     = policy.UseStudy
	Compare   = policy.UseCompare
	Benchmark = policy.UseBenchmark
)

// Check looks up an immutable ID and checks its archived evidence against
// trusted local checkouts. A digest verifies the file, not the conclusion.
// Only Benchmark is an incumbent, and only on the named task in that room.
// No disposition grants permission to modify a live policy.
func Check(id, room string, roots map[string]fs.FS) (Use, error) {
	for _, v := range catalog {
		if id == v.ID {
			return check(v, room, roots[v.Source])
		}
	}
	return Withhold, fmt.Errorf("unknown lesson %q", id)
}

func check(v Record, room string, root fs.FS) (Use, error) {
	if root == nil {
		return Withhold, fmt.Errorf("missing checkout for %s", v.Source)
	}
	f, err := root.Open(v.Evidence)
	if err != nil {
		return Withhold, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return Withhold, err
	}
	if hex.EncodeToString(h.Sum(nil)) != v.SHA256 {
		return Withhold, errors.New("evidence digest mismatch")
	}
	use, err := policy.Reuse(true, room == v.Room, v.Status == "Baseline", v.Status == "Control", v.Status == "Study")
	if err != nil {
		return Withhold, err
	}
	return use, nil
}
