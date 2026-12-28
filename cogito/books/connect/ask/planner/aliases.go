package planner

import (
	"encoding/json"
	"strings"
)

// Aliases translates property names into words common in prose. Inferred
// units are search preferences, never conversions or verified units.
// The function can see only an already-generated field plan.
func Aliases(reply string) string {
	var f fields
	if json.Unmarshal([]byte(reply), &f) != nil || len(f.Entities) < 1 || len(f.Entities) > 3 {
		return reply
	}
	for _, s := range f.Entities {
		if strings.TrimSpace(s) == "" {
			return reply
		}
	}
	if f.Select == "title" || f.Select == "birthplace" {
		f.Entities = []string{strings.Join(f.Entities, " ")}
	} else {
		f.Property = property(f.Property)
	}
	out, err := json.Marshal(f)
	if err != nil {
		return reply
	}
	return string(out)
}

func property(s string) string {
	terms := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(s)))
	var keep []string
	var unit, guess string
	for _, w := range terms {
		switch w {
		case "first", "last", "earliest", "latest", "earlier", "later", "greater", "smaller", "larger", "shorter", "fewer", "largest", "smallest", "highest", "lowest", "reported", "time", "date", "year", "in", "of", "the", "which":
			continue
		case "birth":
			w = "born"
		case "death":
			w = "died"
		case "marriage":
			w = "married"
		case "graduation":
			w = "graduated"
		case "publication", "printed", "print":
			w = "published"
		case "foundation", "establishment":
			w = "founded"
		case "opening":
			w = "opened"
		case "discovery":
			w = "discovered"
		case "patent":
			w = "patented"
		case "completion":
			w = "completed"
		case "launch":
			w = "launched"
		case "elevation", "height", "altitude", "depth":
			guess = "feet"
			continue
		case "length", "distance":
			guess = "miles"
			continue
		case "tonnage":
			guess = "tons"
			continue
		case "acreage":
			guess = "acres"
			continue
		case "area":
			guess = "square miles"
			continue
		case "feet", "foot", "miles", "mile", "tons", "ton", "acres", "acre", "yards", "inches", "pounds", "metres", "meters", "kilometers", "kilometres", "species":
			unit = w
		}
		keep = append(keep, w)
	}
	if unit == "" && guess != "" {
		keep = append(keep, guess)
	}
	return strings.Join(keep, " ")
}
