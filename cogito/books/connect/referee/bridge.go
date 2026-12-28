package referee

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

type Passage struct {
	Book    int    `json:"book"`
	Quote   string `json:"quote"`
	Answer  string `json:"answer"`
	Surname string `json:"surname"`
}
type Bridge struct {
	ID      string    `json:"id"`
	Ask     string    `json:"ask"`
	Link    string    `json:"link"`
	Source  Passage   `json:"source"`
	Options []Passage `json:"options"`
	Correct string    `json:"correct"`
}

type LinkJob struct {
	ID     string `json:"id"`
	Mode   string `json:"mode"`
	Words  int    `json:"words"`
	Prompt string `json:"prompt"`
	Winner string `json:"winner"`
	Answer string `json:"answer"`
}

// Verify all four independently transcribed excerpts by reading pinned pages
// from the shared archive. Only the numeric panel uses the numeric index.
func (b Bridge) Check(l *books.Library) error {
	if len(b.Options) != 3 || len(b.Correct) != 1 || !strings.Contains("ABC", b.Correct) || b.Link == "" {
		return errors.New("invalid bridge")
	}
	seen := map[int]bool{}
	contains := func(text, needle string) bool {
		return strings.Contains(strings.ToLower(text), strings.ToLower(needle))
	}
	if !contains(b.Source.Quote, b.Link) || contains(b.Ask, b.Link) {
		return errors.New("invalid link")
	}
	for i, p := range append([]Passage{b.Source}, b.Options...) {
		if seen[p.Book%shelf.Writers] {
			return fmt.Errorf("overlapping writers in %s", b.ID)
		}
		seen[p.Book%shelf.Writers] = true
		if i > 0 {
			right := int(b.Correct[0]-'A') == i-1
			if p.Answer == "" || p.Surname == "" || !contains(p.Quote, p.Answer) || !contains(p.Quote, p.Surname) || contains(p.Quote, b.Link) != right || contains(b.Link, p.Surname) != right || contains(b.Ask, p.Answer) {
				return fmt.Errorf("ambiguous key %s at %d", b.ID, i)
			}
		}
		if l != nil {
			text, err := shelf.ReadText(l, p.Book)
			if err != nil {
				return err
			}
			norm := " " + string(bytes.Join(bytes.Fields(text), []byte(" "))) + " "
			if strings.Count(norm, " "+p.Quote+" ") != 1 {
				return fmt.Errorf("unverified quote %s book %d", b.ID, p.Book)
			}
		}
	}
	return nil
}

func (b Bridge) Jobs(explicit bool) []LinkJob {
	var jobs []LinkJob
	for _, mode := range []string{"full", "short", "rotate", "no_link", "no_target"} {
		key := int(b.Correct[0] - 'A')
		pieces := []string{b.Source.Quote}
		for _, p := range b.Options {
			pieces = append(pieces, p.Quote)
		}
		switch mode {
		case "rotate", "short":
			names := strings.Fields(b.Link)
			pieces[0] = names[len(names)-1]
			for i, p := range b.Options {
				pieces[i+1] = p.Surname + " / " + p.Answer
			}
			if mode == "rotate" {
				key = (key + 1) % 3
				pieces[0] = b.Options[key].Surname
			}
		case "no_link":
			pieces[0] = ""
		case "no_target":
			pieces[key+1] = ""
		}
		j := LinkJob{ID: b.ID, Mode: mode, Winner: string(rune('A' + key)), Answer: b.Options[key].Answer}
		if mode == "no_link" || mode == "no_target" {
			j.Winner = "?"
			j.Answer = "?"
		}
		var buf strings.Builder
		fmt.Fprintln(&buf, b.Ask)
		for i, p := range pieces {
			j.Words += len(strings.Fields(p))
			if p == "" {
				p = "[missing]"
			}
			fmt.Fprintf(&buf, "%s: %s\n", []string{"Clue", "A", "B", "C"}[i], p)
		}
		if explicit {
			buf.WriteString("Use only these records. Find the person named in the clue, then the option naming that same person. The answer field must contain the city name or work title in words. The winner field must contain its letter. If either record is missing, set both fields to ?. Do not guess.")
		} else {
			buf.WriteString("Match the author in the clue. Return the letter and only the city or work title. Use ? for both if the clue or the matching source is missing.")
		}
		j.Prompt = buf.String()
		jobs = append(jobs, j)
	}
	return jobs
}

func LinkPanel(l *books.Library, explicit bool) ([]LinkJob, error) {
	var cs []Bridge
	if err := trial.Load("cases/bridges.json", &cs); err != nil {
		return nil, err
	}
	var out []LinkJob
	for _, c := range cs {
		if err := c.Check(l); err != nil {
			return nil, err
		}
		out = append(out, c.Jobs(explicit)...)
	}
	return out, nil
}
