package main

import (
	"bytes"
	"math"
	"os"
	"testing"
	"testing/fstest"
)

func TestReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("rebuilds all 416 snapshots")
	}
	var b bytes.Buffer
	if err := run(os.DirFS("../.."), &b); err != nil {
		t.Fatal(err)
	}
	if got := bytes.Count(b.Bytes(), []byte("    call record(")); got != questions {
		t.Fatalf("%d recorded decisions", got)
	}
	if got := bytes.Count(b.Bytes(), []byte("    call sample(")); got != questions*len(sizes) {
		t.Fatalf("%d evidence cells", got)
	}
}

func TestLogitValidationAndTies(t *testing.T) {
	jobs := prompts{"a": "sample"}
	valid := `["a",3,[1000,1001,1001]]`
	out, err := decodeLogits([]byte(valid), jobs)
	if err != nil {
		t.Fatal(err)
	}
	p := out["a"]
	if best(p) != 1 || p[1] != p[2] || math.Abs(p[0]+p[1]+p[2]-1) > 1e-14 {
		t.Fatalf("first maximum or normalization changed: %v", p)
	}
	for _, raw := range []string{
		"", valid + "\n" + valid, `["unknown",3,[1,1,1]]`, `["a",0,[1,1,1]]`,
		`["a",3,[1,1]]`, `["a",3,[1,1,1,1]]`, `["a",3,[1,null,1]]`,
		`["a",3,[1,1e400,1]]`, `["a",3,[1,-99999,1]]`, valid + " null",
	} {
		if _, err := decodeLogits([]byte(raw), jobs); err == nil {
			t.Errorf("accepted invalid response %q", raw)
		}
	}
}

func TestExactMargins(t *testing.T) {
	if d, p := paired([rooms / 2]int{1, -1}); d != 0 || p != 1 {
		t.Fatalf("cancellation: %v %v", d, p)
	}
	var d [rooms / 2]int
	for i := range d {
		d[i] = -2
	}
	if sum, p := paired(d); sum != -rooms || p != 2.0/65536 {
		t.Fatalf("extreme: %v %v", sum, p)
	}
}

func TestVerifyRejectsDrift(t *testing.T) {
	files := fstest.MapFS{"results/sample": {Data: []byte("{\"4\":1,\"128\":2}\n")}}
	if err := verify(files, "sample", object{{"4", 1}, {"128", 2}}, false); err != nil {
		t.Fatal(err)
	}
	if err := verify(files, "sample", object{{"4", 1}, {"128", 3}}, false); err == nil {
		t.Fatal("accepted wrong record")
	}
}
