package catalog_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/catalog"
)

const scope = "library/notes"

func view(t *testing.T, c *engine.Coordinator, scopes ...string) engine.View {
	t.Helper()
	v, err := c.View(scopes...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func save(t *testing.T, c *engine.Coordinator) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := c.Save(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCanonicalPublication(t *testing.T) {
	c := engine.New()
	notes := []catalog.Note{{"Z-1", "  Read <this>\n"}, {"a", "Signal"}, {"B_2", "Été"}}
	groups := []catalog.Group{{"titles", []string{"a", "B_2"}}, {"my-notes", []string{"Z-1"}}}
	if v, err := catalog.Publish(c, scope, 0, notes, groups); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if notes[0].ID != "Z-1" || groups[0].IDs[0] != "a" {
		t.Fatal("sorted inputs in place")
	}
	frozen := view(t, c, scope)
	other := engine.New()
	slices.Reverse(notes)
	slices.Reverse(groups[0].IDs)
	slices.Reverse(groups)
	if _, err := catalog.Publish(other, scope, 0, notes, groups); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(save(t, c), save(t, other)) {
		t.Fatal("input order changed snapshot")
	}

	want := []catalog.Room{{"my-notes", []catalog.Note{{"Z-1", "  Read <this>\n"}}}, {"titles", []catalog.Note{{"B_2", "Été"}, {"a", "Signal"}}}}
	for range 2 {
		rooms, v, err := catalog.Open(frozen, scope)
		if err != nil || v != 1 || !reflect.DeepEqual(rooms, want) {
			t.Fatal(rooms, v, err)
		}
		rooms[0].Notes[0].Text = "interference"
		notes[0].Text = "changed"
	}
}

func TestRejectBadPartitionAtomically(t *testing.T) {
	c := engine.New()
	notes := []catalog.Note{{"A", "one"}, {"B", "two"}}
	both := []catalog.Group{{"all", []string{"A", "B"}}}
	if _, err := catalog.Publish(c, scope, 0, notes, both); err != nil {
		t.Fatal(err)
	}
	original := save(t, c)
	reject := func(notes []catalog.Note, plan []catalog.Group) {
		t.Helper()
		if n, err := catalog.Publish(c, scope, 1, notes, plan); n != 0 || !errors.Is(err, catalog.ErrPlan) {
			t.Fatalf("accepted invalid partition, version=%d err=%v", n, err)
		}
		if !bytes.Equal(save(t, c), original) {
			t.Fatal("partial publication")
		}
	}
	reject(nil, nil)
	reject([]catalog.Note{notes[0], notes[0]}, both)
	reject(make([]catalog.Note, catalog.MaxNotes+1), both)
	reject(notes, make([]catalog.Group, catalog.MaxRooms+1))
	for _, plan := range [][]catalog.Group{
		nil,
		{{"a", nil}, {"b", []string{"A", "B"}}},
		{{"a", []string{"A"}}},
		{{"a", []string{"A", "C"}}},
		{{"a", []string{"B", "B"}}},
		{{"a", []string{"A"}}, {"b", []string{"A"}}},
		{{"a", []string{"A"}}, {"a", []string{"B"}}},
		{{"a", []string{"A", "B", "C"}}},
		{{"a", []string{"A", strings.Repeat("a", 129)}}},
	} {
		reject(notes, plan)
	}
	for _, name := range []string{"", "a b", "A", "_", "a/b", "a_b", "-b", "é", "..", strings.Repeat("a", 64)} {
		reject(notes, []catalog.Group{{name, []string{"A", "B"}}})
	}
	for _, id := range []string{"", "a b", "a/b", "-b", "é", "..", strings.Repeat("a", 129)} {
		reject([]catalog.Note{{id, "test"}}, []catalog.Group{{"abc", []string{id}}})
	}
	for _, text := range []string{"", " \t\n", "stop\xff", strings.Repeat("a", catalog.MaxNoteBytes+1)} {
		reject([]catalog.Note{{"A", text}, notes[1]}, both)
	}
	var ids []string
	var big []catalog.Note
	payload := strings.Repeat("x", catalog.MaxNoteBytes)
	for i := 0; i <= catalog.MaxCatalogBytes/catalog.MaxNoteBytes; i++ {
		id := fmt.Sprintf("n%d", i)
		ids = append(ids, id)
		big = append(big, catalog.Note{id, payload})
	}
	reject(big, []catalog.Group{{"big", ids}})
}

func TestExportPinnedSubset(t *testing.T) {
	c := engine.New()
	const hidden = "conversations/private"
	notes := []catalog.Note{{"A", "1787"}, {"B", "secret-text"}}
	groups := []catalog.Group{{"books", []string{"A"}}, {"private", []string{"B"}}}
	if _, err := c.Publish(hidden, 0, []byte("private-scope")); err != nil {
		t.Fatal(err)
	}
	for i := range uint64(2) {
		if _, err := catalog.Publish(c, scope, i, notes, groups); err != nil {
			t.Fatal(err)
		}
	}
	v := view(t, c, scope, hidden)
	notes[0].Text = "changed"
	if _, err := catalog.Publish(c, scope, 2, notes, groups); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{nil, {"books", "unknown"}, {"books", "books"}, {"*"}, {"books", "private", "extra"}} {
		if dst, err := catalog.Export(v, scope, names...); dst != nil || !errors.Is(err, catalog.ErrSelection) {
			t.Fatal(names, dst, err)
		}
	}
	dst, err := catalog.Export(v, scope, "books")
	if err != nil {
		t.Fatal(err)
	}
	b := save(t, dst)
	for _, secret := range []string{"secret-text", "private", "changed"} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatalf("leaked %s", secret)
		}
	}
	reader, err := engine.Load(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	subset := view(t, reader, scope, hidden)
	if _, _, err := subset.Read(hidden); !errors.Is(err, engine.ErrMissing) {
		t.Fatal(err)
	}
	rooms, n, err := catalog.Open(subset, scope)
	if err != nil || n != 1 || !reflect.DeepEqual(rooms, []catalog.Room{{"books", []catalog.Note{{"A", "1787"}}}}) {
		t.Fatal(rooms, n, err)
	}
	if _, _, err := catalog.Open(view(t, c, "library"), scope); !errors.Is(err, engine.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := catalog.Export(view(t, c, hidden), scope, "books"); !errors.Is(err, engine.ErrDenied) {
		t.Fatal(err)
	}
}

func TestMalformedCatalog(t *testing.T) {
	const raw = `{"schema":"memoria-catalog-v1","rooms":[{"name":"a","notes":[{"id":"A","text":"X"}]},{"name":"b","notes":[{"id":"B","text":"Y"}]}]}`
	for _, s := range []string{
		"", raw + " ", raw + "{}", raw[:12],
		strings.Replace(raw, "-v1", "-v2", 1),
		strings.Replace(raw, `"schema"`, `"schema":null,"schema"`, 1),
		strings.Replace(raw, `"name":"a"`, `"name":"z"`, 1),
		strings.Replace(raw, `"name":"b"`, `"name":"a"`, 1),
		strings.Replace(raw, `"id":"B"`, `"id":"A"`, 1),
		strings.Replace(raw, `"text":"X"`, `"text":""`, 1),
		strings.Replace(raw, `"text":"X"`, `"text":"a","text":"X"`, 1),
		strings.Replace(raw, `"text":"Y"`, `"text":"Y","extra":42`, 1),
		strings.Replace(raw, "X", "\xff", 1),
		strings.Replace(raw, `{"id":"A","text":"X"}`, `{"id":"Z","text":"Y"},{"id":"A","text":"X"}`, 1),
		strings.Replace(raw, `{"id":"A","text":"X"}`, "", 1),
		`{"schema":"memoria-catalog-v1","rooms":[]}`,
	} {
		c := engine.New()
		if _, err := c.Publish(scope, 0, []byte(s)); err != nil {
			t.Fatal(err)
		}
		rooms, n, err := catalog.Open(view(t, c, scope), scope)
		if rooms != nil || n != 0 || !errors.Is(err, catalog.ErrCatalog) {
			t.Fatalf("accepted malformed input %q", s)
		}
	}
}

func TestCompetingReorganizations(t *testing.T) {
	c := engine.New()
	notes := []catalog.Note{{"a", "alpha"}, {"b", "beta"}}
	if _, err := catalog.Publish(c, scope, 0, notes, []catalog.Group{{"initial", []string{"a", "b"}}}); err != nil {
		t.Fatal(err)
	}
	v := view(t, c, scope)
	var wg sync.WaitGroup
	const count = 16
	winners := make(chan string, count)
	for i := range count {
		wg.Go(func() {
			name := fmt.Sprintf("worker-%d", i)
			n, err := catalog.Publish(c, scope, 1, notes, []catalog.Group{{name, []string{"a"}}, {"second", []string{"b"}}})
			if err == nil && n == 2 {
				winners <- name
			} else if !errors.Is(err, engine.ErrStale) || n != 0 {
				t.Errorf("unexpected result %d %v", n, err)
			}
			old, version, err := catalog.Open(v, scope)
			if err != nil || version != 1 || len(old) != 1 || old[0].Name != "initial" {
				t.Errorf("pinned read changed: %v %d %v", old, version, err)
			}
		})
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatalf("won %d publications", len(winners))
	}
	got, n, err := catalog.Open(view(t, c, scope), scope)
	if err != nil || n != 2 || len(got) != 2 || got[0].Name != "second" || got[1].Name != <-winners {
		t.Fatal(got, n, err)
	}
}

func TestValidateBeforeDispatch(t *testing.T) {
	batch := []catalog.Note{{"z", "Résumé"}, {"B_2", strings.Repeat("x", catalog.MaxNoteBytes)}}
	if err := catalog.Validate(batch); err != nil {
		t.Fatal(err)
	}
	if batch[0].ID != "z" {
		t.Fatal("validation sorted caller's input")
	}
	for _, bad := range [][]catalog.Note{
		nil, make([]catalog.Note, catalog.MaxNotes+1), {batch[0], batch[0]},
		{{"question?", "invalid ID"}}, {{"a", ""}}, {{"a", "\xff"}},
		{{"a", strings.Repeat("a", catalog.MaxNoteBytes+1)}},
	} {
		if err := catalog.Validate(bad); !errors.Is(err, catalog.ErrPlan) {
			t.Fatal("missed invalid input")
		}
	}
}

func ExampleExport() {
	c := engine.New()
	notes := []catalog.Note{{ID: "p1", Text: "Return the atlas."}, {ID: "p2", Text: "Call the museum."}}
	groups := []catalog.Group{{Name: "books", IDs: []string{"p1"}}, {Name: "calls", IDs: []string{"p2"}}}
	if _, err := catalog.Publish(c, "reader/notes", 0, notes, groups); err != nil {
		panic(err)
	}
	grant, err := c.View("reader/notes")
	if err != nil {
		panic(err)
	}
	dst, err := catalog.Export(grant, "reader/notes", "books")
	if err != nil {
		panic(err)
	}

	reader, err := dst.View("reader/notes")
	if err != nil {
		panic(err)
	}
	rooms, _, err := catalog.Open(reader, "reader/notes")
	if err != nil {
		panic(err)
	}
	for _, r := range rooms {
		fmt.Println(r.Name, r.Notes[0].Text)
	}
	// Output:
	// books Return the atlas.
}
