package adaptive

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

// This retrospective diagnostic holds the active links and lexical ranking
// constant and removes only the bonus for routes between learned rooms.
// The modified reader exists only in this test and is never published.
func TestRecordedRoomBonus(t *testing.T) {
	for _, run := range []string{".", "paraphrase", "challenge"} {
		t.Run(run, func(t *testing.T) {
			root := filepath.Join("../lab/adapt", run)
			path := "trained"
			if run == "challenge" {
				path = "extended"
			}
			load := func(name string) []byte {
				b, err := os.ReadFile(filepath.Join(root, name))
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			var observations []struct {
				Mode, Reader, Question string
				Hits                   []catalog.Note
			}
			if err := json.Unmarshal(load("observed/reader.json"), &observations); err != nil {
				t.Fatal(err)
			}
			readers := map[string]*Reader{}
			changed, checked := 0, 0
			for _, o := range observations {
				if o.Mode == "fixed" || o.Mode == "flat" || o.Reader == "bridge" {
					continue
				}
				r := readers[o.Mode]
				if r == nil {
					c, err := engine.Load(bytes.NewReader(load(filepath.Join(path, o.Mode+".memoria"))))
					if err != nil {
						t.Fatal(err)
					}
					v, err := c.View("lab/adapt")
					if err != nil {
						t.Fatal(err)
					}
					r, err = Open(v, "lab/adapt")
					if err != nil {
						t.Fatal(err)
					}
					for _, edges := range r.adjacent {
						for i := range edges {
							edges[i].Boost = false
						}
					}
					readers[o.Mode] = r
				}
				hits, err := r.Search(o.Question, r.ids, 2)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(hits, o.Hits) {
					changed++
				}
				checked++
			}
			t.Logf("route bonus changed %d of %d ordered evidence lists", changed, checked)
			want := 288
			if run == "challenge" {
				want = 32
			}
			if checked != want || changed != 0 {
				t.Errorf("expected %d unchanged observations, got %d observations and %d changes", want, checked, changed)
			}
		})
	}
}
