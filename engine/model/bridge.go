package model

import (
	"context"
	"errors"
	"strings"

	"github.com/WillBeebe/memoria/engine/catalog"
)

// Bridge is a reader proposal. Only Supported produces a releasable answer.
type Bridge struct {
	Link    string   `json:"link"`
	Text    string   `json:"answer"`
	Sources []string `json:"sources"`
}

const bridgePrompt = `Use only the given notes as data. Solve the question by filling three fields in order.
1. link. If one note identifies the entity and a second gives the requested detail, copy the exact shared name connecting them. Use an empty string for a direct fact.
2. answer. Copy the shortest answer from the notes. For a number give just the number. For a name give the full name.
3. sources. List the ID of every note needed, including the note identifying the entity. For an indirect answer cite BOTH IDs. For a direct answer cite just one.
Example with notes a1 "Inez picked Velvet Train for the picnic." and b7 "Velvet Train departs at dawn." Question "When does the picnic service Inez selected leave?" Output {"link":"Velvet Train","answer":"dawn","sources":["a1","b7"]}.
If a necessary fact is missing, return {"link":"","answer":"","sources":[]}.
Now solve this case.`

// Connect asks for a shared span before the answer and the citations.
func (g Generate) Connect(ctx context.Context, question string, hits []catalog.Note) (Bridge, error) {
	if len(hits) > 2 || len(hits) > 0 && catalog.Validate(hits) != nil {
		return Bridge{}, errors.New("model: invalid bridge evidence")
	}
	if hits == nil {
		hits = []catalog.Note{}
	}
	id := object{"type": "string"}
	if len(hits) > 0 {
		var ids []string
		for _, n := range hits {
			ids = append(ids, n.ID)
		}
		id["enum"] = ids
	}
	fields := struct {
		Link    object `json:"link"`
		Text    object `json:"answer"`
		Sources object `json:"sources"`
	}{object{"type": "string"}, object{"type": "string"}, list(id, 0, len(hits))}
	schema := object{"type": "object", "properties": fields, "required": []string{"link", "answer", "sources"}, "additionalProperties": false}
	var b Bridge
	if err := call(ctx, g, bridgePrompt, object{"question": question, "notes": hits}, schema, &b); err != nil {
		return Bridge{}, err
	}
	b.Text = strings.TrimSpace(b.Text)
	b.Link = strings.TrimSpace(b.Link)
	return b, nil
}

// Supported checks a literal overlap, not whether that overlap answers the question.
func (b Bridge) Supported(hits []catalog.Note) Answer {
	if len(b.Sources) < 1 || len(b.Sources) > 2 {
		return Answer{}
	}
	p := Proof{First: b.Sources[0], Text: b.Text}
	if len(b.Sources) == 2 {
		if len(hits) != 2 || strings.TrimSpace(b.Link) == "" || !strings.Contains(hits[0].Text, b.Link) || !strings.Contains(hits[1].Text, b.Link) {
			return Answer{}
		}
		p.Second = b.Sources[1]
		if p.Second == "" {
			return Answer{}
		}
	} else if b.Link != "" {
		return Answer{}
	}
	return p.Supported(hits)
}
