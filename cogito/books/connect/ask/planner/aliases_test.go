package planner

import (
	"slices"
	"testing"
)

func TestAliasCompiler(t *testing.T) {
	for _, tc := range []struct {
		raw, op string
		queries []string
	}{
		{`{"entities":["Aster","Birch"],"property":"birth_date","select":"earliest"}`, "min", []string{"Aster year born", "Birch year born"}},
		{`{"entities":["Oak","Pine"],"property":"height_in_metres","select":"largest"}`, "max", []string{"Oak metres", "Pine metres"}},
		{`{"entities":["Oak","Pine"],"property":"height","select":"largest"}`, "max", []string{"Oak feet", "Pine feet"}},
		{`{"entities":["Amber","Skies"],"property":"birthplace","select":"birthplace"}`, "birthplace", []string{"Amber Skies"}},
	} {
		p, ok := Decode(Aliases(tc.raw))
		if !ok || p.Operation != tc.op || !slices.Equal(p.Queries, tc.queries) {
			t.Errorf("compiled %s as %+v", tc.raw, p)
		}
	}
}
