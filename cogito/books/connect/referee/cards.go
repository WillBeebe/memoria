package referee

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type excerpt struct {
	Book int
	Text string
}

func (e excerpt) kind() string {
	if strings.Contains(strings.ToLower(e.Text), "was born") {
		return "birth"
	}
	return "work"
}

func (e excerpt) input(hint bool) trial.Input {
	if hint {
		task := "Put the author's full name in person and only the main book title in value. Omit subtitle, date and edition."
		if e.kind() == "birth" {
			task = "Put the person's full name in person and only their birth city or town in value. Omit street, state and country."
		}
		return trial.Input{N: trial.ExtractValue, Prompt: e.Text + "\n" + task + " Copy the exact words from this excerpt."}
	}

	return trial.Input{N: trial.ExtractRelation, Prompt: "Extract one record from this excerpt. For a byline use kind work, the author as person and the main book title without subtitle or edition as value. For a birth use kind birth, the full name as person and the birth town or city alone as value. Copy exact words from the excerpt.\n" + e.Text}
}

func excerpts() ([]Bridge, [shelf.Writers][]excerpt, error) {
	var cs []Bridge
	var groups [shelf.Writers][]excerpt
	if err := trial.Load("cases/bridges.json", &cs); err != nil {
		return nil, groups, err
	}
	seen := map[int]bool{}
	for _, c := range cs {
		if err := c.Check(nil); err != nil {
			return nil, groups, err
		}
		for _, p := range append([]Passage{c.Source}, c.Options...) {
			if seen[p.Book] {
				return nil, groups, errors.New("duplicate source")
			}
			seen[p.Book] = true
			i := p.Book % shelf.Writers
			groups[i] = append(groups[i], excerpt{p.Book, p.Quote})
		}
	}
	for _, g := range groups {
		slices.SortFunc(g, func(a, b excerpt) int { return cmp.Compare(a.Book, b.Book) })
	}
	return cs, groups, nil
}

func WriterRequests(i int, hint bool) ([]trial.Input, error) {
	_, groups, err := excerpts()
	if err != nil {
		return nil, err
	}
	if i < 0 || i >= len(groups) {
		return nil, fmt.Errorf("unknown writer %d", i)
	}
	var inputs []trial.Input
	for _, e := range groups[i] {
		inputs = append(inputs, e.input(hint))
	}
	return inputs, nil
}

// Publish reconstructs a shared room from all five prompt-bound files.
// Writer mistakes stay visible, with lexical checks applied at read time.
func Publish(hint bool) ([]shelf.Card, error) {
	_, groups, err := excerpts()
	if err != nil {
		return nil, err
	}
	path := "cards/"
	if !hint {
		path += "initial/"
	}
	var room []shelf.Card
	for i, g := range groups {
		rs, err := receipts(fmt.Sprintf("%swriter-%d.jsonl", path, i))
		if err != nil {
			return nil, err
		}
		if len(rs) != len(g) {
			return nil, fmt.Errorf("writer %d count mismatch", i)
		}
		for _, e := range g {
			r, ok := rs[trial.Hash(e.input(hint).Prompt)]
			if !ok {
				return nil, fmt.Errorf("book %d missing", e.Book)
			}
			var claim struct{ Person, Kind, Value string }
			if json.Unmarshal([]byte(r.Reply), &claim) != nil {
				claim.Person, claim.Kind, claim.Value = "", "", ""
			} else if hint {
				claim.Kind = e.kind()
			}
			room = append(room, shelf.Card{Book: e.Book, Text: e.Text, Person: claim.Person, Kind: claim.Kind, Value: claim.Value})
		}
	}
	slices.SortFunc(room, func(a, b shelf.Card) int { return cmp.Compare(a.Book, b.Book) })
	return room, nil
}

type CardRow struct {
	Ask         string `json:"ask"`
	Stored      bool   `json:"stored"`
	StoredValue string `json:"stored_value"`
	ID          string `json:"id"`
	Mode        string `json:"mode"`
	Excluded    int    `json:"excluded"`
	Books       []int  `json:"books"`
	Prompt      string `json:"prompt"`
	Words       int    `json:"words"`
	Reply       string `json:"reply"`
	Tokens      int    `json:"tokens"`
	Surname     string `json:"surname"`
	Answer      string `json:"answer"`
	Joint       bool   `json:"joint"`
	Grounded    bool   `json:"grounded"`
	Abstained   bool   `json:"abstained"`
}

func cardJobs() (jobs []CardRow, err error) {
	cs, _, err := excerpts()
	if err != nil {
		return nil, err
	}
	var room []shelf.Card
	if err = trial.Load("cards/room.json", &room); err != nil {
		return nil, err
	}
	generated, err := Publish(true)
	if err != nil || !slices.Equal(room, generated) {
		return nil, errors.New("room differs from writer records")
	}
	for _, c := range cs {
		answer := c.Options[int(c.Correct[0]-'A')]
		for _, mode := range []string{"prior", "all", "pair", "omit_link", "omit_target"} {
			exclude := -1
			switch mode {
			case "omit_link":
				exclude = c.Source.Book % shelf.Writers
			case "omit_target":
				exclude = answer.Book % shelf.Writers
			}
			j := CardRow{Ask: c.Ask, ID: c.ID, Mode: mode, Excluded: exclude, Surname: shelf.Surname(c.Link), Answer: answer.Answer}
			if mode == "prior" {
				j.Prompt = c.Ask + "\nUse your knowledge. Give the author's surname and the requested city or main work title. Use ? if unknown."
			} else {
				records := shelf.Lookup(c.Ask, room, mode != "all", exclude)
				if len(records) > 0 {
					j.Grounded = records[0].Book == c.Source.Book
					if mode != "all" {
						j.StoredValue = records[1].Value
						j.Stored = shelf.Surname(records[0].Person) == j.Surname && normalize(j.StoredValue) == normalize(j.Answer)
					}
					var lines []string
					for k, r := range records {
						surname := shelf.Surname(r.Person)
						text := surname
						if k > 0 {
							text += " " + r.Value
						}
						lines = append(lines, text)
						j.Words += len(strings.Fields(text))
						j.Books = append(j.Books, r.Book)
					}
					j.Grounded = j.Grounded && slices.Contains(j.Books[1:], answer.Book)
					j.Prompt = c.Ask + "\nAuthor: " + lines[0] + "\n" + strings.Join(lines[1:], "\n") + "\nCopy the author's surname and give only their city or main work title from the matching record. Use ? if absent."
				}
			}
			jobs = append(jobs, j)
		}
	}
	return jobs, nil
}

func CardRequests() ([]trial.Input, error) {
	rows, err := cardJobs()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var requests []trial.Input
	for _, r := range rows {
		if r.Prompt != "" && !seen[r.Prompt] {
			requests = append(requests, trial.Input{N: trial.AuthorAnswer, Prompt: r.Prompt})
			seen[r.Prompt] = true
		}
	}
	return requests, nil
}

type CardStats struct {
	Mode      string  `json:"mode"`
	N         int     `json:"questions"`
	Calls     int     `json:"reader_calls"`
	Located   int     `json:"reference_books_in_order"`
	Stored    int     `json:"exact_stored_pair"`
	Joint     int     `json:"reader_joint"`
	Grounded  int     `json:"reader_joint_with_reference_books"`
	Invalid   int     `json:"invalid_json"`
	Abstained int     `json:"abstained"`
	Words     float64 `json:"median_evidence_words_when_called"`
	Tokens    float64 `json:"median_input_tokens_when_called"`
}

type CardReport struct {
	Counts       [shelf.Writers]int `json:"passages_per_writer"`
	InitialWorks int                `json:"initial_work_labels"`
	InitialPairs int                `json:"initial_pairs_returned"`
	Supported    int                `json:"lexically_supported_after_rule"`
	Stats        []CardStats        `json:"conditions"`
}

func ReplayCards() (CardReport, []CardRow, error) {
	var s CardReport
	jobs, err := cardJobs()
	if err != nil {
		return s, nil, err
	}
	original, err := Publish(false)
	if err != nil {
		return s, nil, err
	}
	for _, c := range original {
		s.Counts[c.Book%shelf.Writers]++
		if c.Kind == "work" {
			s.InitialWorks++
		}
	}
	room, err := Publish(true)
	if err != nil {
		return s, nil, err
	}
	for _, c := range room {
		if c.Supported() {
			s.Supported++
		}
	}
	raw, err := receipts("cards/reader.jsonl")
	if err != nil {
		return s, nil, err
	}
	used := map[string]bool{}
	for _, mode := range []string{"prior", "all", "pair", "omit_link", "omit_target"} {
		stat := CardStats{Mode: mode}
		var tokens, words []int
		for i := range jobs {
			j := &jobs[i]
			if j.Mode != mode {
				continue
			}
			stat.N++
			if mode == "pair" && len(shelf.Lookup(j.Ask, original, true, -1)) > 0 {
				s.InitialPairs++
			}
			if j.Grounded {
				stat.Located++
			}
			if j.Stored {
				stat.Stored++
			}
			if j.Prompt == "" {
				stat.Abstained++
				j.Abstained = true
				continue
			}
			hash := trial.Hash(j.Prompt)
			r, ok := raw[hash]
			if !ok {
				return s, nil, errors.New("missing card reply")
			}
			used[hash] = true
			j.Reply, j.Tokens = r.Reply, r.Tokens
			tokens = append(tokens, r.Tokens)
			words = append(words, j.Words)
			stat.Calls++
			var a struct{ Surname, Answer string }
			if json.Unmarshal([]byte(j.Reply), &a) != nil {
				stat.Invalid++
				continue
			}
			j.Abstained = a.Answer == "?" || a.Surname == "?"
			if j.Abstained {
				stat.Abstained++
			}
			j.Joint = normalize(a.Answer) == normalize(j.Answer) && normalize(a.Surname) == normalize(j.Surname)
			if j.Joint {
				stat.Joint++
				if j.Grounded {
					stat.Grounded++
				}
			}
		}
		if stat.Calls > 0 {
			stat.Tokens, stat.Words = median(tokens), median(words)
		}
		s.Stats = append(s.Stats, stat)
	}
	if len(used) != len(raw) {
		return s, nil, errors.New("unexpected card replies")
	}
	return s, jobs, nil
}
