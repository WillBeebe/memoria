// Command lessons searches the shared study index or verifies pinned evidence.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/WillBeebe/memoria/lessons"
)

func main() {
	registers := flag.Bool("audit", false, "also check the complete three-repository registers and library paths")
	room := flag.String("room", "", "exact room name")
	term := flag.String("find", "", "substring of the finding, library, ID, or evidence path")
	source := flag.String("source", "", "filter by checkout name")
	roots := map[string]fs.FS{}
	flag.Func("verify", "verify evidence in NAME=DIR (repeat for each checkout)", func(arg string) error {
		name, path, ok := strings.Cut(arg, "=")
		if !ok || path == "" || roots[name] != nil || (name != "nectere" && name != "memoria" && name != "cogitamus") {
			return fmt.Errorf("expected unique source=path, got %q", arg)
		}
		roots[name] = os.DirFS(path)
		return nil
	})
	flag.Parse()
	if flag.NArg() != 0 || *registers && (*term != "" || *room != "" || *source != "" || len(roots) != 3) {
		flag.Usage()
		os.Exit(2)
	}
	count, fail := 0, 0
	for _, r := range lessons.Find(*room, *term) {
		if *source != "" && r.Source != *source {
			continue
		}
		count++
		if len(roots) == 0 {
			fmt.Printf("%s [%s, %s] %s\n  %s/%s  %s\n", r.ID, r.Room, r.Status, r.Finding, r.Source, r.Evidence, r.Library)
			continue
		}
		if _, err := lessons.Check(r.ID, r.Room, roots); err != nil {
			fmt.Fprintf(os.Stderr, "%s (%s/%s) %v\n", r.ID, r.Source, r.Evidence, err)
			fail++
		}
	}
	if count == 0 {
		fmt.Fprintln(os.Stderr, "no matching lessons")
		os.Exit(1)
	}
	if len(roots) != 0 {
		fmt.Printf("Pinned study evidence verified for %d/%d lessons\n", count-fail, count)
	}
	if *registers {
		if err := audit(roots); err != nil {
			fmt.Fprintln(os.Stderr, err)
			fail++
		}
	}
	if fail != 0 {
		os.Exit(1)
	}
}
