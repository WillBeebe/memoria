package speculate

import "errors"

// Near is the shared short forecast indexed by the most recent relay.
// Each immutable row holds the 99.9% and 99.99% bounds for 25 transitions.
type Near struct {
	BankID string
	Rows   [Nodes][4]uint8
}

func (g *Graph) Prepare(bankID string) *Near {
	out := &Near{BankID: bankID}
	for origin := range Nodes {
		var a, b [2*Every + 1]float64
		p, q := a[:], b[:]
		p[0] = 1
		for t := range Every {
			g.expand(origin, 0, 2*t, p, q)
			p, q = q, p
		}
		band := intervals(p, 0, 2*Every, 0)
		out.Rows[origin] = [4]uint8{uint8(band[2].Low), uint8(band[2].High), uint8(band[3].Low), uint8(band[3].High)}
	}
	return out
}
func (n *Near) Save(path string) error { return save(path, n) }
func LoadNear(path, bankID string) (*Near, error) {
	n := new(Near)
	if _, err := load(path, n); err != nil {
		return nil, err
	}
	if n.BankID != bankID {
		return nil, errors.New("wrong source for short forecast")
	}
	for _, r := range n.Rows {
		if !(r[2] <= r[0] && r[0] <= r[1] && r[1] <= r[3] && r[3] <= 2*Every) {
			return nil, errors.New("invalid short band")
		}
	}
	return n, nil
}

func InstallNear(plan Plan, n *Near) (*Monitor, error) {
	if n == nil {
		return nil, errors.New("missing short forecast")
	}
	m, err := Install(plan, Strict)
	if err != nil {
		return nil, err
	}
	m.near = n
	m.position = plan.Origin
	return m, nil
}
func (m *Monitor) side(e Event, extra int) int {
	base := m.plan.Origin
	var b Band
	if m.near != nil {
		base = e.from
		r := m.near.Rows[base]
		b = Band{int(r[2*extra]), int(r[2*extra+1])}
	} else {
		b = m.plan.Bands[e.tick/Every-1][int(m.policy-Sensitive)+extra]
	}
	d := (e.position + Nodes - base) % Nodes
	if d < b.Low {
		return -1
	}
	if d > b.High {
		return 1
	}
	return 0
}
