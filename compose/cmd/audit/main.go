// Command audit independently verifies compose teacher inputs, crossed balance, metrics, and states.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/compose"
)

func main() {
	dir := filepath.Join("build", "compose")
	checks := os.Args[1:]
	if len(checks) == 0 {
		checks = []string{"crossed", "metrics", "states"}
	}
	for _, name := range checks {
		var err error
		switch name {
		case "teacher":
			_, err = compose.AuditTeacher(dir, os.Stdout)
		case "crossed":
			err = compose.AuditCrossed(dir, os.Stdout)
		case "metrics":
			err = compose.AuditMetrics(dir, os.Stdout)
		case "states":
			err = compose.AuditStates(dir, os.Stdout)
		default:
			fmt.Fprintf(os.Stderr, "compose audit: unknown check %q\n", name)
			os.Exit(2)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "compose audit (%s): %v\n", name, err)
			os.Exit(1)
		}
	}
}
