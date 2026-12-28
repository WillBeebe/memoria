// Command prepare extracts question-only requests or checks the held answer
// key against the pinned archive. Run from the connect directory.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/referee"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
	"github.com/WillBeebe/memoria/cogito/books/connect/trial"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	library := flag.String("library", "", "verify and materialize support windows from the library")
	queries := flag.Bool("queries", false, "only retrieval requests")
	follow := flag.Bool("follow", false, "include independent cases and revised routes")
	flag.Parse()
	cs, err := referee.Read()
	check(err)
	prefix := ""
	if *follow {
		cs, err = referee.FollowCases()
		check(err)
		prefix = "follow-"
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *queries {
		check(enc.Encode(referee.Queries(cs)))
		return
	}
	var ev []referee.Evidence
	if *library != "" {
		l, err := books.Open(*library, shelf.Pin)
		check(err)
		defer l.Close()
		for _, c := range cs {
			for _, p := range c.Parts {
				e, err := referee.EvidenceFor(l, p)
				check(err)
				ev = append(ev, e)
			}
		}
		check(enc.Encode(ev))
		return
	}
	var routes []shelf.Result
	check(trial.Load(prefix+"support.json", &ev))
	check(trial.Load(prefix+"routes.json", &routes))
	if *follow {
		inputs, err := referee.FollowRequests(cs, ev, routes)
		check(err)
		check(enc.Encode(inputs))
		return
	}
	jobs, err := referee.Jobs(cs, ev, routes)
	check(err)
	check(enc.Encode(referee.Requests(jobs)))
}
