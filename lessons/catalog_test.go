package lessons

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/lessons/internal/policy"
)

func TestCatalog(t *testing.T) {
	found := Find("chess", "REPLICATION")
	if len(found) == 0 {
		t.Fatal("missing negative result")
	}
	found[0].Status = "Baseline"
	for _, r := range Find("chess", "replication") {
		if r.Status == "Baseline" {
			t.Fatal("catalog changed")
		}
	}
	if got := Find("missing-room", ""); len(got) != 0 {
		t.Fatal("cross-room result")
	}
	if use, err := Check("not-a-lesson", "", nil); err == nil || use != Withhold {
		t.Fatal("unknown ID")
	}
	if use, err := Check("pilot", "forecast", nil); err == nil || use != Withhold {
		t.Fatal("missing checkout")
	}
	seen := map[string]int{}
	for _, r := range Find("", "") {
		seen[r.Source]++
		if r.Source == "memoria" {
			use, err := Check(r.ID, r.Room, map[string]fs.FS{"memoria": os.DirFS("..")})
			if err != nil || use == Benchmark {
				t.Errorf("%s returned %v %v", r.ID, use, err)
			}
		}
	}
	if seen["nectere"] < 111 || seen["memoria"] < 32 || seen["cogitamus"] < 34 {
		t.Fatal("lost evidence", seen)
	}
}

func TestLocalContextStudies(t *testing.T) {
	for _, id := range []string{"local-context", "conditional-search"} {
		use, err := Check(id, "paths", map[string]fs.FS{"memoria": os.DirFS("..")})
		if err != nil || use != Study {
			t.Fatalf("%s expected verified study, got %v, %v", id, use, err)
		}
	}
}

func TestScopeAndIntegrity(t *testing.T) {
	b := []byte("archived result")
	files := fstest.MapFS{"results": {Data: b}}
	r := Record{Room: "paired", Evidence: "results", SHA256: fmt.Sprintf("%x", sha256.Sum256(b))}
	for status, want := range map[string]Use{"Study": Study, "Control": Compare, "Baseline": Benchmark, "Hold": Withhold, "": Withhold} {
		r.Status = status
		if got, err := check(r, r.Room, files); err != nil || got != want {
			t.Fatal(status, got, err)
		}
		if got, err := check(r, "shifted", files); err != nil || got != Withhold {
			t.Fatal(status, "wrong room", got, err)
		}
	}
	r.Status = "Baseline"
	files["results"].Data = []byte("new result")
	if got, err := check(r, r.Room, files); err == nil || got != Withhold {
		t.Fatal("digest mismatch", got, err)
	}
	delete(files, "results")
	if got, err := check(r, r.Room, files); err == nil || got != Withhold {
		t.Fatal("missing evidence", got, err)
	}
}

func TestFari(t *testing.T) {
	b, err := os.ReadFile("policy.fari")
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != policy.SourceSHA256 {
		t.Fatal("regenerate policy")
	}
	for n := range 32 {
		v, err := policy.Reuse(n&1 != 0, n&2 != 0, n&4 != 0, n&8 != 0, n&16 != 0)
		want := Withhold
		switch n {
		case 7:
			want = Benchmark
		case 11:
			want = Compare
		case 19:
			want = Study
		}
		if err != nil || v != want {
			t.Fatal(n, v, err)
		}
	}
}
