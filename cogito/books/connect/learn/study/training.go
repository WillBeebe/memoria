package study

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/WillBeebe/memoria/cogito/association"
	"github.com/WillBeebe/memoria/cogito/books/connect/ask"
	"github.com/WillBeebe/memoria/cogito/books/connect/learn"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/reliability"
	"github.com/WillBeebe/memoria/engine"
)

type Training struct {
	Cases   []Practice
	Records []association.Record
	Queries learn.Batch
	Fold    [5]association.Vocabulary
	Books   map[int]bool
}

func Prepare() (Training, error) {
	return prepare(true)
}

// PrepareCounts repeats the calibration with no model writer calls or receipts.
func PrepareCounts() (Training, error) {
	return prepare(false)
}

func prepare(advice bool) (Training, error) {
	var t Training
	cs, err := Previous()
	if err != nil {
		return t, err
	}
	records, err := writers(cs, advice)
	if err != nil {
		return t, err
	}
	if len(cs) != 60 || len(records) != 136 {
		return t, errors.New("incomplete practice panel")
	}
	t.Cases, t.Records = cs, records
	t.Queries = learn.Batch{}
	t.Books = map[int]bool{}
	held := map[string]int{}
	for i, p := range cs {
		for _, e := range p.Samples() {
			if t.Books[e.Book] {
				return t, errors.New("reused practice volume")
			}
			held[strconv.Itoa(e.Book)] = i % len(t.Fold)
			t.Books[e.Book] = true
		}
	}
	for k := range t.Fold {
		var sub []association.Record
		for _, r := range records {
			if held[r.Source] != k {
				sub = append(sub, r)
			}
		}
		t.Fold[k], err = association.Fit(sub, true)
		if err != nil {
			return t, err
		}
	}
	for i, p := range cs {
		t.Queries.Add(learn.Compile(p.Plan.Reply, nil))
		t.Queries.Add(learn.Compile(p.Plan.Reply, t.Fold[i%len(t.Fold)]))
	}
	return t, nil
}

const PracticeLimit = 3500

func (t Training) Allowed(id int) bool { return id > 0 && (id <= PracticeLimit || t.Books[id]) }

func (t Training) Restrict(index shelf.Index) {
	for id := range index {
		if !t.Allowed(id) {
			index[id] = nil
		}
	}
}

func Expected(c referee.Case) ask.Decision {
	d := ask.Decision{}
	for _, p := range c.Parts {
		d.Values = append(d.Values, p.Value)
	}
	d.Slot = referee.Winner(d.Values, c.Rule)
	return d
}

func Correct(c referee.Case, l learn.Lookup, d ask.Decision) bool {
	want := Expected(c)
	return l.Valid && l.Plan.Operation == c.Rule && d.Slot == want.Slot && slices.Equal(d.Values, want.Values)
}

type History struct {
	Writers  [shelf.Writers]int     `json:"per_writer"`
	Verified int                    `json:"literal_proposals"`
	Books    int                    `json:"searchable_books"`
	Samples  []reliability.Sample   `json:"out_of_fold"`
	Terms    association.Vocabulary `json:"vocabulary"`
	Model    reliability.Model      `json:"model"`
}

func (t Training) Fit(routes learn.Routes) (History, *engine.Coordinator, error) {
	var h History
	for q := range t.Queries {
		if _, ok := routes[q]; !ok {
			return h, nil, fmt.Errorf("missing practice search %q", q)
		}
	}
	for _, pair := range routes {
		for _, hit := range []shelf.Hit{pair.First, pair.Rival} {
			if hit.Book != 0 && !t.Allowed(hit.Book) {
				return h, nil, errors.New("non-practice volume in calibration")
			}
		}
	}
	for id := 1; id <= 10000; id++ {
		if t.Allowed(id) {
			h.Books++
		}
	}
	for i, p := range t.Cases {
		l := learn.Compile(p.Plan.Reply, t.Fold[i%len(t.Fold)])
		proposed := learn.Propose(l, learn.Compile(p.Plan.Reply, nil), routes)
		h.Samples = append(h.Samples, reliability.Sample{Signals: proposed.Signals, Correct: Correct(p.Case, l, proposed.Decision)})
	}
	var one []association.Record
	for _, r := range t.Records {
		n, err := strconv.Atoi(r.Source)
		if err != nil {
			return h, nil, err
		}
		h.Writers[n%shelf.Writers]++
		if r.Writer == "writer0" {
			one = append(one, r)
		}
		if r.Nomination != "" {
			h.Verified++
		}
	}
	model, err := reliability.Fit(h.Samples)
	if err != nil {
		return h, nil, err
	}
	h.Model = model
	c := engine.New()
	for _, arm := range []struct {
		scope   string
		records []association.Record
		votes   bool
	}{
		{learn.Single, one, true}, {learn.Counts, t.Records, false}, {learn.Vocabulary, t.Records, true},
	} {
		v, err := association.Fit(arm.records, arm.votes)
		if err != nil {
			return h, nil, err
		}
		if arm.scope == learn.Vocabulary {
			h.Terms = v
		}
		if err := publish(c, arm.scope, v); err != nil {
			return h, nil, err
		}
	}
	if err := publish(c, learn.Trust, model); err != nil {
		return h, nil, err
	}
	return h, c, nil
}

func publish(c *engine.Coordinator, scope string, x any) error {
	data, err := json.Marshal(x)
	if err != nil {
		return err
	}
	_, err = c.Publish(scope, 0, data)
	if err != nil {
		return fmt.Errorf("publish %s: %w", scope, err)
	}
	return nil
}
