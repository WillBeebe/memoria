package partners

import (
	"errors"

	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

// Arm summarizes only selected first candidates with a resolved outcome. Untried
// arms have an implicit prior of two. Points are a preference, not a probability.
type Arm struct {
	Replies Edge
	Points  uint8
}

func (a Arm) Rating() uint64 {
	if a.Replies.Questions == 0 {
		return 2
	}
	return uint64(a.Points)
}

type Context struct{ Solo, Council Arm }

// Invitations is local to one group. Rotated remembers a decision through
// subsequent slots, including temporary positive credit, without asking again.
type Invitations struct {
	New, Returning Context
	Rotated        bool
	Pending        bool `json:",omitempty"`
}

func (g Invitations) Totals() (opportunities, calls uint32) {
	calls = g.New.Council.Replies.Questions + g.Returning.Council.Replies.Questions
	opportunities = calls + g.New.Solo.Replies.Questions + g.Returning.Solo.Replies.Questions
	if g.Pending {
		opportunities++
		if g.Rotated {
			calls++
		}
	}
	return
}

func (g Invitations) valid(h *row) bool {
	var count, calls uint64
	for _, c := range []Context{g.New, g.Returning} {
		for _, a := range []Arm{c.Solo, c.Council} {
			if a.Points > 8 || a.Replies.Matches > a.Replies.Questions || a.Replies.Questions == 0 && a.Points != 0 {
				return false
			}
			count += uint64(a.Replies.Questions)
		}
		calls += uint64(c.Council.Replies.Questions)
	}
	b := h.Balance
	if g.Pending {
		if b.Tried != 1 || b.Skipped != 0 || h.Credit == 0 || h.Credit == 8 || !h.hasAlternative() {
			return false
		}
		expected := b.Last
		if g.Rotated {
			calls++
			expected = b.Previous
		}
		if h.Active+1 != expected {
			return false
		}
		count++
	}
	if count > uint64(b.Revisits) {
		return false
	}
	return !g.Rotated || calls > 0 && b.Tried > 0 && b.Tried < h.Used && b.Skipped == 0 && h.hasAlternative()
}

func (h *row) hasAlternative() bool {
	b := h.Balance
	return h.Used >= 2 && b.Last == h.Familiar[h.Used-1]+1 && b.Previous != 0 && h.archived(b.Previous-1)
}

// Invitation describes the decision before a group has an occasion to ask.
// A cached answer can affect the order without another consultation.
type Invitation struct {
	Opportunity, Consult, Cached bool
}

func (r *Reader) invitation(i int) Invitation {
	h := &r.data.Rows[i]
	if h.Credit != 0 {
		return Invitation{}
	}
	if r.recall < CachedCouncil {
		return Invitation{Consult: r.council()}
	}
	b, g := h.Balance, h.Invitations
	first := b.Tried == 0 || b.Skipped >= r.wait(i)
	if !must(policy.Possible(first, h.Used > 0 && h.Familiar[h.Used-1]+1 == b.Last, b.Previous != 0 && h.archived(b.Previous-1))) {
		return Invitation{Cached: !first && g.Rotated}
	}
	returning := must(policy.Returning(uint64(b.Score)))
	call := returning
	switch r.recall {
	case CachedCouncil:
		call = true
	case AlternateCouncil:
		total, _ := g.Totals()
		call = total%2 == 0
	case LearnedCouncil, ConfirmedCouncil:
		c := g.New
		if returning {
			c = g.Returning
		}
		s, a := c.Solo, c.Council
		call = must(policy.Invite(s.Rating(), a.Rating(), returning, s.Replies.Questions > 0, a.Replies.Questions > 0, (s.Replies.Questions+a.Replies.Questions)%8 == 7))
	}
	return Invitation{Opportunity: true, Consult: call}
}

// Advice previews a choice and its supporting practice history, by value.
// Only call the second strategist when Consult is true.
func (r *Reader) Advice(group int) (Invitation, Invitations, error) {
	if group < 0 || group >= Groups {
		return Invitation{}, Invitations{}, errors.New("partners: unknown group")
	}
	return r.invitation(group), r.data.Rows[group].Invitations, nil
}

func (h *row) grade(d Invitation, match bool) {
	g := &h.Invitations
	c := &g.New
	if must(policy.Returning(uint64(h.Balance.Score))) {
		c = &g.Returning
	}
	a := &c.Solo
	if d.Consult {
		a = &c.Council
	}
	a.Points = uint8(must(policy.Revise(a.Rating(), match)))
	a.Replies.Questions++
	if match {
		a.Replies.Matches++
	}
	g.Rotated = d.Consult
}
