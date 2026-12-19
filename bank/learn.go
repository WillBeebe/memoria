package bank

import "errors"

// Contribution carries only the counters needed by another process. Raw
// histories stay with the learner. A trusted caller supplies observed events.
type Contribution struct {
	Schema string  `json:"schema"`
	Group  string  `json:"group"`
	ID     string  `json:"id"`
	Counts [27]int `json:"counts"`
}

// Learn freezes a complete twelve-event record using shared.fari's address.
func Learn(room, id string, events []Event) (Contribution, error) {
	if !roomName.MatchString(room) || !roomName.MatchString(id) || len(events) != 12 {
		return Contribution{}, errors.New("memoria: expected valid room, writer and 12 labeled outcomes")
	}
	c := Contribution{Schema: Schema, Group: room, ID: id}
	for _, e := range events {
		if uint(e.A) > 2 || uint(e.B) > 2 || uint(e.Outcome) > 2 {
			return Contribution{}, errors.New("memoria: invalid event")
		}
		c.Counts[(3*e.A+e.B)*3+e.Outcome]++
	}
	return c, nil
}

// Collection accumulates one publication in memory. Only the IDs grow with
// the writer count. Read and validate the stream before taking the room lock.
type Collection struct {
	room   string
	counts [27]int
	ids    []string
}

func NewCollection(room string) *Collection { return &Collection{room: room} }

// Add checks a whole packet before changing any cell. The publisher later
// checks for duplicates within this collection and in the previous registry.
func (c *Collection) Add(p Contribution) error {
	if len(c.ids) >= maxWriters || p.Schema != Schema || p.Group != c.room ||
		!roomName.MatchString(p.Group) || !roomName.MatchString(p.ID) {
		return errors.New("memoria: invalid or incompatible contribution")
	}
	sum := 0
	for _, n := range p.Counts {
		if n < 0 || n > 12 {
			return errors.New("memoria: invalid cell count")
		}
		sum += n
	}
	if sum != 12 {
		return errors.New("memoria: expected 12 outcomes per contribution")
	}
	for i, n := range p.Counts {
		c.counts[i] += n
	}
	c.ids = append(c.ids, p.ID)
	return nil
}

func collect(room string, batches []Batch) (*Collection, error) {
	c := NewCollection(room)
	for i := range batches {
		b := &batches[i]
		p, err := Learn(room, b.ID, b.Events[:])
		if err != nil {
			return nil, err
		}
		if err := c.Add(p); err != nil {
			return nil, err
		}
	}
	return c, nil
}
