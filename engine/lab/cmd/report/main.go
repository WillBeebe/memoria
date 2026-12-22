// Command report presents already scored outcomes and frozen room assignments
// in one offline page. Run it from engine/lab after score -details.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/lab"
	"github.com/WillBeebe/memoria/engine/organize"
)

//go:embed report.html
var page []byte

type details struct {
	Summaries []json.RawMessage `json:"summaries"`
	Rows      []json.RawMessage `json:"rows"`
}

type proposal struct {
	Intake  uint64 `json:"intake"`
	Writer  int    `json:"writer"`
	Name    string `json:"name"`
	Initial string `json:"initial"`
}

type collection struct {
	Notes     []catalog.Note             `json:"notes"`
	Layouts   map[string][]catalog.Group `json:"layouts"`
	Proposals map[string]proposal        `json:"proposals"`
}

func load(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func frozen() (collection, error) {
	var c collection
	var history []organize.Revision
	if err := load("data/notes.json", &c.Notes); err != nil {
		return c, err
	}
	if err := load("frozen/history.json", &history); err != nil {
		return c, err
	}
	if len(history) == 0 {
		return c, errors.New("missing organizational history")
	}
	c.Layouts = map[string][]catalog.Group{"shared": history[len(history)-1].Rooms}
	for mode, file := range map[string]string{"grouped": "frozen/parents.json", "individual": "frozen/individual.json"} {
		var rooms []catalog.Group
		if err := load(file, &rooms); err != nil {
			return c, err
		}
		c.Layouts[mode] = rooms
	}
	c.Proposals = map[string]proposal{}
	for _, rev := range history {
		assigned := map[string]string{}
		for _, room := range rev.Rooms {
			for _, id := range room.IDs {
				assigned[id] = room.Name
			}
		}
		for i, groups := range rev.Proposals {
			for _, group := range groups {
				for _, id := range group.IDs {
					c.Proposals[id] = proposal{rev.Version, i + 1, group.Name, assigned[id]}
				}
			}
		}
	}
	for _, note := range c.Notes {
		if p := c.Proposals[note.ID]; p.Writer == 0 || p.Initial == "" {
			return c, fmt.Errorf("missing history for %s", note.ID)
		}
	}
	return c, nil
}

func render(w io.Writer, d details, c collection) error {
	if len(d.Summaries) == 0 || len(d.Rows) == 0 {
		return errors.New("expected score -details, including summaries and rows")
	}
	// Marshal again to escape HTML in all text, including raw model responses.
	raw, err := json.Marshal(struct {
		details
		collection
		Modes []string `json:"modes"`
	}{d, c, lab.Modes})
	if err != nil {
		return err
	}
	_, err = w.Write(bytes.Replace(page, []byte("__STUDY__"), raw, 1))
	return err
}

func run(path string, out io.Writer) error {
	var data details
	if path == "-" {
		if err := json.NewDecoder(os.Stdin).Decode(&data); err != nil {
			return err
		}
	} else if err := load(path, &data); err != nil {
		return err
	}
	c, err := frozen()
	if err != nil {
		return err
	}
	return render(out, data, c)
}

func main() {
	path := flag.String("details", "details.json", "scored JSON file, or - for standard input")
	flag.Parse()
	if err := run(*path, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
