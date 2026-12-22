package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/WillBeebe/memoria/engine/catalog"
)

// This two-note fixture deliberately separates the independent fixed links
// from the trained chain. The transfer panel never enters the headline.
func toy() details {
	d := details{Notes: []catalog.Note{{ID: "a", Text: "</script><script>"}, {ID: "b", Text: "blue"}}}
	for _, mode := range modes {
		s := snapshot{counts: counts{Mode: mode}, Groups: []catalog.Group{{Name: "one", IDs: []string{"a", "b"}}}}
		if mode != "flat" {
			s.Links = []link{{A: "a", B: "b", Kind: "name", Confirmed: mode != "fixed"}}
		}
		if mode == "step2" {
			s.Links[0].A, s.Links[0].B = "b", "a"
			s.Groups = []catalog.Group{{Name: "one", IDs: []string{"a"}}, {Name: "two", IDs: []string{"b"}}}
		}
		d.Snapshots = append(d.Snapshots, s)
		d.Summaries = append(d.Summaries, summary{Mode: mode, Panel: 0, Joins: 4})
		for i := 1; i <= 5; i++ {
			v := summary{Mode: mode, Panel: i, Joins: 1}
			if mode == fmt.Sprintf("step%d", i) || i == 5 {
				v.JoinCited = 1
			}
			d.Summaries = append(d.Summaries, v)
			d.Rows = append(d.Rows, row{Mode: mode, reference: reference{Panel: i, Question: "Shade?", Expected: "blue", Sources: []string{"a", "b"}}})
		}
	}
	return d
}

func TestChronologicalAndChanges(t *testing.T) {
	d := toy()
	r, err := prepare(d)
	if err != nil {
		t.Fatal(err)
	}
	if r.Headline.Chronological != 4 || r.Headline.Flat != 0 || r.Headline.Joins != 4 {
		t.Fatal(r.Headline)
	}
	if g := r.Graphs["step1"]; g.Added != 1 || !g.Links[0].ConfirmedNow {
		t.Fatal("fixed leaked into wave 1")
	}
	g := r.Graphs["step2"]
	if g.Added != 0 || g.Links[0].ConfirmedNow || g.Nodes["b"].Previous != "one" || g.Nodes["b"].Room != "two" {
		t.Fatal("incorrect neighbor or room history")
	}
	d.Rows = d.Rows[1:]
	if _, err := prepare(d); err == nil {
		t.Fatal("accepted unpaired answers")
	}
}

func TestMatchedWording(t *testing.T) {
	d := toy()
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	other := toy()
	other.Snapshots[3].Links = nil
	for i := range other.Rows {
		other.Rows[i].Question = "What color?"
	}
	alternate, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	var page bytes.Buffer
	if err := render(&page, bytes.NewReader(data), bytes.NewReader(alternate), nil); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(page.Bytes(), []byte("</script><script>")) || !bytes.Contains(page.Bytes(), []byte("What color?")) {
		t.Fatal("unsafe or missing second wording")
	}
	other.Snapshots[1].Links = nil
	s, err := prepare(other)
	if err != nil {
		t.Fatal(err)
	}
	r, err := prepare(d)
	if err != nil {
		t.Fatal(err)
	}
	if compare(r, s) == nil {
		t.Fatal("mismatched fixed graph")
	}
}
