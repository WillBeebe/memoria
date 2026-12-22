// Package lab records the experiment. The live run depends only on questions,
// granted inventory and retrieved hits. The grader runs as a separate command.
package lab

import (
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
)

type Batch struct {
	Question string   `json:"question"`
	Rooms    []string `json:"rooms,omitempty"`
	Flat     bool     `json:"flat,omitempty"`
	Limit    int      `json:"limit"`
}
type Result struct {
	Hits       []catalog.Note `json:"hits"`
	Candidates int            `json:"candidates"`
}
type Row struct {
	Mode   string       `json:"mode"`
	Number int          `json:"number"`
	Query  Batch        `json:"query"`
	Result Result       `json:"result"`
	Raw    model.Answer `json:"raw"`
}

var Modes = []string{"cold", "flat", "shared", "shuffled", "grouped", "shuffled-groups", "individual", "shuffled-individual"}
