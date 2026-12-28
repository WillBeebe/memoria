package planner

import "strings"

var FieldBudgets = []Budget{
	{"fields", ""},
	{"hint", "Extract the subjects in order, their shared event or unit, and what to select.\n"},
	{"details", "Plan library lookups. List each compared subject separately in question order. Use a shared property such as born, died, founded, miles or feet. Select earliest or latest for dates, smallest or largest for measurements. To connect a person to a work or birth, give one identifying phrase and select title or birthplace.\n"},
}

const FieldSchema = `{"type":"object","properties":{"entities":{"type":"array","minItems":1,"maxItems":3,"items":{"type":"string"}},"property":{"type":"string"},"select":{"enum":["earliest","latest","smallest","largest","birthplace","title"]}},"required":["entities","property","select"],"additionalProperties":false}`

type fields struct {
	Entities []string
	Property string
	Select   string
}

func (f fields) expand() Plan {
	p := Plan{Operation: f.Select}
	property := f.Property
	switch f.Select {
	case "earliest", "latest":
		property = "year " + property
		if f.Select == "earliest" {
			p.Operation = "min"
		} else {
			p.Operation = "max"
		}
	case "smallest":
		p.Operation = "min"
	case "largest":
		p.Operation = "max"
	case "birthplace", "title":
		property = ""
	default:
		return Plan{}
	}
	for _, s := range f.Entities {
		if strings.TrimSpace(s) == "" {
			return Plan{}
		}
		p.Queries = append(p.Queries, strings.TrimSpace(s+" "+property))
	}
	return p
}
