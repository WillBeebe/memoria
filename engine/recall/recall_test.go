package recall_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
)

const scope = "practice/one"

func fixture(t *testing.T) (*engine.Coordinator, *recall.Reader) {
	t.Helper()
	c := engine.New()
	notes := []catalog.Note{
		{ID: "a", Text: "wind water WATER"},
		{ID: "b", Text: "GARNET"},
		{ID: "c", Text: "wind water"},
		{ID: "d", Text: "water ΑΘΉΝΑ ٣٤"},
		{ID: "e", Text: "water Δ 山 9"},
		{ID: "f", Text: "water the"},
	}
	groups := []catalog.Group{
		{Name: "west", IDs: []string{"f", "c", "e", "d"}},
		{Name: "east", IDs: []string{"b", "a"}},
	}
	if _, err := catalog.Publish(c, scope, 0, notes, groups); err != nil {
		t.Fatal(err)
	}
	v, err := c.View(scope)
	if err != nil {
		t.Fatal(err)
	}
	r, err := recall.Open(v, scope)
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

func TestRanking(t *testing.T) {
	_, r := fixture(t)
	// Each weight is rounded down separately. Even with the west room
	// excluded, wind (3333) and water (1666) together lose to garnet (5000).
	for _, tc := range []struct {
		name, question string
		ids            []string
		limit          int
		want           []string
	}{
		{"frequency across rooms", "Garnet, water WIND wind", []string{"a", "b"}, 16, []string{"b", "a"}},
		{"aggregate over tokens", "wind + water", []string{"d", "c", "f"}, 2, []string{"c", "d"}},
		{"document repetitions", "water", []string{"c", "a", "f"}, 2, []string{"a", "c"}},
		{"lexical cutoff", "water wind", []string{"c", "a"}, 1, []string{"a"}},
		{"unicode", "αθήνα_٣٤", []string{"b", "d"}, 1, []string{"d"}},
		{"single rune", "Δ 山 9", []string{"e"}, 1, []string{}},
		{"no stemming", "waters", []string{"d"}, 1, []string{}},
		{"no stopwords", "THE", []string{"f"}, 1, []string{"f"}},
		{"unselected matches", "garnet", []string{"a", "c"}, 16, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.ids)
			hits, err := r.Search(tc.question, tc.ids, tc.limit)
			if err != nil || hits == nil {
				t.Fatalf("hits=%v err=%v", hits, err)
			}
			got := make([]string, len(hits))
			for i, h := range hits {
				got[i] = h.ID
			}
			if !slices.Equal(got, tc.want) || !slices.Equal(tc.ids, before) {
				t.Fatalf("hits=%v ids=%v", got, tc.ids)
			}
		})
	}
}

func TestInvalidRequests(t *testing.T) {
	_, r := fixture(t)
	for _, q := range []string{"", " \t\n", "\xff", strings.Repeat("x", 16<<10+1)} {
		if hits, err := r.Search(q, []string{"a"}, 1); !errors.Is(err, recall.ErrQuery) || hits != nil {
			t.Fatal("accepted invalid question")
		}
	}
	for _, ids := range [][]string{nil, {}, {"a", "a"}, {"a", "unknown"}, {"a", ""}, {"a", "b", "c", "d", "e", "f", "g"}, {strings.Repeat("a", 129)}} {
		if hits, err := r.Search("wind", ids, 1); !errors.Is(err, recall.ErrQuery) || hits != nil {
			t.Fatal("accepted invalid selection")
		}
	}
	for _, limit := range []int{-1, 0, 17} {
		if hits, err := r.Search("wind", []string{"a"}, limit); !errors.Is(err, recall.ErrQuery) || hits != nil {
			t.Fatal("accepted invalid limit")
		}
	}
	if r, err := recall.Open(engine.View{}, scope); !errors.Is(err, engine.ErrDenied) || r != nil {
		t.Fatal("opened ungranted scope")
	}
}

func TestPinnedInventory(t *testing.T) {
	c, r := fixture(t)
	if _, err := catalog.Publish(c, scope, 1, []catalog.Note{{ID: "b", Text: "new version"}}, []catalog.Group{{Name: "one", IDs: []string{"b"}}}); err != nil {
		t.Fatal(err)
	}
	want := []catalog.Group{
		{Name: "east", IDs: []string{"a", "b"}},
		{Name: "west", IDs: []string{"c", "d", "e", "f"}},
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			groups, version := r.Inventory()
			if version != 1 || !reflect.DeepEqual(groups, want) {
				t.Error("changed inventory")
				return
			}
			groups[0].Name = "local"
			groups[0].IDs[0] = "changed"
			hits, err := r.Search("garnet", []string{"a", "b"}, 2)
			if err != nil || !slices.Equal(hits, []catalog.Note{{ID: "b", Text: "GARNET"}}) {
				t.Error("changed hit")
				return
			}
			hits[0].Text = "local"
		})
	}
	wg.Wait()
}
