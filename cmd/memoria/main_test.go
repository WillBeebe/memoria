package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/bank"
)

func request(id, history, label string) string {
	pair := fmt.Sprintf(`[%q,%q]`, history, label)
	return fmt.Sprintf(`{"id":%q,"events":[%s%s]}`, id, strings.Repeat(pair+",", 11), pair)
}

// Exercise exactly the CLI's stdin, argument parsing and JSON output in a
// fresh process each time without a compiler or external runtime at test time.
func TestCLIProcess(t *testing.T) {
	if len(os.Args) > 2 && os.Args[2] == "--" {
		os.Args = append(os.Args[:1], os.Args[3:]...)
		main()
		os.Exit(0)
	}
}

func TestCrossProcess(t *testing.T) {
	dir := t.TempDir()
	cli := func(input, op string, args ...string) string {
		t.Helper()
		args = append([]string{"-test.run=^TestCLIProcess$", "--", op, dir, "test"}, args...)
		cmd := exec.Command(os.Args[0], args...)
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		if err != nil || !json.Valid(output) {
			t.Fatalf("%v: %s (%v)", args, output, err)
		}
		return string(output)
	}
	var one, two publication
	read := func(args ...string) response {
		t.Helper()
		var r response
		if err := json.Unmarshal([]byte(cli("", "predict", args...)), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	a := cli(request("first", "ABACBC", "C"), "learn")
	b := cli(request("second", "BC", "B"), "learn")
	if strings.Contains(a, "ABACBC") || strings.Contains(a, "events") {
		t.Fatal("published raw events")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("learning changed the shared directory")
	}
	if err := json.Unmarshal([]byte(cli(a, "publish", "initial")), &one); err != nil {
		t.Fatal(err)
	}
	if one.Group != "test" || one.Writers != 1 || one.Version != "7cd14ecc0c8ea67696f491fdfcd4a08654ec0b91e50cb087bff6e51477417dbf" {
		t.Fatalf("first version differs from the original fixture: %+v", one)
	}
	if err := json.Unmarshal([]byte(cli(b, "publish", one.Version)), &two); err != nil {
		t.Fatal(err)
	}
	if two.Group != "test" || two.Writers != 2 || two.Version != "798280f7923e1fa61cb5ec0323d2cb353987d81cbd773138079f26da4bc3b023" {
		t.Fatalf("second version differs from the original fixture: %+v", two)
	}
	pinned := read("BC", one.Version, "--decimals", "2")
	if pinned.Version != one.Version || pinned.Writers != 1 || pinned.Evidence != 12 || pinned.Counts != [3]int{0, 0, 12} || pinned.Probabilities[2] != 13.0/15 ||
		pinned.Prediction == nil || *pinned.Prediction != "C" || pinned.Decimals == nil || *pinned.Decimals != 2 ||
		pinned.Prompt == nil || !strings.Contains(*pinned.Prompt, "A 0.00%, B 0.00%, C 100.00%") || pinned.Advice != "The learned Fari forecast for this pattern is C." {
		t.Fatalf("wrong pinned answer %+v", pinned)
	}
	tie := read("BC", "--decimals", "auto")
	if tie.Version != two.Version || tie.Writers != 2 || tie.Prediction != nil || tie.Decimals != nil || tie.Prompt != nil || tie.Advice != "No unique historical favorite." {
		t.Fatalf("tie should abstain: %+v", tie)
	}
	if cold := read("AA"); cold.Prediction != nil || cold.Prompt != nil || cold.Decimals != nil || cold.Evidence != 0 {
		t.Fatalf("unseen context: %+v", cold)
	}
}

func TestRejectMalformedInputsAndPartialPublication(t *testing.T) {
	dir := t.TempDir()
	invoke := func(raw, op string, params ...string) (any, error) {
		return run(append([]string{op, dir, "test"}, params...), strings.NewReader(raw))
	}
	req := request("good", "BB", "A")
	for _, bad := range []string{
		"", req + req, req + strings.Repeat(" ", maxPacket),
		request("Bad", "AB", "A"), request("good", "A", "A"), request("good", "ABCABCA", "A"),
		request("good", "A?", "A"), request("good", "AB", "Q"), request("good", "AB", "AB"),
		strings.Replace(req, `"id"`, `"id":"evil","id"`, 1),
		strings.Replace(req, `"id"`, `"ID"`, 1),
		strings.Replace(req, `["BB","A"],`, "", 1),
		strings.Replace(req, `["BB","A"]`, `["BB","A",null]`, 1),
	} {
		if _, err := invoke(bad, "learn"); err == nil {
			t.Errorf("accepted bad learning request %s", bad)
		}
	}
	p, err := invoke(req, "learn")
	if err != nil {
		t.Fatal(err)
	}
	buf, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	packet := string(buf)
	second := strings.Replace(packet, "good", "other", 1)
	for _, bad := range []string{
		"", packet, second + second, second + strings.Repeat(" ", maxPacket),
		strings.Replace(second, `"test"`, `"other"`, 1),
		strings.Replace(second, "tell-abc", "different", 1),
		strings.Replace(second, "[0,", "[", 1),
		strings.Replace(second, "[0,", "[0,0,", 1),
		strings.Replace(second, "[0,", "[null,", 1),
		strings.Replace(second, "[0,", "[0.5,", 1),
		strings.Replace(second, "[0,", "[-1,", 1),
		strings.Replace(second, ",12,", ",11,", 1),
		strings.Replace(second, `"id"`, `"id":"evil","id"`, 1),
	} {
		if _, err := invoke(packet+"\n"+bad+"\n", "publish", "initial"); err == nil {
			t.Errorf("accepted invalid trailing contribution %s", bad)
		}
		if v, err := bank.Current(dir, "test"); err != nil || v != "" {
			t.Fatalf("accepted partial upload: %q %v", v, err)
		}
	}
	result, err := invoke(packet+"\n"+second+"\n", "publish", "initial")
	if err != nil {
		t.Fatal(err)
	}
	pin := result.(publication)
	if pin.Writers != 2 {
		t.Fatal(pin)
	}
	for _, base := range []string{"", "initial", "invalid", pin.Version} {
		if _, err := invoke(packet, "publish", base); err == nil {
			t.Errorf("accepted invalid or duplicate upload %q", base)
		}
	}
	if str, err := os.ReadFile(filepath.Join(dir, "test", "current")); err != nil || string(str) != pin.Version {
		t.Fatal("head moved after invalid upload")
	}
	for _, args := range [][]string{{}, {"A"}, {"BB", ""}, {"BB", "garbage"}, {"BB", "--decimals", "6"}, {"BB", "--decimals", "00"}, {"BB", "--decimals", "-1"}} {
		if _, err := invoke("", "predict", args...); err == nil {
			t.Errorf("accepted invalid prediction args %q", args)
		}
	}
}
