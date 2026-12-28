package planner

import (
	"slices"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	for _, tc := range []struct {
		reply, op string
		queries   []string
	}{
		{`{"operation":"min","queries":["Bonn founded","Moscow founded","Corfu founded"]}`, "min", []string{"Bonn founded", "Moscow founded", "Corfu founded"}},
		{`{"operation":"max","queries":["Δέλτα","Côte"]}`, "max", []string{"Δέλτα", "Côte"}},
		{`{"operation":"birthplace","queries":["Island Tales"]}`, "birthplace", []string{"Island Tales"}},
		{`{"operation":"title","queries":["born in Leipzig"]}`, "title", []string{"born in Leipzig"}},
		{`{"entities":["Birch","Oak"],"property":"born","select":"earliest"}`, "min", []string{"Birch year born", "Oak year born"}},
		{`{"entities":["Elm","Oak","Pine"],"property":"founded","select":"latest"}`, "max", []string{"Elm year founded", "Oak year founded", "Pine year founded"}},
		{`{"entities":["Oak","Elm"],"property":"feet","select":"smallest"}`, "min", []string{"Oak feet", "Elm feet"}},
		{`{"entities":["Elm","Oak"],"property":"acres","select":"largest"}`, "max", []string{"Elm acres", "Oak acres"}},
		{`{"entities":["Island Tales"],"property":"birthplace","select":"birthplace"}`, "birthplace", []string{"Island Tales"}},
		{`{"entities":["born in Leipzig"],"property":"title","select":"title"}`, "title", []string{"born in Leipzig"}},
	} {
		p, ok := Decode(tc.reply)
		if !ok || p.Operation != tc.op || !slices.Equal(p.Queries, tc.queries) {
			t.Errorf("Decode(%s) = %+v, %t", tc.reply, p, ok)
		}
	}
}

func TestInvalidPlans(t *testing.T) {
	for _, raw := range []string{
		"", "null", "{", `{"operation":42}`,
		`{"operation":"sum","queries":["elm","oak"]}`,
		`{"operation":"min","queries":["elm"]}`,
		`{"operation":"max","queries":["oak","birch","elm","fir"]}`,
		`{"operation":"title","queries":["oak","birch"]}`,
		`{"operation":"birthplace","queries":[]}`,
		`{"operation":"min","queries":["","","elm"]}`,
		`{"operation":"min","queries":["oak year","  OAK\tYear "]}`,
		`{"operation":"max","queries":["oak","1,794!"]}`,
		`{"operation":"title","queries":["` + strings.Repeat("a", 513) + `"]}`,
		`{"entities":["oak"," "],"property":"born","select":"earliest"}`,
		`{"entities":["oak","OAK"],"property":"born","select":"latest"}`,
		`{"entities":["oak"],"property":"feet","select":"largest"}`,
		`{"entities":["oak","elm"],"property":"feet","select":"mean"}`,
		`{"entities":"elm","property":"title","select":"title"}`,
	} {
		if p, ok := Decode(raw); ok {
			t.Errorf("Decode(%s) unexpectedly accepted %+v", raw, p)
		}
	}
}
