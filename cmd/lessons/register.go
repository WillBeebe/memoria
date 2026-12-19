package main

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/WillBeebe/memoria/lessons"
)

// These registers belong to the three repositories. Each row must still
// link to its archived result or protocol. Do not silently skip new rows.
var guides = []struct{ source, file, heading string }{
	{"nectere", "experiments/latent-coordination/cogito/PROMOTIONS.md", "## Protocol register"},
	{"cogitamus", "lab/README.md", "| Experiment |"},
	{"memoria", "docs/retention.md", "| Study |"},
}
var link = regexp.MustCompile(`\]\(([^)]+)\)`)

func audit(roots map[string]fs.FS) error {
	records := lessons.Find("", "")
	for _, r := range records {
		if r.Library != "" {
			name, target, ok := strings.Cut(r.Library, "/")
			if !ok || roots[name] == nil {
				return fmt.Errorf("%s has an unknown library %s", r.ID, r.Library)
			}
			if _, err := fs.Stat(roots[name], target); err != nil {
				return fmt.Errorf("%s library %w", r.ID, err)
			}
		}
	}
	for _, g := range guides {
		if roots[g.source] == nil {
			return fmt.Errorf("missing %s checkout", g.source)
		}
		b, err := fs.ReadFile(roots[g.source], g.file)
		if err != nil {
			return err
		}
		_, table, ok := strings.Cut(string(b), g.heading)
		if !ok {
			return fmt.Errorf("missing table in %s", g.file)
		}
		rows, err := checkTable(g.source, path.Dir(g.file), table, records)
		if err != nil {
			return fmt.Errorf("%s %w", g.file, err)
		}
		fmt.Printf("%s covers %d registered studies\n", g.source, rows)
	}
	return nil
}

func checkTable(source, dir, table string, records []lessons.Record) (int, error) {
	byLink := map[string]lessons.Record{}
	for _, r := range records {
		if r.Source != source {
			continue
		}
		key := r.Protocol
		if source == "memoria" {
			key = r.Evidence
		}
		if key != "" {
			byLink[key] = r
		}
	}
	rows := 0
	for _, line := range strings.Split(table, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if !strings.HasPrefix(line, "| [") {
			continue
		}
		fields := strings.Split(line, "|")
		links := link.FindAllStringSubmatch(line, -1)
		if len(links) == 0 || len(fields) < 5 {
			return 0, fmt.Errorf("malformed study row %q", line)
		}
		key := path.Join(dir, links[0][1])
		r, ok := byLink[key]
		if !ok {
			return 0, fmt.Errorf("unregistered or repeated study %s", key)
		}
		delete(byLink, key)
		if source == "nectere" && strings.TrimSpace(fields[2]) != r.Status {
			return 0, fmt.Errorf("disposition changed for %s", key)
		}
		if source != "memoria" {
			paired := false
			for _, m := range links[1:] {
				if path.Join(dir, m[1]) == r.Evidence {
					paired = true
				}
			}
			if !paired {
				return 0, fmt.Errorf("evidence link changed for %s", key)
			}
		}
		rows++
	}
	if rows == 0 || (source != "memoria" && len(byLink) > 0) {
		return 0, fmt.Errorf("%s register missing entries", source)
	}
	return rows, nil
}
