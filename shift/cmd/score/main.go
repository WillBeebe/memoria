package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/shift"
)

func main() {
	summary, _, err := shift.RunScore("build/shift", "shift/results", "domains/questions.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "shift/score: %v\n", err)
		os.Exit(1)
	}
	panel := summary["phases"].(map[string]map[string]map[string]any)
	fmt.Println("Method  |  rotation, failure, recovery (median lag, reached, correct)  | stable false redirects")
	for m, row := range panel["stable"] {
		fmt.Printf("%s", m)
		for _, p := range []string{"rotate", "fail", "recover"} {
			r := panel[p][m]
			d := r["delay"].(shift.Survival)
			med := "None"
			if d.Median != nil {
				med = fmt.Sprintf("%d", *d.Median)
			}
			fmt.Printf(" (%s, %d, %d)", med, d.Reached, r["correct"].(int))
		}
		fmt.Printf(" %d\n", row["sustainedWrong"].(int))
	}
}
