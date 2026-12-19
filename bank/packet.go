package bank

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Decode only the declared fields, once each, with exact names. In
// particular, encoding/json alone would silently accept duplicate keys,
// truncate a long array or zero-fill a short one.
func object(raw []byte, fields map[string]any) error {
	invalid := errors.New("memoria: invalid packet shape or fields")
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return invalid
	}
	for d.More() {
		tok, err := d.Token()
		name, ok := tok.(string)
		dest := fields[name]
		if err != nil || !ok || dest == nil || d.Decode(dest) != nil {
			return invalid
		}
		delete(fields, name)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') || len(fields) != 0 {
		return invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid
	}
	return nil
}

// LearnJSON reads a single local request: a writer ID and twelve pairs of
// history and independently observed next symbol.
func LearnJSON(room string, raw []byte) (Contribution, error) {
	var id string
	var pairs [][]string
	if err := object(raw, map[string]any{"id": &id, "events": &pairs}); err != nil {
		return Contribution{}, err
	}
	var events [12]Event
	if len(pairs) != len(events) {
		return Contribution{}, errors.New("memoria: expected 12 labeled outcomes")
	}
	for i, pair := range pairs {
		if len(pair) != 2 || len(pair[1]) != 1 || pair[1][0] < 'A' || pair[1][0] > 'C' {
			return Contribution{}, errors.New("memoria: invalid outcome pair")
		}
		a, b, err := Context(pair[0])
		if err != nil {
			return Contribution{}, err
		}
		events[i] = Event{a, b, int(pair[1][0] - 'A')}
	}
	return Learn(room, id, events[:])
}

// UnmarshalJSON enforces the contribution wire shape. Collection.Add checks
// schema, identity, group, and evidence totals before merging.
func (p *Contribution) UnmarshalJSON(raw []byte) error {
	var item Contribution
	var counts []*int
	if err := object(raw, map[string]any{"schema": &item.Schema, "group": &item.Group, "id": &item.ID, "counts": &counts}); err != nil {
		return err
	}
	if len(counts) != len(item.Counts) {
		return errors.New("memoria: expected 27 counters")
	}
	for i, n := range counts {
		if n == nil {
			return errors.New("memoria: missing integer counter")
		}
		item.Counts[i] = *n
	}
	*p = item
	return nil
}
