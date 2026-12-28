// Package referee owns all gold answers and full comparison records.
// It is absent from the writer, search and inference binaries.
package referee

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Part struct {
	Book  int    `json:"book"`
	Clue  string `json:"clue"`
	Value int    `json:"value"`
	Quote string `json:"quote"`
}
type Case struct {
	ID    string `json:"id"`
	Ask   string `json:"ask"`
	Rule  string `json:"rule"`
	Parts []Part `json:"parts"`
}

func Read() ([]Case, error) {
	var out []Case
	for _, name := range []string{"lives", "world", "history"} {
		var cs []Case
		if err := trial.Load("cases/"+name+".json", &cs); err != nil {
			return nil, err
		}
		out = append(out, cs...)
	}
	return out, nil
}

func Queries(cs []Case) []shelf.Query {
	var q []shelf.Query
	for _, c := range cs {
		for _, p := range c.Parts {
			q = append(q, shelf.Query{Book: p.Book, Clue: p.Clue})
		}
	}
	return q
}

type Evidence struct {
	Title  string    `json:"title"`
	Oracle shelf.Hit `json:"oracle"`
}

var digits = regexp.MustCompile("[0-9]+")

func EvidenceFor(l *books.Library, p Part) (Evidence, error) {
	raw, err := shelf.ReadText(l, p.Book)
	if err != nil {
		return Evidence{}, err
	}
	w := bytes.Fields(raw)
	terms := strings.Fields(p.Quote)
	pos := -1
	for i := 0; i+len(terms) <= len(w); i++ {
		if string(w[i]) != terms[0] {
			continue
		}
		if string(bytes.Join(w[i:i+len(terms)], []byte(" "))) == p.Quote {
			if pos != -1 {
				return Evidence{}, errors.New("ambiguous quote")
			}
			pos = i
		}
	}
	if pos < 0 {
		return Evidence{}, fmt.Errorf("book %d quote absent", p.Book)
	}
	mid := -1
	for i, s := range terms {
		for _, n := range digits.FindAllString(strings.ReplaceAll(s, ",", ""), -1) {
			if n == strconv.Itoa(p.Value) {
				if mid != -1 {
					return Evidence{}, errors.New("ambiguous value")
				}
				mid = pos + i
			}
		}
	}
	if mid < 0 {
		return Evidence{}, fmt.Errorf("missing value %d", p.Value)
	}
	lo, hi := max(0, mid-15), min(len(w), mid+16)
	return Evidence{l.Books[p.Book-1].Title, shelf.Hit{Book: p.Book, Word: mid, Center: mid - lo, Text: string(bytes.Join(w[lo:hi], []byte(" ")))}}, nil
}

type Job struct {
	ID        string   `json:"id"`
	Mode      string   `json:"mode"`
	Width     int      `json:"width"`
	Texts     []string `json:"texts"`
	Books     []int    `json:"books"`
	Prompt    string   `json:"prompt"`
	Words     int      `json:"words"`
	Expected  []int    `json:"-"`
	Winner    string   `json:"-"`
	Locations int      `json:"-"`
}

func Winner(values []int, rule string) int {
	if rule == "min" {
		return slices.Index(values, slices.Min(values))
	}
	return slices.Index(values, slices.Max(values))
}

func Jobs(cs []Case, ev []Evidence, routes []shelf.Result) ([]Job, error) {
	var jobs []Job
	if len(Queries(cs)) != len(ev) || len(ev) != len(routes) {
		return nil, errors.New("unpaired evidence")
	}
	for _, c := range cs {
		n := len(c.Parts)
		if n < 2 || n > 3 || c.Rule != "min" && c.Rule != "max" {
			return nil, errors.New("invalid case")
		}
		values := make([]int, n)
		used := map[int]bool{}
		for i, p := range c.Parts {
			if p.Book != ev[i].Oracle.Book || used[p.Book%shelf.Writers] || p.Value < 1 || slices.Contains(values, p.Value) {
				return nil, fmt.Errorf("invalid or shared source in %s", c.ID)
			}
			used[p.Book%shelf.Writers] = true
			values[i] = p.Value
		}
		makeJob := func(mode string, width, omit int) {
			j := Job{ID: c.ID, Mode: mode, Width: width, Expected: slices.Clone(values), Texts: make([]string, n), Books: make([]int, n)}
			for i, p := range c.Parts {
				if mode == "prior" || i == omit {
					continue
				}
				gold := ev[i].Oracle
				h := gold
				switch mode {
				case "named":
					h = routes[i].Named
				case "global":
					h = routes[i].Global
				}
				if h.Book == gold.Book && h.Word == gold.Word {
					j.Locations++
				}
				j.Books[i] = h.Book
				if width == 0 {
					j.Texts[i] = p.Quote
				} else {
					j.Texts[i] = h.Window(width)
				}
			}
			if mode == "swap" {
				a := Winner(values, c.Rule)
				b := (a + 1) % n
				j.Texts[a], j.Texts[b] = j.Texts[b], j.Texts[a]
				j.Expected[a], j.Expected[b] = j.Expected[b], j.Expected[a]
				j.Locations = 0
			}
			j.Winner = string(rune('A' + Winner(j.Expected, c.Rule)))
			for _, v := range j.Texts {
				j.Words += len(strings.Fields(v))
			}
			j.Prompt = trial.Prompt(c.Ask, j.Texts, mode == "prior")
			jobs = append(jobs, j)
		}
		makeJob("prior", 0, -1)
		makeJob("marked", 0, -1)
		makeJob("swap", 1, -1)
		for i := range n {
			makeJob("omit", 0, i)
		}
		for _, mode := range []string{"oracle", "named", "global"} {
			for _, width := range []int{1, 3, 7, 15, 31} {
				makeJob(mode, width, -1)
			}
		}
		routes = routes[n:]
		ev = ev[n:]
	}
	return jobs, nil
}

func Requests(jobs []Job) []trial.Input {
	var out []trial.Input
	seen := map[string]bool{}
	for _, j := range jobs {
		if !seen[j.Prompt] {
			out = append(out, trial.Input{Prompt: j.Prompt, N: len(j.Texts)})
			seen[j.Prompt] = true
		}
	}
	return out
}
