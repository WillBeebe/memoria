package contracttest_test

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/WillBeebe/memoria/contracttest"
	"github.com/WillBeebe/memoria/pinned"
)

// referenceNectereRoomCheck mirrors Nectere's room syntax + SanitizeMetricLabel
// constraints (evidence_app.fari:284-323,1564-1573) to self-test the corpus.
func referenceNectereRoomCheck(room string) bool {
	if len(room) < 1 || len(room) > 64 {
		return false
	}
	isAlnum := func(c byte) bool {
		return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
	}
	if !isAlnum(room[0]) || strings.Contains(room, "..") {
		return false
	}
	for i := 0; i < len(room); i++ {
		c := room[i]
		if !isAlnum(c) && c != '.' && c != '_' && c != ':' && c != '-' {
			return false
		}
	}
	low := strings.ToLower(room)
	if strings.Contains(low, "swm-") || strings.Contains(low, "conv:") {
		return false
	}
	for _, tok := range []string{
		"prompt:", "transcript:", "system_prompt:", "user_message:",
		"chain_of_thought:", "deliberation:", "secret:", "password:", "api_key:",
	} {
		if strings.Contains(low, tok) {
			return false
		}
	}
	// Embedded UUID (8-4-4-4-12 hex).
	for i := 0; i+36 <= len(low); i++ {
		if isUUID36(low[i : i+36]) {
			return false
		}
	}
	// Hex run >= 16 or digit run >= 7.
	hexRun, digitRun := 0, 0
	for i := 0; i < len(low); i++ {
		c := low[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			hexRun++
			if hexRun >= 16 {
				return false
			}
		} else {
			hexRun = 0
		}
		if c >= '0' && c <= '9' {
			digitRun++
			if digitRun >= 7 {
				return false
			}
		} else {
			digitRun = 0
		}
	}
	return true
}

func isUUID36(s string) bool {
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func TestContractSuiteSelfCheck(t *testing.T) {
	contracttest.RunReadContract(t, pinned.Read)
	contracttest.RunNectereRoomPolicy(t, referenceNectereRoomCheck)

	// Verify two-layer integration: floor + Nectere RoomCheck at 4 MiB cap.
	raw := []byte(`{"schema":"nectere/turnloop-memoria-outcomes/v1","records":[]}` + "\n")
	pin := contracttest.PinBytes(raw)
	mfs := fstest.MapFS{
		"Team.v1/" + pin + ".json":  {Data: raw},
		"swm-abc/" + pin + ".json":  {Data: raw},
		"prompt:x/" + pin + ".json": {Data: raw},
	}
	opts := pinned.Options{MaxBytes: 4 << 20, RoomCheck: referenceNectereRoomCheck}
	got, err := pinned.Read(mfs, "Team.v1", pin, opts)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("Team.v1 read: got (%q, %v), want raw", got, err)
	}
	for _, rejected := range []string{"swm-abc", "prompt:x"} {
		if _, err := pinned.Read(mfs, rejected, pin, opts); err == nil {
			t.Errorf("pinned.Read accepted rejected Nectere room %q", rejected)
		}
	}
}
