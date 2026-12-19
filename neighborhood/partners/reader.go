// Package partners learns directed contacts from one verified peer reply
// per eligible neighborhood. It never consults an alternative for a grade.
package partners

import (
	"errors"
	"math/rand/v2"

	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

const (
	Groups   = n.Leaves / n.Branch
	eligible = Groups - n.Branch
	Room     = "neighbor-relationships-v1"
)

// Strategy controls when a reader revisits previously reliable peers.
type Strategy uint8

const (
	Never Strategy = iota
	Periodic
	Bounded
	Frequent          // two discoveries between passes
	Medium            // eight discoveries
	Sparse            // thirty-two discoveries
	Pooled            // network mean
	Adaptive          // group history
	Consilium         // group history plus two specialists
	FixedCouncil      // eight discoveries plus two specialists
	Responsive        // slow retries after failed passes
	ResponsiveCouncil // failed-pass response plus two specialists
	CachedCouncil     // ask once on every meaningful archive pass
	AlternateCouncil  // alternate which passes invite a challenge
	ScoreCouncil      // ask when the local tendency is at least two
	LearnedCouncil    // learn separately from each selected first reply
	ConfirmedCouncil  // wait until the first candidate is established or lost
)

type Edge struct{ Questions, Matches uint32 }
type row struct {
	Invitations                                Invitations `json:",omitzero"`
	Balance                                    Balance     `json:",omitzero"`
	Tried                                      uint8       `json:",omitempty"`
	Searched                                   uint8       `json:",omitempty"`
	Active, Credit, Cursor, Phase, Retry, Used uint8
	Familiar                                   [4]uint8
	Edges                                      [Groups]Edge
}
type snapshot struct {
	Delayed     bool `json:",omitempty"`
	Room, Model string
	Seed, Last  uint64
	Windows     uint32
	Rows        [Groups]row
}

// Reader belongs to one ordered practice stream. Take a copy of Routes for
// separate inference streams. They can use the plan without any write path.
type Reader struct {
	engine   *n.Engine
	data     *snapshot
	order    [Groups][eligible]uint8
	recall   Strategy
	inWindow bool
	mean     uint8
}

func New(model *n.Model, seed uint64, recall Strategy) (*Reader, error) {
	return open(model, &snapshot{Room: Room, Model: model.Fingerprint(), Seed: seed}, recall)
}
func open(model *n.Model, data *snapshot, recall Strategy) (*Reader, error) {
	if recall > ConfirmedCouncil {
		return nil, errors.New("partners: invalid strategy")
	}
	if data.Delayed && recall != ConfirmedCouncil {
		return nil, errors.New("partners: delayed invitation room requires confirmed strategy")
	}
	if !data.Delayed && recall == ConfirmedCouncil {
		for i := range data.Rows {
			if data.Rows[i].Invitations != (Invitations{}) {
				return nil, errors.New("partners: incompatible first-reply evidence")
			}
		}
		data.Delayed = true
	}
	engine, err := n.New(model, n.Selective)
	if err != nil {
		return nil, err
	}
	r := &Reader{engine: engine, data: data, recall: recall}
	for i := range Groups {
		if recall < CachedCouncil {
			data.Rows[i].Invitations = Invitations{}
		}
		if recall >= Frequent {
			data.Rows[i].startBalance()
		} else {
			data.Rows[i].Balance = Balance{}
		}
		j := 0
		for _, p := range rand.New(rand.NewPCG(data.Seed, uint64(i+1))).Perm(Groups) {
			if p/n.Branch != i/n.Branch {
				r.order[i][j] = uint8(p)
				j++
			}
		}
	}
	r.updatePool()
	return r, nil
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (r *Reader) next(i int) (uint8, policy.Selection) {
	if r.recall >= Frequent {
		return r.balanced(i)
	}
	h := &r.data.Rows[i]
	act := must(policy.Choose(uint64(h.Credit), uint64(h.Phase), r.recall == Periodic && h.Used != 0))
	if r.recall == Bounded {
		act = must(policy.Bounded(uint64(h.Credit), h.Tried < h.Used))
	}
	switch act {
	case policy.SelectionKeep:
		return h.Active, act
	case policy.SelectionRecall:
		return h.Familiar[h.Retry], act
	default:
		return r.order[i][h.Cursor], act
	}
}

func (r *Reader) Routes() (plan n.Routes) {
	for i := range plan {
		plan[i], _ = r.next(i)
	}
	return
}

type Contact struct {
	Peer, Confidence int
	Revisit          bool
	Evidence         Edge
}

func (r *Reader) Next(group int) (Contact, error) {
	if group < 0 || group >= Groups {
		return Contact{}, errors.New("unknown group")
	}
	p, act := r.next(group)
	row := &r.data.Rows[group]
	return Contact{int(p), int(row.Credit), act == policy.SelectionRecall, row.Edges[p]}, nil
}
func (r *Reader) Last() uint64 { return r.data.Last }

func (h *row) remember(peer uint8) {
	for i := range h.Used {
		if h.Familiar[i] == peer {
			return
		}
	}
	if h.Used == 4 {
		copy(h.Familiar[:], h.Familiar[1:])
		h.Used--
	}
	h.Familiar[h.Used] = peer
	h.Used++
}
func (h *row) resolve(peer uint8, act policy.Selection, match bool, strategy Strategy) {
	if act != policy.SelectionKeep {
		h.Phase = (h.Phase + 1) % 4
	}
	switch act {
	case policy.SelectionRecall:
		h.Retry = (h.Retry + 1) % h.Used
	case policy.SelectionExplore:
		h.Cursor = (h.Cursor + 1) % eligible
	}
	h.Active = peer
	edge := &h.Edges[peer]
	edge.Questions++
	if match {
		edge.Matches++
	}
	h.Credit = uint8(must(policy.Revise(uint64(h.Credit), match)))
	if strategy == Bounded {
		if act == policy.SelectionRecall {
			h.Tried++
		}
		if act == policy.SelectionExplore {
			h.Searched++
		}
		if must(policy.Restore(uint64(h.Credit), uint64(h.Searched))) {
			h.Tried, h.Searched = 0, 0
		}
	} else {
		h.Tried, h.Searched = 0, 0
	}
	if must(policy.Archive(uint64(h.Credit))) {
		h.remember(peer)
	}
}

// Practice processes a complete, resolved observation window. Supply only
// training receipts. Routes are sealed before schedule lookups or replies.
// Missing and duplicate windows cannot consume a turn. Probes use Routes
// with a separate Engine and never call Practice.
func (r *Reader) Practice(tick uint64, late []uint8, lookup n.Lookup) (n.Result, error) {
	if r.inWindow || tick <= r.data.Last || r.data.Windows == ^uint32(0) {
		return n.Result{}, errors.New("partners: stale or exhausted practice stream")
	}
	r.inWindow = true
	defer func() { r.inWindow = false }()
	var choices n.Routes
	var actions [Groups]policy.Selection
	for i := range choices {
		choices[i], actions[i] = r.next(i)
	}
	if err := r.engine.SetRoutes(choices); err != nil {
		return n.Result{}, err
	}
	var answers [Groups]uint8
	out, err := r.engine.Step(tick, late, lookup, func(e n.Event) {
		if !e.AskedPeer {
			return
		}
		i := e.Subject.Index
		if e.Subject.Level != 1 || answers[i] != 0 || int(choices[i]) != e.PeerGroup {
			panic("unbound contact reply")
		}
		answers[i] = 1
		if e.Corroborated {
			answers[i] = 2
		}
	})
	if err != nil {
		return n.Result{}, err
	}
	for i, x := range answers {
		if x != 0 {
			r.record(i, choices[i], actions[i], x == 2)
		}
	}
	r.updatePool()
	r.data.Last = tick
	r.data.Windows++
	return out, nil
}

// Compatible reports whether the learned contacts use this calibration.
func (r *Reader) Compatible(model *n.Model) bool {
	return r != nil && r.data != nil && r.data.Model == model.Fingerprint()
}
