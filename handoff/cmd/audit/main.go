// Command audit independently rebuilds handoff vote banks and verifies scores and isolation.
package main

import (
	"fmt"
	"os"

	handoff "github.com/WillBeebe/memoria/handoff/study"
)

func main() {
	validation := false
	var names []string
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--validation":
			validation = true
		case "--all":
		default:
			names = append(names, arg)
		}
	}
	auditor, err := handoff.NewAuditor(".", validation, os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "handoff audit: %v\n", err)
		os.Exit(1)
	}
	checks := map[string]func() error{
		"panel_checks": auditor.PanelChecks,
		"measure":      auditor.Measure,
		"isolation":    auditor.Isolation,
	}
	if len(names) == 0 {
		names = []string{"panel_checks", "measure", "isolation"}
	}
	for _, name := range names {
		fn, ok := checks[name]
		if !ok {
			fmt.Fprintf(os.Stderr, "handoff audit: unknown check %q\n", name)
			os.Exit(2)
		}
		if err := fn(); err != nil {
			fmt.Fprintf(os.Stderr, "handoff audit: %v\n", err)
			os.Exit(1)
		}
	}
}
