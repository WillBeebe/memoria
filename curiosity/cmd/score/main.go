package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/curiosity"
)

func main() {
	repeat := false
	for _, arg := range os.Args[1:] {
		if arg == "--repeat" {
			repeat = true
		}
	}
	out, _, err := curiosity.RunScore("build/curiosity", "curiosity/results/policy.jsonl", repeat)
	if err != nil {
		fmt.Fprintf(os.Stderr, "curiosity/score: %v\n", err)
		os.Exit(1)
	}
	fmtOpt := func(p *int) string {
		if p == nil {
			return "None"
		}
		return fmt.Sprintf("%d", *p)
	}
	for _, b := range curiosity.Branches {
		for _, a := range curiosity.Arms {
			v := out.Branches[b][a]
			fmt.Printf("%s %s %s %d %s %d %d %d %d {n:%d reached:%d median:%s}\n",
				b, a, fmtOpt(v.First.Median), v.Adoption.Reached, fmtOpt(v.Adoption.Median),
				v.End, v.Leader, v.Hits, v.Delta, v.Dormant.N, v.Dormant.Reached, fmtOpt(v.Dormant.Median))
		}
	}
}
