package partners

import (
	"errors"
	"slices"

	"github.com/WillBeebe/memoria/neighborhood/partners/internal/policy"
)

// Balance stores only observations made by this group. Last and Previous use
// one-based IDs so zero denotes missing evidence. Tried and Skipped count
// archive slots and discoveries since the start of this pass.
type Balance struct {
	Score, Last, Previous, Tried, Skipped       uint8
	Settled                                     bool
	Searches, Revisits, FamiliarWins, NovelWins uint32
}

func (h *row) archived(peer uint8) bool {
	return slices.Contains(h.Familiar[:h.Used], peer)
}
func (h *row) startBalance() {
	b := &h.Balance
	if *b != (Balance{}) || h.Used == 0 {
		return
	}
	b.Score = 2
	if h.Credit > 0 && h.archived(h.Active) {
		b.Last = h.Active + 1
		b.Settled = true
	}
}

func (b Balance) valid(h *row, count uint64) bool {
	if b == (Balance{}) {
		return true
	}
	if b.Score > 4 || b.Tried > h.Used || b.Skipped > 32 || b.Revisits > b.Searches || uint64(b.Searches) > count ||
		uint64(b.FamiliarWins)+uint64(b.NovelWins) > count || b.Previous != 0 && (b.Last == 0 || b.Last == b.Previous) {
		return false
	}
	for _, p := range []uint8{b.Last, b.Previous} {
		if p != 0 && (p > Groups || h.Edges[p-1].Matches < 4) {
			return false
		}
	}
	return !b.Settled || b.Last != 0 && h.Active+1 == b.Last && h.Credit > 0
}

func (r *Reader) updatePool() {
	if r.recall != Pooled {
		return
	}
	sum := 0
	for i := range r.data.Rows {
		if r.data.Rows[i].Balance == (Balance{}) {
			sum += 2
		} else {
			sum += int(r.data.Rows[i].Balance.Score)
		}
	}
	r.mean = uint8((sum + Groups/2) / Groups)
}

func (r *Reader) wait(i int) uint8 {
	score := r.data.Rows[i].Balance.Score
	if r.data.Rows[i].Balance == (Balance{}) {
		score = 2
	}
	switch r.recall {
	case Frequent:
		score = 4
	case Responsive, ResponsiveCouncil, CachedCouncil, AlternateCouncil, ScoreCouncil, LearnedCouncil, ConfirmedCouncil:
		return uint8(must(policy.Backoff(uint64(score))))
	case Medium, FixedCouncil:
		score = 2
	case Sparse:
		score = 0
	case Pooled:
		score = r.mean
	}
	return uint8(must(policy.Interval(uint64(score))))
}

// Preference exposes a copy for monitoring without granting write access.
func (r *Reader) Preference(group int) (Balance, error) {
	if group < 0 || group >= Groups || r.recall < Frequent {
		return Balance{}, errors.New("partners: no balance for group")
	}
	b := r.data.Rows[group].Balance
	if b == (Balance{}) {
		b.Score = 2
	}
	return b, nil
}

// Proposal is the memory specialist's view before any current reply.
// First is the default lead. Backup heads the alternate ordering. Both
// candidates are at the same position in their respective archive passes.
type Proposal struct {
	Group               int
	Tick                uint64
	First, Last, Backup int
	Standard, Alternate int
	Discovery           int
	Open, Due           bool
}

type Response struct {
	Group     int
	Tick      uint64
	Challenge bool
	Discovery int
}

func (r *Reader) discovery(group int) (uint8, uint8) {
	h := &r.data.Rows[group]
	cursor := h.Cursor
	for h.archived(r.order[group][cursor]) {
		cursor = (cursor + 1) % eligible
	}
	return r.order[group][cursor], cursor
}

func (r *Reader) propose(i int) Proposal {
	h := &r.data.Rows[i]
	b := h.Balance
	peer, _ := r.discovery(i)
	due := b.Skipped >= r.wait(i)
	slot := b.Tried
	if due {
		slot = 0
	}
	offer := Proposal{Group: i, Tick: r.Last(), First: -1, Last: int(b.Last) - 1, Backup: -1, Standard: -1, Alternate: -1, Discovery: int(peer), Open: slot < h.Used, Due: due}
	if !offer.Open {
		return offer
	}
	// Rotate, never duplicate or erase a candidate in an archive pass.
	offer.First = int(h.Familiar[h.Used-1])
	offer.Standard = int(h.Familiar[h.Used-1-slot])
	if b.Previous != 0 {
		if j := slices.Index(h.Familiar[:h.Used], b.Previous-1); j >= 0 {
			offer.Backup = int(b.Previous) - 1
			offer.Alternate = int(h.Familiar[(j+int(h.Used)-int(slot))%int(h.Used)])
		}
	}
	return offer
}

func (r *Reader) council() bool {
	return r.recall == Consilium || r.recall == FixedCouncil || r.recall == ResponsiveCouncil
}

// Propose starts a read-only dialogue. A retained contact needs no search.
func (r *Reader) Propose(group int) (Proposal, error) {
	if group < 0 || group >= Groups || !r.invitation(group).Consult {
		return Proposal{}, errors.New("partners: no open discussion")
	}
	return r.propose(group), nil
}

// Counter is the discovery specialist's independent response. It challenges
// leading with the recently failed contact, even if that contact was strong.
func (p Proposal) Counter() Response {
	return Response{Group: p.Group, Tick: p.Tick, Challenge: must(policy.Challenge(p.First >= 0, p.First == p.Last)), Discovery: p.Discovery}
}

func (p Proposal) decide(reply Response) (uint8, policy.Selection) {
	if !p.Open {
		return uint8(reply.Discovery), policy.SelectionExplore
	}
	if must(policy.Negotiate(p.Open, reply.Challenge, p.Backup >= 0)) {
		return uint8(p.Alternate), policy.SelectionRecall
	}
	return uint8(p.Standard), policy.SelectionRecall
}

// Agree checks a returned message against this reader's current sealed plan.
// The caller can decline to spend the question on a mismatched transcript.
func (r *Reader) Agree(p Proposal, reply Response) (int, error) {
	now, err := r.Propose(p.Group)
	if err != nil || p != now || reply != p.Counter() {
		return 0, errors.New("partners: invalid or stale discussion")
	}
	peer, _ := p.decide(reply)
	return int(peer), nil
}

func (r *Reader) balanced(i int) (uint8, policy.Selection) {
	h := &r.data.Rows[i]
	if h.Credit > 0 {
		return h.Active, policy.SelectionKeep
	}
	d := r.invitation(i)
	if d.Cached {
		return uint8(r.propose(i).Alternate), policy.SelectionRecall
	}
	if d.Consult {
		p := r.propose(i)
		return p.decide(p.Counter())
	}
	b := h.Balance
	wait := r.wait(i)
	act := must(policy.Search(0, b.Tried < h.Used, uint64(b.Skipped), uint64(wait), h.Used > 0))
	if act == policy.SelectionRecall {
		slot := b.Tried
		if b.Skipped >= wait {
			slot = 0
		}
		return h.Familiar[h.Used-1-slot], act
	}
	peer, _ := r.discovery(i)
	return peer, act
}

func (r *Reader) record(i int, peer uint8, act policy.Selection, match bool) {
	h := &r.data.Rows[i]
	if r.recall < Frequent {
		h.resolve(peer, act, match, r.recall)
		return
	}
	b := &h.Balance
	if *b == (Balance{}) {
		b.Score = 2
	}
	if act != policy.SelectionKeep {
		if r.recall >= CachedCouncil {
			if d := r.invitation(i); d.Opportunity {
				if r.recall == ConfirmedCouncil {
					h.Invitations.Rotated = d.Consult
					h.Invitations.Pending = true
				} else {
					h.grade(d, match)
				}
			}
		}
		b.Searches++
		if b.Skipped >= r.wait(i) {
			b.Tried, b.Skipped = 0, 0
		}
		if act == policy.SelectionRecall {
			b.Tried++
			b.Revisits++
			if b.Tried >= h.Used {
				h.Invitations.Rotated = false
			}
		} else {
			if r.recall >= Responsive && h.Used > 0 && b.Skipped == 0 && b.Tried == h.Used {
				b.Score = uint8(must(policy.Reconsider(uint64(b.Score), false)))
			}
			_, h.Cursor = r.discovery(i)
			b.Skipped++
		}
	}
	familiar := h.archived(peer)
	h.resolve(peer, act, match, r.recall)
	if h.Invitations.Pending && must(policy.Resolved(uint64(h.Credit))) {
		h.grade(Invitation{Consult: h.Invitations.Rotated}, h.Credit == 8)
		h.Invitations.Pending = false
	}
	if h.Credit == 0 {
		b.Settled = false
	}
	if h.Credit == 8 && !b.Settled {
		if b.Last != 0 {
			if r.recall >= Responsive {
				b.Score = uint8(must(policy.Reconsider(uint64(b.Score), familiar)))
			} else {
				b.Score = uint8(must(policy.Adapt(uint64(b.Score), familiar)))
			}
			if familiar {
				b.FamiliarWins++
			} else {
				b.NovelWins++
			}
		}
		if b.Last != peer+1 {
			b.Previous, b.Last = b.Last, peer+1
		}
		b.Settled = true
		h.Invitations.Rotated = false
		b.Tried, b.Skipped = 0, 0
	}
}
