package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	mmater "github.com/WillBeebe/memoria/mater"
)

func TestCLIMissingPinRejected(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := runCLI([]string{"-root", filepath.Join("..", "..", "..", "bank", "testdata")}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit 2 when no pin supplied, got %d (stderr=%s)", code, errBuf.String())
	}
}

func TestCLIPinnedWatchNormalAndDamagedPin(t *testing.T) {
	root := filepath.Join("..", "..", "..", "bank", "testdata")
	first := "7cd14ecc0c8ea67696f491fdfcd4a08654ec0b91e50cb087bff6e51477417dbf"
	second := "798280f7923e1fa61cb5ec0323d2cb353987d81cbd773138079f26da4bc3b023"

	var out, errBuf bytes.Buffer
	code := runCLI([]string{"-root", root, "-room", "test", "-pin", first + "," + second + ",current"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}

	dec := json.NewDecoder(&out)
	var got []mmater.Forecast
	for dec.More() {
		var f mmater.Forecast
		if err := dec.Decode(&f); err != nil {
			t.Fatalf("decode output line: %v", err)
		}
		got = append(got, f)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 forecasts, got %d (%+v)", len(got), got)
	}
	if got[0].Prediction != "C" || got[0].Reason != "leader" {
		t.Fatalf("unexpected first forecast: %+v", got[0])
	}
	if got[1].Prediction != "" || got[1].Reason != "tie" {
		t.Fatalf("unexpected second forecast: %+v", got[1])
	}
	if got[2].Prediction != "" || got[2].Reason != "unavailable" {
		t.Fatalf("current pin must fail closed as unavailable: %+v", got[2])
	}
}
