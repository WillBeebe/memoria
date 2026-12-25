package pinned_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/WillBeebe/memoria/contracttest"
	"github.com/WillBeebe/memoria/pinned"
)

func TestPinnedReadContract(t *testing.T) {
	contracttest.RunReadContract(t, pinned.Read)
}

func TestPinnedHelpers(t *testing.T) {
	if pinned.DefaultMaxBytes != 4096 {
		t.Fatalf("DefaultMaxBytes = %d, want 4096", pinned.DefaultMaxBytes)
	}
	if !pinned.DefaultRoomCheck("test-room_01") {
		t.Error("DefaultRoomCheck rejected valid room")
	}
	if pinned.DefaultRoomCheck(strings.Repeat("a", 64)) {
		t.Error("DefaultRoomCheck accepted 64-byte room")
	}
	if !pinned.DefaultRoomCheck(strings.Repeat("a", 63)) {
		t.Error("DefaultRoomCheck rejected 63-byte room")
	}
	validPin := contracttest.PinBytes([]byte("ok"))
	if !pinned.IsValidPin(validPin) {
		t.Errorf("IsValidPin rejected valid pin %q", validPin)
	}
	if pinned.IsValidPin(strings.ToUpper(validPin)) {
		t.Error("IsValidPin accepted uppercase hex")
	}

	// Defensive check when a caller constructs Error with nil Sentinel.
	inner := errors.New("inner")
	e := &pinned.Error{Stage: pinned.StageRead, Err: inner}
	if u := e.Unwrap(); len(u) != 1 || u[0] != inner {
		t.Errorf("Unwrap() with nil Sentinel = %#v, want [inner]", u)
	}
	if e0 := (&pinned.Error{}); e0.Unwrap() != nil {
		t.Errorf("Unwrap() on empty Error = %#v, want nil", e0.Unwrap())
	}
}
