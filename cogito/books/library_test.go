package books_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/cogito/books"
)

func shelf(t *testing.T) (string, *books.Writer) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shelf")
	w, err := books.Create(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return dir, w
}

func add(t *testing.T, w *books.Writer, title string, data []byte) {
	t.Helper()
	if err := w.Add(title, "file:///"+title, data); err != nil {
		t.Fatal(err)
	}
}

func freeze(t *testing.T, w *books.Writer) string {
	t.Helper()
	p, err := w.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func reload(t *testing.T, dir, pin string) *books.Library {
	t.Helper()
	l, err := books.Open(dir, pin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func verifyBook(t *testing.T, l *books.Library, id int, data []byte) {
	t.Helper()
	for page := 0; len(data) > 0; page++ {
		n := min(books.PageSize, len(data))
		got, err := l.Page(id, page)
		if err != nil || !bytes.Equal(got, data[:n]) {
			t.Fatalf("book %d page %d failed, error %v", id, page, err)
		}
		data = data[n:]
	}
}

func TestAppendAndReload(t *testing.T) {
	one := bytes.Repeat([]byte("a first book with Unicode π, NUL\x00 and CRLF\r\n"), 105)
	two := []byte("another book and more words\r\n")
	dir, w := shelf(t)
	if _, err := books.Create(dir); err == nil {
		t.Fatal("opened existing shelf for writing")
	}
	if err := w.Add("", "", nil); err == nil {
		t.Fatal("accepted empty text")
	}
	add(t, w, "first", one)
	first := freeze(t, w)
	old := reload(t, dir, first)
	add(t, w, "second", two)
	second := freeze(t, w)
	if first == second || freeze(t, w) != second {
		t.Fatal("pin changed without new data, or failed to change on append")
	}
	fresh := reload(t, dir, second)
	if fresh.Size() != int64(len(one)+len(two)) || fresh.Books[1].Start != int64(len(one)) {
		t.Fatal("incorrect size or unaligned second book start")
	}
	verifyBook(t, fresh, 1, one)
	verifyBook(t, fresh, 2, two)
	for _, loc := range [][2]int{{0, 0}, {1, -1}, {1, 2}, {2, 1}, {3, 0}} {
		if _, err := fresh.Page(loc[0], loc[1]); err == nil {
			t.Errorf("accepted invalid address %v", loc)
		}
	}
	for _, l := range []*books.Library{old, reload(t, dir, first)} {
		verifyBook(t, l, 1, one)
		if _, err := l.Page(2, 0); err == nil || l.Size() != int64(len(one)) {
			t.Fatal("old checkpoint exposed a later page")
		}
		if m, err := l.Find(two); err != nil || m.Book != 0 || m.Candidates != 0 {
			t.Fatalf("later routes leaked into old checkpoint %+v, error %v", m, err)
		}
	}
	live, err := w.Find(two)
	got, readErr := fresh.Find(two)
	if err != nil || readErr != nil || live.Book != 2 || !reflect.DeepEqual(live, got) {
		t.Fatalf("reload mismatch %+v and %+v, errors %v %v", live, got, err, readErr)
	}

	// Freezing a prefix should have no effect on the final checkpoint.
	_, other := shelf(t)
	add(t, other, "first", one)
	add(t, other, "second", two)
	if freeze(t, other) != second {
		t.Fatal("identical input yielded a different final pin")
	}
}

func corrupt(t *testing.T, name string, pos int) {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	raw[pos] ^= 1
	if err := os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRejectsDamagedFiles(t *testing.T) {
	for _, name := range []string{"manifest", "anchors", "truncated anchors", "truncated pages"} {
		t.Run(name, func(t *testing.T) {
			dir, w := shelf(t)
			add(t, w, "book", []byte("a single four-word quotation"))
			pin := freeze(t, w)
			switch name {
			case "manifest":
				// Change only the title. The directory and JSON remain valid.
				path := filepath.Join(dir, pin+".json")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				i := bytes.Index(raw, []byte("book"))
				if i < 0 {
					t.Fatal("missing title")
				}
				corrupt(t, path, i)
			case "anchors":
				corrupt(t, filepath.Join(dir, "anchors"), 0)
			default:
				if err := os.Truncate(filepath.Join(dir, strings.TrimPrefix(name, "truncated ")), 1); err != nil {
					t.Fatal(err)
				}
			}
			if l, err := books.Open(dir, pin); err == nil {
				l.Close()
				t.Fatal("opened damaged library")
			}
		})
	}
}

func TestContinuationRequiresVerifiedPage(t *testing.T) {
	dir, w := shelf(t)
	cue := []byte("four words across pages")
	text := append(bytes.Repeat([]byte{' '}, books.PageSize-len(cue)-1), cue...)
	text = append(text, bytes.Repeat([]byte(" more"), 40)...)
	add(t, w, "book", text)
	pin := freeze(t, w)
	if got, err := w.Find(cue); err != nil || got.Book != 1 || got.Pages != 2 || len(got.Next) != books.Continuation {
		t.Fatalf("initial cross-page search %+v, error %v", got, err)
	}
	corrupt(t, filepath.Join(dir, "pages"), books.PageSize)
	l := reload(t, dir, pin)
	if _, err := l.Page(1, 0); err != nil {
		t.Fatalf("unrelated page became unreadable %v", err)
	}
	if _, err := l.Page(1, 1); err == nil {
		t.Error("corrupt page accepted")
	}
	if m, err := l.Find(cue); err == nil || m.Book != 0 || len(m.Next) != 0 {
		t.Fatal("corrupt continuation was treated as a match or ordinary abstention")
	}
}
