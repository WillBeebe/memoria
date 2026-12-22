package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func publish(t *testing.T, c *Coordinator, scope string, base uint64, data []byte) {
	t.Helper()
	if v, err := c.Publish(scope, base, data); err != nil || v != base+1 {
		t.Fatalf("publish %q at %d returned %d, %v", scope, base, v, err)
	}
}

func view(t *testing.T, c *Coordinator, names ...string) View {
	t.Helper()
	v, err := c.View(names...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestScopes(t *testing.T) {
	c := New()
	for _, name := range []string{"", "/books", "books/", "books//x", "books/*", "books/../x", "Books", "fred.foo", "a b", "a\\b", "a\x00b", "_bad", strings.Repeat("a", 64), strings.Repeat("a/", 128) + "a"} {
		if _, err := c.Publish(name, 0, nil); !errors.Is(err, ErrScope) {
			t.Errorf("accepted publication to %q", name)
		}
		if _, err := c.View("valid", name); !errors.Is(err, ErrScope) {
			t.Errorf("accepted grant %q", name)
		}
	}
	const name = "books/writer0"
	input := []byte("old")
	publish(t, c, name, 0, input)
	input[0] = 'X'
	publish(t, c, "books", 0, nil)
	publish(t, c, "books/writer0/index", 0, nil)
	publish(t, c, "conversations/fred", 0, nil)
	v := view(t, c, name, "books/inbox0")
	for _, scope := range []string{"books", "books/writer0/index", "conversations/fred", "conversations/absent"} {
		if b, n, err := v.Read(scope); len(b) != 0 || n != 0 || err != ErrDenied {
			t.Errorf("unauthorized scope %q leaked data or availability", scope)
		}
	}
	if _, _, err := view(t, c).Read(name); err != ErrDenied {
		t.Fatal("empty view granted access")
	}
	b, n, err := v.Read(name)
	if string(b) != "old" || n != 1 || err != nil {
		t.Fatalf("unexpected first read %s, %d, %v", b, n, err)
	}
	b[0] = 'Y'
	publish(t, c, name, 1, []byte("new"))
	publish(t, c, "books/inbox0", 0, nil)
	if _, err := c.Publish(name, 1, nil); err != ErrStale {
		t.Fatal("accepted stale write")
	}
	if b, n, err := v.Read(name); string(b) != "old" || n != 1 || err != nil {
		t.Fatal("pinned data mutated")
	}
	if _, n, err := v.Read("books/inbox0"); n != 0 || err != ErrMissing {
		t.Fatal("absence was not pinned")
	}
	if b, n, err := view(t, c, name).Read(name); string(b) != "new" || n != 2 || err != nil {
		t.Fatal("current data or version wrong")
	}
}

func save(t *testing.T, c *Coordinator) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := c.Save(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestSnapshot(t *testing.T) {
	var a, b Coordinator
	publish(t, &a, "books/a", 0, nil)
	for _, c := range []*Coordinator{&a, &b} {
		publish(t, c, "books/b", 0, []byte("old"))
		publish(t, c, "books/b", 1, []byte{0, 255})
	}
	publish(t, &b, "books/a", 0, nil)
	data := save(t, &a)
	if !bytes.Equal(data, save(t, &b)) {
		t.Fatal("snapshot depends on publication order")
	}
	c, err := Load(bytes.NewReader(data))
	if err != nil || !bytes.Equal(data, save(t, c)) {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, n, err := view(t, c, "books/a").Read("books/a"); n != 1 || err != nil {
		t.Fatal("empty payload lost")
	}
	publish(t, c, "books/b", 2, []byte("next"))
	if !bytes.Equal(data, save(t, &a)) {
		t.Fatal("independent publication mutated original")
	}
	for n := 0; n < len(data); n++ {
		if got, err := Load(bytes.NewReader(data[:n])); got != nil || err == nil {
			t.Fatalf("accepted truncation at %d", n)
		}
		changed := bytes.Clone(data)
		changed[n] ^= 1
		if got, err := Load(bytes.NewReader(changed)); got != nil || err == nil {
			t.Fatalf("accepted corruption at %d", n)
		}
	}
	if _, err := Load(bytes.NewReader(append(data, 0))); err == nil {
		t.Fatal("accepted trailing data")
	}
	if _, err := Load(bytes.NewReader(save(t, New()))); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotStructure(t *testing.T) {
	// Recompute the checksum to test format checks independently.
	record := func(name string, version, length uint64) string {
		buf := append([]byte{byte(len(name))}, name...)
		buf = binary.BigEndian.AppendUint64(buf, version)
		buf = binary.BigEndian.AppendUint64(buf, length)
		return string(buf)
	}
	seal := func(body string) io.Reader {
		buf := []byte(magic + body + "\x00")
		digest := sha256.Sum256(buf)
		return bytes.NewReader(append(buf, digest[:]...))
	}
	a, b := record("a", 1, 0), record("b", 1, 0)
	for _, bad := range []string{a + a, b + a, record("a/*", 1, 0), record("a", 0, 0), record("a", 1, math.MaxUint64), record("a", 1, 1<<30)} {
		if c, err := Load(seal(bad)); c != nil || err != ErrSnapshot {
			t.Fatal("accepted noncanonical snapshot")
		}
	}
	c, err := Load(seal(record("a", math.MaxUint64, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Publish("a", math.MaxUint64, nil); err == nil {
		t.Fatal("version wrapped")
	}
}

func TestConcurrentPublication(t *testing.T) {
	c := New()
	var successes atomic.Int32
	var g sync.WaitGroup
	for i := range 32 {
		g.Go(func() {
			if _, err := c.Publish("room", 0, []byte{byte(i)}); err == nil {
				successes.Add(1)
			} else if err != ErrStale {
				t.Error(err)
			}
			var snapshot bytes.Buffer
			if err := c.Save(&snapshot); err != nil {
				t.Error(err)
				return
			}
			if _, err := Load(&snapshot); err != nil {
				t.Error(err)
			}
		})
	}
	g.Wait()
	if successes.Load() != 1 {
		t.Fatalf("got %d publishers", successes.Load())
	}
}

func TestRun(t *testing.T) {
	c := New()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var tasks []Task
	release := make(chan struct{})
	for _, id := range []string{"first", "second"} {
		publish(t, c, id, 0, []byte(id))
		tasks = append(tasks, Task{ID: id, View: view(t, c, id), Work: func(ctx context.Context, v View) ([]byte, error) {
			if id == "second" {
				close(release)
			} else {
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			b, _, err := v.Read(id)
			return append(b, '!'), err
		}})
	}
	got, err := Run(ctx, tasks)
	if err != nil || len(got) != 2 || string(got[0]) != "first!" || string(got[1]) != "second!" {
		t.Fatalf("wrong dispatch %q %v", got, err)
	}
	if b, v, err := view(t, c, "first").Read("first"); string(b) != "first" || v != 1 || err != nil {
		t.Fatal("task output was published")
	}
}

func TestRunFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	fail := errors.New("writer failed")
	tasks := []Task{
		{ID: "waiting", Work: func(ctx context.Context, _ View) ([]byte, error) { close(started); <-ctx.Done(); return nil, ctx.Err() }},
		{ID: "failed", Work: func(ctx context.Context, _ View) ([]byte, error) {
			select {
			case <-started:
				return nil, fail
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}},
	}
	if got, err := Run(ctx, tasks); got != nil || !errors.Is(err, fail) {
		t.Fatalf("unexpected result %q %v", got, err)
	}
	task := Task{ID: "valid", Work: func(context.Context, View) ([]byte, error) { t.Error("started invalid batch"); return nil, nil }}
	for _, batch := range [][]Task{{task, task}, {task, {ID: "missing"}}, {{Work: task.Work}}} {
		if _, err := Run(ctx, batch); err == nil {
			t.Fatal("accepted invalid task")
		}
	}
	cancel()
	if _, err := Run(ctx, []Task{task}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled work: %v", err)
	}
}

func TestViewExport(t *testing.T) {
	host, expected := New(), New()
	for _, c := range []*Coordinator{host, expected} {
		publish(t, c, "books/index", 0, []byte{1})
		publish(t, c, "books/index", 1, []byte{2})
		publish(t, c, "conversations/fred", 0, []byte{7})
	}
	publish(t, host, "books", 0, []byte("parent"))
	publish(t, host, "books/index/names", 0, []byte("child"))
	publish(t, host, "conversations/anna", 0, []byte("sibling"))
	pinned := view(t, host, "conversations/fred", "books/index", "missing", "books/index")
	publish(t, host, "books/index", 2, []byte{3})
	publish(t, host, "missing", 0, []byte("new"))

	var buf bytes.Buffer
	if err := pinned.Save(&buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), save(t, expected)) {
		t.Fatal("view snapshot differs from a store containing only pinned, granted records")
	}
	other, err := Load(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"books", "books/index/names", "conversations/anna", "missing"} {
		if _, _, err := view(t, other, scope).Read(scope); err != ErrMissing {
			t.Errorf("export included %q", scope)
		}
	}
	publish(t, other, "books/index", 2, []byte{4})
	if b, n, err := pinned.Read("books/index"); err != nil || n != 2 || !bytes.Equal(b, []byte{2}) {
		t.Fatal("independent update changed source view")
	}
}

func TestEmptyViewExport(t *testing.T) {
	host := New()
	publish(t, host, "hidden", 0, []byte{1})
	for _, v := range []View{{}, view(t, host), view(t, host, "unknown")} {
		var b bytes.Buffer
		if err := v.Save(&b); err != nil || !bytes.Equal(b.Bytes(), save(t, New())) {
			t.Fatalf("empty grant leaked state: %v", err)
		}
	}
}
