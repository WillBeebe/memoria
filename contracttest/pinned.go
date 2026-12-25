// Package contracttest provides reusable synthetic verification suites for
// Memoria's Design-B pinned snapshot byte reader and caller room-policy hooks.
package contracttest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/WillBeebe/memoria/pinned"
)

// PinBytes returns the canonical lowercase 64-hex SHA-256 digest of raw.
func PinBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// RunReadContract executes the full synthetic pinned byte-reading contract suite
// (valid reads, MaxInt64/MaxInt overflow safety, zero post-EOF reads, validation
// order, open/nil-file/read/probe errors, digest mismatch, Design-B current trap,
// Error()/Unwrap() invariants, real os.DirFS, and concurrent race safety).
func RunReadContract(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()
	if readFn == nil {
		t.Fatal("contracttest.RunReadContract: readFn is required")
	}

	t.Run("ValidReadsAndOverflowSafety", func(t *testing.T) {
		runValidReads(t, readFn)
	})
	t.Run("InputValidation", func(t *testing.T) {
		runInputValidation(t, readFn)
	})
	t.Run("OpenErrors", func(t *testing.T) {
		runOpenErrors(t, readFn)
	})
	t.Run("BoundedReadAndProbeErrors", func(t *testing.T) {
		runBoundedReadErrors(t, readFn)
	})
	t.Run("DigestAndCurrentTrap", func(t *testing.T) {
		runDigestAndCurrentTrap(t, readFn)
	})
	t.Run("ErrorFormattingAndUnwrap", func(t *testing.T) {
		runErrorInterfaceChecks(t)
	})
	t.Run("RealDirFSAndConcurrency", func(t *testing.T) {
		runRealDirFSAndConcurrency(t, readFn)
	})
}

// RunNectereRoomPolicy verifies a Nectere-compatible room-name policy callback
// against the synthetic corpus of allowed labels and rejected leak/syntax tokens.
func RunNectereRoomPolicy(t *testing.T, roomCheck func(string) bool) {
	t.Helper()
	if roomCheck == nil {
		t.Fatal("contracttest.RunNectereRoomPolicy: roomCheck is required")
	}

	safe64 := strings.Repeat("room-x-", 9) + "z" // 64 bytes, no >=16 hex run, no >=7 digit run
	if len(safe64) != 64 {
		t.Fatalf("internal fixture bug: safe64 len=%d, want 64", len(safe64))
	}

	accept := []string{
		"turnloop-outcomes",
		"Team.v1",
		safe64,
	}
	for _, room := range accept {
		if !roomCheck(room) {
			t.Errorf("roomCheck(%q) = false, want true", room)
		}
	}

	reject := []string{
		"",
		"_lead",
		"-lead",
		".lead",
		"a..b",
		"a/b",
		"a\\b",
		"a\x00b",
		"a b",
		strings.Repeat("z", 65),
		"swm-abc",
		"SWM-abc",
		"conv:1",
		"CONV:1",
		"prompt:x",
		"transcript:x",
		"system_prompt:x",
		"user_message:x",
		"chain_of_thought:x",
		"deliberation:x",
		"secret:x",
		"password:x",
		"api_key:x",
		"room-550e8400-e29b-41d4-a716-446655440000",
		"deadbeefdeadbeef",
		"a1234567",
	}
	for _, room := range reject {
		if roomCheck(room) {
			t.Errorf("roomCheck(%q) = true, want false", room)
		}
	}
}

func assertPinnedError(
	t *testing.T,
	err error,
	wantStage pinned.Stage,
	wantSentinel error,
	wantPath string,
	wantLimit int64,
	wantUnderlying error,
	requireUnderlyingNonNil bool,
) *pinned.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want stage=%q sentinel=%v", wantStage, wantSentinel)
	}
	var pe *pinned.Error
	if !errors.As(err, &pe) {
		t.Fatalf("error %T (%v) does not unwrap to *pinned.Error", err, err)
	}
	if pe.Stage != wantStage {
		t.Errorf("Stage = %q, want %q", pe.Stage, wantStage)
	}
	if pe.Sentinel != wantSentinel {
		t.Errorf("Sentinel = %v, want %v", pe.Sentinel, wantSentinel)
	}
	if !errors.Is(err, wantSentinel) {
		t.Errorf("errors.Is(err, %v) = false", wantSentinel)
	}
	if pe.Path != wantPath {
		t.Errorf("Path = %q, want %q", pe.Path, wantPath)
	}
	if pe.Limit != wantLimit {
		t.Errorf("Limit = %d, want %d", pe.Limit, wantLimit)
	}
	msg := pe.Error()
	if msg == "" {
		t.Error("Error() returned empty string")
	}
	if !strings.Contains(msg, string(wantStage)) {
		t.Errorf("Error() = %q does not contain stage %q", msg, wantStage)
	}
	if !strings.Contains(msg, wantSentinel.Error()) {
		t.Errorf("Error() = %q does not contain sentinel %q", msg, wantSentinel.Error())
	}
	unwrapped := pe.Unwrap()
	if wantUnderlying != nil {
		if pe.Err == nil {
			t.Fatalf("pe.Err = nil, want %v", wantUnderlying)
		}
		if !errors.Is(err, wantUnderlying) {
			t.Errorf("errors.Is(err, %v) = false", wantUnderlying)
		}
		if len(unwrapped) != 2 || unwrapped[0] != wantSentinel || unwrapped[1] != pe.Err {
			t.Errorf("Unwrap() = %#v, want [%v, %v]", unwrapped, wantSentinel, pe.Err)
		}
	} else if requireUnderlyingNonNil {
		if pe.Err == nil {
			t.Fatal("pe.Err = nil, want non-nil underlying error")
		}
		if len(unwrapped) != 2 || unwrapped[0] != wantSentinel || unwrapped[1] != pe.Err {
			t.Errorf("Unwrap() = %#v, want [%v, %v]", unwrapped, wantSentinel, pe.Err)
		}
	} else {
		if pe.Err != nil {
			t.Errorf("pe.Err = %v, want nil", pe.Err)
		}
		if len(unwrapped) != 1 || unwrapped[0] != wantSentinel {
			t.Errorf("Unwrap() = %#v, want [%v]", unwrapped, wantSentinel)
		}
	}
	return pe
}

func runValidReads(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	small := []byte(`{"schema":"test","ok":true}`)
	smallPin := PinBytes(small)
	large := bytes.Repeat([]byte("a"), 8192)
	largePin := PinBytes(large)
	oneByte := []byte("x")
	onePin := PinBytes(oneByte)

	mfs := fstest.MapFS{
		"room/" + smallPin + ".json": {Data: small},
		"room/" + largePin + ".json": {Data: large},
		"room/" + onePin + ".json":   {Data: oneByte},
	}

	// 4 KiB and 4 MiB valid reads.
	got, err := readFn(mfs, "room", smallPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
	if err != nil || !bytes.Equal(got, small) {
		t.Fatalf("4KiB read: got (%q, %v), want (%q, nil)", got, err, small)
	}
	got, err = readFn(mfs, "room", largePin, pinned.Options{MaxBytes: 4 << 20})
	if err != nil || !bytes.Equal(got, large) {
		t.Fatalf("4MiB read: len=%d err=%v, want len=%d nil", len(got), err, len(large))
	}
	got, err = readFn(mfs, "room", onePin, pinned.Options{MaxBytes: 1})
	if err != nil || !bytes.Equal(got, oneByte) {
		t.Fatalf("MaxBytes=1 read: got (%q, %v), want (%q, nil)", got, err, oneByte)
	}

	// Exact-limit reads: both (n, nil)+(0, io.EOF) and single-call (n, io.EOF), plus >512B multi-chunk.
	exact1024 := bytes.Repeat([]byte("b"), 1024)
	exact1024Pin := PinBytes(exact1024)
	for _, tc := range []struct {
		name  string
		data  []byte
		pin   string
		steps []readStep
		limit int64
	}{
		{
			name:  "exact_split_eof",
			data:  small,
			pin:   smallPin,
			steps: []readStep{{data: small, err: nil}, {err: io.EOF}},
			limit: int64(len(small)),
		},
		{
			name:  "exact_single_call_eof",
			data:  small,
			pin:   smallPin,
			steps: []readStep{{data: small, err: io.EOF}},
			limit: int64(len(small)),
		},
		{
			name:  "exact_1024_multichunk_data_eof",
			data:  exact1024,
			pin:   exact1024Pin,
			steps: []readStep{{data: exact1024[:512], err: nil}, {data: exact1024[512:], err: io.EOF}},
			limit: 1024,
		},
		{
			name:  "exact_1024_multichunk_split_eof",
			data:  exact1024,
			pin:   exact1024Pin,
			steps: []readStep{{data: exact1024[:512], err: nil}, {data: exact1024[512:], err: nil}, {err: io.EOF}},
			limit: 1024,
		},
		{
			name:  "exact_zero_progress_then_eof",
			data:  small,
			pin:   smallPin,
			steps: []readStep{{data: small, err: nil}, {data: nil, err: nil}, {err: io.EOF}},
			limit: int64(len(small)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sf := &scriptedFile{name: tc.pin + ".json", steps: tc.steps}
			fsys := &spyFS{openFn: func(name string) (fs.File, error) { return sf, nil }}
			got, err := readFn(fsys, "room", tc.pin, pinned.Options{MaxBytes: tc.limit})
			if err != nil || !bytes.Equal(got, tc.data) {
				t.Fatalf("got (len=%d, %v), want (len=%d, nil)", len(got), err, len(tc.data))
			}
			if sf.readsAfterEOF > 0 {
				t.Errorf("Read called %d time(s) after io.EOF", sf.readsAfterEOF)
			}
			if !sf.closed {
				t.Error("file was not closed")
			}
		})
	}

	// MaxInt64 and MaxInt overflow regression + zero post-EOF read guarantee.
	for _, tc := range []struct {
		name  string
		limit int64
		steps []readStep
	}{
		{
			name:  "MaxInt64_split_eof",
			limit: math.MaxInt64,
			steps: []readStep{{data: small, err: nil}, {err: io.EOF}},
		},
		{
			name:  "MaxInt64_single_call_eof",
			limit: math.MaxInt64,
			steps: []readStep{{data: small, err: io.EOF}},
		},
		{
			name:  "MaxInt_split_eof",
			limit: int64(math.MaxInt),
			steps: []readStep{{data: small, err: nil}, {err: io.EOF}},
		},
		{
			name:  "MaxInt_single_call_eof",
			limit: int64(math.MaxInt),
			steps: []readStep{{data: small, err: io.EOF}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sf := &scriptedFile{name: smallPin + ".json", steps: tc.steps}
			fsys := &spyFS{openFn: func(name string) (fs.File, error) { return sf, nil }}
			got, err := readFn(fsys, "room", smallPin, pinned.Options{MaxBytes: tc.limit})
			if err != nil || !bytes.Equal(got, small) {
				t.Fatalf("got (%q, %v), want (%q, nil)", got, err, small)
			}
			if sf.readsAfterEOF > 0 {
				t.Errorf("Read called %d time(s) after io.EOF", sf.readsAfterEOF)
			}
			if !sf.closed {
				t.Error("file was not closed")
			}
		})
	}
}

func runInputValidation(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	payload := []byte(`{"v":1}`)
	validPin := PinBytes(payload)

	// Nil FS (takes precedence over bad limit/room/pin).
	_, err := readFn(nil, "../bad", "bad", pinned.Options{MaxBytes: 0})
	assertPinnedError(t, err, pinned.StageValidate, pinned.ErrNilFS, "", 0, nil, false)

	// Non-positive limits (0, -1, math.MinInt64) with spy FS asserting Open == 0
	// (takes precedence over bad room/pin).
	for _, lim := range []int64{0, -1, math.MinInt64} {
		spy := &spyFS{}
		_, err := readFn(spy, "../bad", "bad", pinned.Options{MaxBytes: lim})
		assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidLimit, "", lim, nil, false)
		if spy.openCount() != 0 {
			t.Errorf("limit=%d: Open called %d times, want 0", lim, spy.openCount())
		}
	}

	// Room check precedes pin check.
	{
		spy := &spyFS{}
		_, err := readFn(spy, "../bad", "bad", pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidRoom, "", pinned.DefaultMaxBytes, nil, false)
		if spy.openCount() != 0 {
			t.Errorf("room precedence: Open called %d times, want 0", spy.openCount())
		}
	}

	// Invalid pins (including 64-char non-hex variants).
	badPins := []string{
		"",
		"current",
		validPin[:63],
		validPin + "0",
		strings.ToUpper(validPin),
		" " + validPin,
		validPin + " ",
		validPin + "\n",
		strings.Repeat("g", 64),
		validPin[:63] + "z",
		validPin[:63] + "-",
		validPin[:63] + "/",
		validPin[:63] + "\x00",
	}
	for _, pin := range badPins {
		spy := &spyFS{}
		_, err := readFn(spy, "room", pin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		pe := assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidPin, "", pinned.DefaultMaxBytes, nil, false)
		if spy.openCount() != 0 {
			t.Errorf("pin=%q: Open called %d times, want 0", pin, spy.openCount())
		}
		if pin != "" && strings.Contains(pe.Error(), pin) {
			t.Errorf("Error() echoed unvalidated pin %q: %q", pin, pe.Error())
		}
	}

	// Default RoomCheck == nil rejections.
	badDefaultRooms := []string{
		"",
		"../etc",
		"a/b",
		"a\\b",
		"a\x00b",
		"a b",
		".a",
		"a..b",
		"_a",
		"-a",
		"Upper",
		"a.b",
		"a:b",
		strings.Repeat("a", 64),
	}
	for _, room := range badDefaultRooms {
		spy := &spyFS{}
		_, err := readFn(spy, room, validPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		pe := assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidRoom, "", pinned.DefaultMaxBytes, nil, false)
		if spy.openCount() != 0 {
			t.Errorf("default room=%q: Open called %d times, want 0", room, spy.openCount())
		}
		if room != "" && strings.Contains(pe.Error(), room) {
			t.Errorf("Error() echoed unvalidated room %q: %q", room, pe.Error())
		}
	}

	// Default room boundary positive cases (63-byte max, digits/underscore/hyphen).
	room63 := strings.Repeat("a", 63)
	for _, okRoom := range []string{"a", "0", "a0_b-9", room63} {
		mfs := fstest.MapFS{okRoom + "/" + validPin + ".json": {Data: payload}}
		got, err := readFn(mfs, okRoom, validPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		if err != nil || !bytes.Equal(got, payload) {
			t.Errorf("default valid room=%q: got (%q, %v), want payload", okRoom, got, err)
		}
	}

	// Non-overridable path-safety floor even when RoomCheck returns true unconditionally.
	allowAll := func(string) bool { return true }
	badFloorRooms := []string{
		"",
		"../etc",
		"a/b",
		"a\\b",
		"a\x00b",
		"a\tb",
		"a\nb",
		".a",
		"a..b",
		"_a",
		"-a",
		strings.Repeat("a", 65),
	}
	for _, room := range badFloorRooms {
		spy := &spyFS{}
		_, err := readFn(spy, room, validPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes, RoomCheck: allowAll})
		assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidRoom, "", pinned.DefaultMaxBytes, nil, false)
		if spy.openCount() != 0 {
			t.Errorf("floor room=%q: Open called %d times, want 0", room, spy.openCount())
		}
	}

	// Custom RoomCheck positive cases allowed past floor (uppercase, dot, colon, 64 bytes).
	room64 := strings.Repeat("z", 64)
	for _, okRoom := range []string{"Team.v1", "A:b_c-1", room64} {
		mfs := fstest.MapFS{okRoom + "/" + validPin + ".json": {Data: payload}}
		got, err := readFn(mfs, okRoom, validPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes, RoomCheck: allowAll})
		if err != nil || !bytes.Equal(got, payload) {
			t.Errorf("custom RoomCheck room=%q: got (%q, %v), want payload", okRoom, got, err)
		}
	}

	// Custom RoomCheck rejecting a floor-safe room.
	spy := &spyFS{}
	_, err = readFn(spy, "room", validPin, pinned.Options{
		MaxBytes:  pinned.DefaultMaxBytes,
		RoomCheck: func(string) bool { return false },
	})
	assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidRoom, "", pinned.DefaultMaxBytes, nil, false)
	if spy.openCount() != 0 {
		t.Errorf("custom RoomCheck reject: Open called %d times, want 0", spy.openCount())
	}
}

func runOpenErrors(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	pin := PinBytes([]byte("missing"))
	relPath := "room/" + pin + ".json"
	customErr := errors.New("synthetic open failure")
	wrappedNotExist := fmt.Errorf("missing snapshot: %w", fs.ErrNotExist)

	cases := []struct {
		name           string
		openErr        error
		wantSentinel   error
		wantUnderlying error
		needNonNilErr  bool
	}{
		{"bare_not_exist", fs.ErrNotExist, pinned.ErrNotFound, fs.ErrNotExist, true},
		{"wrapped_not_exist", wrappedNotExist, pinned.ErrNotFound, fs.ErrNotExist, true},
		{"permission_denied", fs.ErrPermission, pinned.ErrIO, fs.ErrPermission, true},
		{"custom_open_err", customErr, pinned.ErrIO, customErr, true},
		{"nil_file_nil_err", nil, pinned.ErrIO, nil, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := &spyFS{openFn: func(name string) (fs.File, error) {
				return nil, tc.openErr
			}}
			_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
			assertPinnedError(t, err, pinned.StageOpen, tc.wantSentinel, relPath, pinned.DefaultMaxBytes, tc.wantUnderlying, tc.needNonNilErr)
		})
	}
}

func runBoundedReadErrors(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	const limit int64 = 16
	pin := PinBytes(bytes.Repeat([]byte("a"), int(limit)))
	relPath := "room/" + pin + ".json"

	// len == MaxBytes + 1.
	t.Run("limit_plus_one", func(t *testing.T) {
		over := bytes.Repeat([]byte("a"), int(limit)+1)
		sf := &scriptedFile{name: pin + ".json", steps: []readStep{{data: over[:limit]}, {data: over[limit:], err: nil}}}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
		_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
		assertPinnedError(t, err, pinned.StageRead, pinned.ErrTooLarge, relPath, limit, nil, false)
		if sf.bytesRead > limit+1 {
			t.Errorf("bytesRead = %d, want <= %d", sf.bytesRead, limit+1)
		}
		if !sf.closed {
			t.Error("file was not closed")
		}
	})

	// Unbounded stream stops at <= MaxBytes + 1 bytes read.
	t.Run("unbounded_stream", func(t *testing.T) {
		inf := &infiniteFile{name: pin + ".json"}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return inf, nil }}
		_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
		assertPinnedError(t, err, pinned.StageRead, pinned.ErrTooLarge, relPath, limit, nil, false)
		if inf.bytesRead > limit+1 {
			t.Errorf("bytesRead = %d, want <= %d", inf.bytesRead, limit+1)
		}
		if !inf.closed {
			t.Error("infinite stream file was not closed")
		}
	})

	// (limit+1)-th byte delivered as (1, io.EOF).
	t.Run("probe_one_byte_with_eof", func(t *testing.T) {
		sf := &scriptedFile{name: pin + ".json", steps: []readStep{
			{data: bytes.Repeat([]byte("a"), int(limit)), err: nil},
			{data: []byte("z"), err: io.EOF},
		}}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
		_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
		assertPinnedError(t, err, pinned.StageRead, pinned.ErrTooLarge, relPath, limit, nil, false)
		if sf.bytesRead > limit+1 {
			t.Errorf("bytesRead = %d, want <= %d", sf.bytesRead, limit+1)
		}
		if !sf.closed {
			t.Error("file was not closed")
		}
	})

	// (limit+1)-th byte delivered after a zero-progress (0, nil) read.
	t.Run("probe_zero_progress_then_one_byte", func(t *testing.T) {
		sf := &scriptedFile{name: pin + ".json", steps: []readStep{
			{data: bytes.Repeat([]byte("a"), int(limit)), err: nil},
			{data: nil, err: nil},
			{data: []byte("z"), err: io.EOF},
		}}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
		_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
		assertPinnedError(t, err, pinned.StageRead, pinned.ErrTooLarge, relPath, limit, nil, false)
		if !sf.closed {
			t.Error("file was not closed")
		}
	})

	// Read error before EOF (custom error and EISDIR).
	customReadErr := errors.New("synthetic read failure")
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"custom_read_err", customReadErr},
		{"eisdir_read_err", syscall.EISDIR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sf := &scriptedFile{name: pin + ".json", steps: []readStep{
				{data: []byte("abc"), err: nil},
				{data: nil, err: tc.err},
			}}
			fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
			_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
			assertPinnedError(t, err, pinned.StageRead, pinned.ErrIO, relPath, limit, tc.err, true)
			if !sf.closed {
				t.Error("file was not closed")
			}
		})
	}

	// Probe-time I/O error at len == MaxBytes (must return ErrIO, never ErrTooLarge).
	t.Run("probe_io_error_at_exact_limit", func(t *testing.T) {
		customProbeErr := errors.New("probe i/o failure")
		sf := &scriptedFile{name: pin + ".json", steps: []readStep{
			{data: bytes.Repeat([]byte("a"), int(limit)), err: nil},
			{data: nil, err: customProbeErr},
		}}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
		_, err := readFn(fsys, "room", pin, pinned.Options{MaxBytes: limit})
		assertPinnedError(t, err, pinned.StageRead, pinned.ErrIO, relPath, limit, customProbeErr, true)
		if errors.Is(err, pinned.ErrTooLarge) {
			t.Error("probe I/O error was misclassified as ErrTooLarge")
		}
		if !sf.closed {
			t.Error("file was not closed")
		}
	})
}

func runDigestAndCurrentTrap(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	good := []byte(`{"counts":[1,2,3]}`)
	goodPin := PinBytes(good)
	tampered := []byte(`{"counts":[1,2,4]}`)

	// Tampered bytes under valid pin.
	t.Run("tampered_bytes", func(t *testing.T) {
		sf := &scriptedFile{name: goodPin + ".json", steps: []readStep{{data: tampered, err: io.EOF}}}
		fsys := &spyFS{openFn: func(string) (fs.File, error) { return sf, nil }}
		_, err := readFn(fsys, "room", goodPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		assertPinnedError(t, err, pinned.StageDigest, pinned.ErrDigestMismatch, "room/"+goodPin+".json", pinned.DefaultMaxBytes, nil, false)
		if !sf.closed {
			t.Error("file was not closed")
		}
	})

	// Empty 0-byte file: matches sha256("") at byte layer; fails under any other pin.
	t.Run("empty_file_digest", func(t *testing.T) {
		emptyPin := PinBytes(nil)
		if emptyPin != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			t.Fatalf("unexpected empty sha256: %s", emptyPin)
		}
		mfs := fstest.MapFS{
			"room/" + emptyPin + ".json": {Data: nil},
			"room/" + goodPin + ".json":  {Data: nil},
		}
		got, err := readFn(mfs, "room", emptyPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		if err != nil || len(got) != 0 {
			t.Fatalf("empty file under sha256(\"\"): got (len=%d, %v), want (0, nil)", len(got), err)
		}
		_, err = readFn(mfs, "room", goodPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		assertPinnedError(t, err, pinned.StageDigest, pinned.ErrDigestMismatch, "room/"+goodPin+".json", pinned.DefaultMaxBytes, nil, false)
	})

	// Design-B <room>/current trap: never open current or current.json.
	t.Run("never_reads_current", func(t *testing.T) {
		backing := fstest.MapFS{
			"room/" + goodPin + ".json": {Data: good},
			"room/current":              {Data: []byte("poisoned-current")},
			"room/current.json":         {Data: []byte(`{"poisoned":true}`)},
		}
		spy := &spyFS{openFn: backing.Open}
		got, err := readFn(spy, "room", goodPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		if err != nil || !bytes.Equal(got, good) {
			t.Fatalf("valid pin read with poisoned current: got (%q, %v)", got, err)
		}
		for _, opened := range spy.openedPaths() {
			if strings.Contains(opened, "current") {
				t.Errorf("opened forbidden current pointer path: %q", opened)
			}
		}

		spy2 := &spyFS{openFn: backing.Open}
		_, err = readFn(spy2, "room", "current", pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
		assertPinnedError(t, err, pinned.StageValidate, pinned.ErrInvalidPin, "", pinned.DefaultMaxBytes, nil, false)
		if spy2.openCount() != 0 {
			t.Errorf("pin=\"current\": Open called %d times, want 0", spy2.openCount())
		}
	})
}

func runErrorInterfaceChecks(t *testing.T) {
	t.Helper()

	var nilErr *pinned.Error
	if got := nilErr.Error(); got != "<nil>" {
		t.Errorf("(*pinned.Error)(nil).Error() = %q, want %q", got, "<nil>")
	}
	if got := nilErr.Unwrap(); got != nil {
		t.Errorf("(*pinned.Error)(nil).Unwrap() = %#v, want nil", got)
	}

	e1 := &pinned.Error{
		Stage:    pinned.StageDigest,
		Sentinel: pinned.ErrDigestMismatch,
		Room:     "secret-room-should-not-echo",
		Pin:      "deadbeef",
		Path:     "room/pin.json",
		Limit:    4096,
	}
	if s := e1.Error(); !strings.Contains(s, string(pinned.StageDigest)) || !strings.Contains(s, pinned.ErrDigestMismatch.Error()) {
		t.Errorf("e1.Error() = %q, want stage and sentinel", s)
	} else if strings.Contains(s, "secret-room-should-not-echo") || strings.Contains(s, "deadbeef") {
		t.Errorf("e1.Error() echoed Room/Pin: %q", s)
	}
	if u := e1.Unwrap(); len(u) != 1 || u[0] != pinned.ErrDigestMismatch {
		t.Errorf("e1.Unwrap() = %#v, want [ErrDigestMismatch]", u)
	}

	inner := errors.New("boom")
	e2 := &pinned.Error{
		Stage:    pinned.StageOpen,
		Sentinel: pinned.ErrIO,
		Err:      inner,
	}
	if s := e2.Error(); !strings.Contains(s, string(pinned.StageOpen)) || !strings.Contains(s, pinned.ErrIO.Error()) || !strings.Contains(s, "boom") {
		t.Errorf("e2.Error() = %q, want stage, sentinel, and inner", s)
	}
	if u := e2.Unwrap(); len(u) != 2 || u[0] != pinned.ErrIO || u[1] != inner {
		t.Errorf("e2.Unwrap() = %#v, want [ErrIO, inner]", u)
	}
}

func runRealDirFSAndConcurrency(t *testing.T, readFn func(fs.FS, string, string, pinned.Options) ([]byte, error)) {
	t.Helper()

	dir := t.TempDir()
	payload := []byte(`{"schema":"dirfs","ok":true}`)
	pin := PinBytes(payload)
	roomDir := filepath.Join(dir, "room")
	if err := os.MkdirAll(roomDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roomDir, pin+".json"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roomDir, "current"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Directory masquerading as snapshot file.
	dirPin := PinBytes([]byte("dir-trap"))
	if err := os.Mkdir(filepath.Join(roomDir, dirPin+".json"), 0o755); err != nil {
		t.Fatal(err)
	}

	root := os.DirFS(dir)

	// Missing snapshot on real os.DirFS.
	missPin := PinBytes([]byte("absent"))
	_, err := readFn(root, "room", missPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
	assertPinnedError(t, err, pinned.StageOpen, pinned.ErrNotFound, "room/"+missPin+".json", pinned.DefaultMaxBytes, fs.ErrNotExist, true)

	// Directory at pinned path fails closed with ErrIO.
	_, err = readFn(root, "room", dirPin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
	var pe *pinned.Error
	if !errors.As(err, &pe) || pe.Sentinel != pinned.ErrIO || pe.Err == nil || (pe.Stage != pinned.StageRead && pe.Stage != pinned.StageOpen) {
		t.Fatalf("directory at snapshot path: got %v, want ErrIO at open/read with non-nil Err", err)
	}

	// Concurrent parallel reads under -race.
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 8 {
				got, rerr := readFn(root, "room", pin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
				if rerr != nil {
					errCh <- rerr
					return
				}
				if !bytes.Equal(got, payload) {
					errCh <- fmt.Errorf("concurrent read mismatch: got %q, want %q", got, payload)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for rerr := range errCh {
		t.Fatal(rerr)
	}
}

type spyFS struct {
	mu     sync.Mutex
	opens  []string
	openFn func(name string) (fs.File, error)
}

func (s *spyFS) Open(name string) (fs.File, error) {
	s.mu.Lock()
	s.opens = append(s.opens, name)
	fn := s.openFn
	s.mu.Unlock()
	if fn != nil {
		return fn(name)
	}
	return nil, fs.ErrNotExist
}

func (s *spyFS) openCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.opens)
}

func (s *spyFS) openedPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.opens))
	copy(out, s.opens)
	return out
}

type readStep struct {
	data []byte
	err  error
}

type scriptedFile struct {
	name          string
	steps         []readStep
	idx           int
	off           int
	bytesRead     int64
	sawEOF        bool
	readsAfterEOF int
	closed        bool
}

func (f *scriptedFile) Stat() (fs.FileInfo, error) { return dummyInfo{name: f.name}, nil }
func (f *scriptedFile) Close() error               { f.closed = true; return nil }

func (f *scriptedFile) Read(p []byte) (int, error) {
	if f.sawEOF {
		f.readsAfterEOF++
		return 0, errors.New("contracttest: Read called after io.EOF")
	}
	if f.idx >= len(f.steps) {
		f.sawEOF = true
		return 0, io.EOF
	}
	step := f.steps[f.idx]
	rem := step.data[f.off:]
	if len(rem) == 0 {
		f.idx++
		f.off = 0
		if errors.Is(step.err, io.EOF) {
			f.sawEOF = true
		}
		return 0, step.err
	}
	n := copy(p, rem)
	f.bytesRead += int64(n)
	f.off += n
	if f.off < len(step.data) {
		return n, nil
	}
	f.idx++
	f.off = 0
	if errors.Is(step.err, io.EOF) {
		f.sawEOF = true
	}
	return n, step.err
}

type infiniteFile struct {
	name      string
	bytesRead int64
	closed    bool
	calls     atomic.Int64
}

func (f *infiniteFile) Stat() (fs.FileInfo, error) { return dummyInfo{name: f.name}, nil }
func (f *infiniteFile) Close() error               { f.closed = true; return nil }
func (f *infiniteFile) Read(p []byte) (int, error) {
	f.calls.Add(1)
	for i := range p {
		p[i] = 'a'
	}
	f.bytesRead += int64(len(p))
	return len(p), nil
}

type dummyInfo struct{ name string }

func (d dummyInfo) Name() string       { return d.name }
func (d dummyInfo) Size() int64        { return 0 }
func (d dummyInfo) Mode() fs.FileMode  { return 0o400 }
func (d dummyInfo) ModTime() time.Time { return time.Time{} }
func (d dummyInfo) IsDir() bool        { return false }
func (d dummyInfo) Sys() any           { return nil }
