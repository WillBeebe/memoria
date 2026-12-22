// Command questions strips all grading fields before inference.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
)

func main() {
	single := flag.Bool("single", false, "read and write a single panel")
	flag.Parse()
	type row struct{ Question string }
	var rows [][]row
	dec := json.NewDecoder(os.Stdin)
	if *single {
		rows = make([][]row, 1)
		if err := dec.Decode(&rows[0]); err != nil {
			log.Fatal(err)
		}
	} else if err := dec.Decode(&rows); err != nil {
		log.Fatal(err)
	}
	qs := make([][]string, len(rows))
	for i, p := range rows {
		for _, r := range p {
			if r.Question == "" {
				log.Fatal("empty question")
			}
			qs[i] = append(qs[i], r.Question)
		}
	}
	var out any = qs
	if *single {
		out = qs[0]
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		log.Fatal(err)
	}
}
