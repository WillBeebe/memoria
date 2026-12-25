package bank_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/WillBeebe/memoria/bank"
	"github.com/WillBeebe/memoria/contracttest"
	"github.com/WillBeebe/memoria/pinned"
)

func TestBankPinnedReadContract(t *testing.T) {
	contracttest.RunReadContract(t, pinned.Read)
}

func TestBankOpenPinnedParity(t *testing.T) {
	rawFirst, err := os.ReadFile("testdata/test/" + first + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if gotPin := contracttest.PinBytes(rawFirst); gotPin != first {
		t.Fatalf("contracttest.PinBytes(first) = %s, want %s", gotPin, first)
	}
	rawSecond, err := os.ReadFile("testdata/test/" + second + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if gotPin := contracttest.PinBytes(rawSecond); gotPin != second {
		t.Fatalf("contracttest.PinBytes(second) = %s, want %s", gotPin, second)
	}

	t.Run("ValidSnapshotsAndAbstention", func(t *testing.T) {
		root := os.DirFS("testdata")
		r1, err := bank.Open(root, "test", first)
		if err != nil {
			t.Fatalf("bank.Open(first): %v", err)
		}
		if r1.Writers() != 1 {
			t.Fatalf("r1.Writers() = %d, want 1", r1.Writers())
		}
		f1, err := r1.Query(1, 2)
		c := "C"
		want1 := bank.Forecast{
			Group:         "test",
			Version:       first,
			Writers:       1,
			Evidence:      12,
			Counts:        [3]int{0, 0, 12},
			Probabilities: [3]float64{1.0 / 15, 1.0 / 15, 13.0 / 15},
			Prediction:    &c,
		}
		if err != nil || !reflect.DeepEqual(f1, want1) {
			t.Fatalf("first Query(1,2) = (%+v, %v), want (%+v, nil)", f1, err, want1)
		}

		// Tied counts abstain (Prediction == nil) while preserving unit-prior probabilities.
		r2, err := bank.Open(root, "test", second)
		if err != nil {
			t.Fatalf("bank.Open(second): %v", err)
		}
		f2, err := r2.Query(1, 2)
		if err != nil || f2.Prediction != nil || f2.Evidence != 24 || f2.Counts != [3]int{0, 12, 12} {
			t.Fatalf("tied Query(1,2) = (%+v, %v), want nil Prediction with Counts=[0 12 12]", f2, err)
		}
		unseen, err := r2.Query(0, 0)
		if err != nil || unseen.Prediction != nil || unseen.Evidence != 0 ||
			unseen.Probabilities != [3]float64{1.0 / 3, 1.0 / 3, 1.0 / 3} {
			t.Fatalf("unseen Query(0,0) = (%+v, %v), want nil Prediction with uniform 1/3 prior", unseen, err)
		}
	})

	t.Run("ValidationFailClosedZeroOpens", func(t *testing.T) {
		// Nil root must fail closed with pinned.ErrNilFS instead of panicking.
		_, err := bank.Open(nil, "test", first)
		assertBankPinnedErr(t, err, pinned.StageValidate, pinned.ErrNilFS, "", pinned.DefaultMaxBytes)
		if !strings.Contains(err.Error(), "memoria: invalid room or missing version pin") {
			t.Errorf("nil root error missing bank prefix: %q", err.Error())
		}

		badRooms := []string{
			"",
			"../test",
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
		for _, room := range badRooms {
			spy := &bankSpyFS{}
			_, err := bank.Open(spy, room, first)
			assertBankPinnedErr(t, err, pinned.StageValidate, pinned.ErrInvalidRoom, "", pinned.DefaultMaxBytes)
			if spy.openCount() != 0 {
				t.Errorf("bad room %q triggered %d Open calls, want 0", room, spy.openCount())
			}
			if room != "" && strings.Contains(err.Error(), room) {
				t.Errorf("error echoed unvalidated room %q: %q", room, err.Error())
			}
		}

		// 63-byte lowercase room boundary succeeds for a valid canonical snapshot.
		room63 := strings.Repeat("a", 63)
		snap63 := strings.Replace(string(rawFirst), `"group":"test"`, `"group":"`+room63+`"`, 1)
		pin63 := contracttest.PinBytes([]byte(snap63))
		mfs63 := fstest.MapFS{room63 + "/" + pin63 + ".json": {Data: []byte(snap63)}}
		r63, err := bank.Open(mfs63, room63, pin63)
		if err != nil || r63.Writers() != 1 {
			t.Fatalf("63-byte room open failed: (%v, %v)", r63, err)
		}

		badPins := []string{
			"",
			"current",
			first[:63],
			first + "0",
			strings.ToUpper(first),
			" " + first,
			first + " ",
			first + "\n",
			strings.Repeat("g", 64),
			first[:63] + "z",
			first[:63] + "-",
			first[:63] + "/",
			first[:63] + "\x00",
		}
		for _, pin := range badPins {
			spy := &bankSpyFS{}
			_, err := bank.Open(spy, "test", pin)
			assertBankPinnedErr(t, err, pinned.StageValidate, pinned.ErrInvalidPin, "", pinned.DefaultMaxBytes)
			if spy.openCount() != 0 {
				t.Errorf("bad pin %q triggered %d Open calls, want 0", pin, spy.openCount())
			}
			if pin != "" && strings.Contains(err.Error(), pin) {
				t.Errorf("error echoed unvalidated pin %q: %q", pin, err.Error())
			}
		}
	})

	t.Run("DesignBNeverReadsCurrent", func(t *testing.T) {
		backing := fstest.MapFS{
			"test/" + first + ".json": {Data: rawFirst},
			"test/current":            {Data: []byte(second)},
			"test/current.json":       {Data: rawSecond},
		}
		spy := &bankSpyFS{openFn: backing.Open}
		r, err := bank.Open(spy, "test", first)
		if err != nil || r.Writers() != 1 {
			t.Fatalf("bank.Open with poisoned current failed: (%v, %v)", r, err)
		}
		for _, p := range spy.openedPaths() {
			if strings.Contains(p, "current") {
				t.Fatalf("bank.Open touched forbidden current path %q", p)
			}
		}

		spyCur := &bankSpyFS{openFn: backing.Open}
		_, err = bank.Open(spyCur, "test", "current")
		assertBankPinnedErr(t, err, pinned.StageValidate, pinned.ErrInvalidPin, "", pinned.DefaultMaxBytes)
		if spyCur.openCount() != 0 {
			t.Fatalf("pin=\"current\" called Open %d times, want 0", spyCur.openCount())
		}
	})

	t.Run("OpenErrorsPreservedWithoutPanic", func(t *testing.T) {
		relPath := "test/" + first + ".json"
		wrappedNotExist := fmt.Errorf("missing: %w", fs.ErrNotExist)
		customOpenErr := errors.New("synthetic bank open error")

		cases := []struct {
			name           string
			openErr        error
			wantSentinel   error
			wantUnderlying error
		}{
			{"not_exist", fs.ErrNotExist, pinned.ErrNotFound, fs.ErrNotExist},
			{"wrapped_not_exist", wrappedNotExist, pinned.ErrNotFound, fs.ErrNotExist},
			{"permission", fs.ErrPermission, pinned.ErrIO, fs.ErrPermission},
			{"custom", customOpenErr, pinned.ErrIO, customOpenErr},
			{"nil_file_nil_err", nil, pinned.ErrIO, nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				spy := &bankSpyFS{openFn: func(string) (fs.File, error) { return nil, tc.openErr }}
				_, err := bank.Open(spy, "test", first)
				pe := assertBankPinnedErr(t, err, pinned.StageOpen, tc.wantSentinel, relPath, pinned.DefaultMaxBytes)
				if pe.Err == nil {
					t.Fatalf("expected non-nil pe.Err for %s", tc.name)
				}
				if tc.wantUnderlying != nil && !errors.Is(err, tc.wantUnderlying) {
					t.Errorf("errors.Is(err, %v) = false for %v", tc.wantUnderlying, err)
				}
			})
		}
	})

	t.Run("Bounds4096CapAndReadIOErrors", func(t *testing.T) {
		// Exact 4096B non-canonical JSON passes pinned.Read (not ErrTooLarge) and fails bank canonical check.
		padLen := int(pinned.DefaultMaxBytes) - len(rawFirst)
		if padLen <= 0 {
			t.Fatalf("fixture unexpectedly large: %d", len(rawFirst))
		}
		exact4096 := append([]byte(strings.Repeat(" ", padLen)), rawFirst...)
		if len(exact4096) != int(pinned.DefaultMaxBytes) {
			t.Fatalf("exact4096 len = %d, want %d", len(exact4096), pinned.DefaultMaxBytes)
		}
		pin4096 := contracttest.PinBytes(exact4096)
		mfs4096 := fstest.MapFS{"test/" + pin4096 + ".json": {Data: exact4096}}
		_, err := bank.Open(mfs4096, "test", pin4096)
		if err == nil {
			t.Fatal("accepted exact-4096B non-canonical JSON")
		}
		if errors.Is(err, pinned.ErrTooLarge) || errors.Is(err, pinned.ErrDigestMismatch) {
			t.Fatalf("exact-4096B payload should pass pinned.Read and fail canonical check, got %v", err)
		}
		if !strings.Contains(err.Error(), "unsupported snapshot or wrong room") {
			t.Fatalf("unexpected error for exact-4096B non-canonical JSON: %v", err)
		}

		// 4097B payload fails at StageRead with ErrTooLarge and bounded reads <= 4097.
		over4097 := append(bytes.Clone(exact4096), ' ')
		pin4097 := contracttest.PinBytes(over4097)
		sfOver := &bankInfiniteFile{name: pin4097 + ".json", limit: len(over4097)}
		spyOver := &bankSpyFS{openFn: func(string) (fs.File, error) { return sfOver, nil }}
		_, err = bank.Open(spyOver, "test", pin4097)
		assertBankPinnedErr(t, err, pinned.StageRead, pinned.ErrTooLarge, "test/"+pin4097+".json", pinned.DefaultMaxBytes)
		if sfOver.bytesRead > pinned.DefaultMaxBytes+1 {
			t.Errorf("read %d bytes, want <= %d", sfOver.bytesRead, pinned.DefaultMaxBytes+1)
		}
		if !sfOver.closed {
			t.Error("oversize file was not closed")
		}
		if !strings.Contains(err.Error(), "memoria: snapshot digest mismatch or excessive size") {
			t.Errorf("oversize error missing bank prefix: %q", err.Error())
		}

		// Unbounded stream stops at <= 4097 bytes and closes handle.
		inf := &bankInfiniteFile{name: first + ".json"}
		spyInf := &bankSpyFS{openFn: func(string) (fs.File, error) { return inf, nil }}
		_, err = bank.Open(spyInf, "test", first)
		assertBankPinnedErr(t, err, pinned.StageRead, pinned.ErrTooLarge, "test/"+first+".json", pinned.DefaultMaxBytes)
		if inf.bytesRead > pinned.DefaultMaxBytes+1 {
			t.Errorf("unbounded stream read %d bytes, want <= %d", inf.bytesRead, pinned.DefaultMaxBytes+1)
		}
		if !inf.closed {
			t.Error("unbounded stream file was not closed")
		}

		// Mid-read I/O error preserves underlying error and StageRead/ErrIO.
		readBoom := errors.New("synthetic mid-read error")
		ef := &bankErrReadFile{name: first + ".json", err: readBoom}
		spyErr := &bankSpyFS{openFn: func(string) (fs.File, error) { return ef, nil }}
		_, err = bank.Open(spyErr, "test", first)
		pe := assertBankPinnedErr(t, err, pinned.StageRead, pinned.ErrIO, "test/"+first+".json", pinned.DefaultMaxBytes)
		if !errors.Is(err, readBoom) || !errors.Is(pe.Err, readBoom) {
			t.Errorf("underlying read error not preserved: err=%v pe.Err=%v", err, pe.Err)
		}
		if !ef.closed {
			t.Error("errored file was not closed")
		}
	})

	t.Run("StrictCanonicalNoTrailingNewlineTrimAndDigestChecks", func(t *testing.T) {
		// Tampered byte under valid pin -> StageDigest / ErrDigestMismatch.
		tampered := strings.Replace(string(rawFirst), ",12,0,", ",0,12,", 1)
		mfsTampered := fstest.MapFS{"test/" + first + ".json": {Data: []byte(tampered)}}
		_, err := bank.Open(mfsTampered, "test", first)
		assertBankPinnedErr(t, err, pinned.StageDigest, pinned.ErrDigestMismatch, "test/"+first+".json", pinned.DefaultMaxBytes)
		if !strings.Contains(err.Error(), "memoria: snapshot digest mismatch or excessive size") {
			t.Errorf("digest error missing bank prefix: %q", err.Error())
		}

		// Empty 0-byte file under sha256("") passes byte verification but fails JSON decode in bank.Open.
		emptyPin := contracttest.PinBytes(nil)
		mfsEmpty := fstest.MapFS{"test/" + emptyPin + ".json": {Data: nil}}
		rEmpty, err := bank.Open(mfsEmpty, "test", emptyPin)
		if err == nil || rEmpty != nil {
			t.Fatalf("empty file under sha256(\"\") accepted: (%v, %v)", rEmpty, err)
		}
		if errors.Is(err, pinned.ErrDigestMismatch) {
			t.Fatalf("empty file under sha256(\"\") should fail decode, not digest: %v", err)
		}

		// Re-pinned valid canonical JSON with trailing '\n' MUST be rejected (no newline trim).
		withNewline := append(bytes.Clone(rawFirst), '\n')
		nlPin := contracttest.PinBytes(withNewline)
		mfsNL := fstest.MapFS{"test/" + nlPin + ".json": {Data: withNewline}}
		if _, err := bank.Open(mfsNL, "test", nlPin); err == nil {
			t.Fatal("bank.Open accepted canonical JSON with trailing newline")
		} else if errors.Is(err, pinned.ErrDigestMismatch) || errors.Is(err, pinned.ErrTooLarge) {
			t.Fatalf("trailing newline should fail canonical check, not pinned.Read: %v", err)
		}

		// Pretty-printed JSON with identical values and valid pin MUST be rejected.
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, rawFirst, "", "  "); err != nil {
			t.Fatal(err)
		}
		prettyPin := contracttest.PinBytes(pretty.Bytes())
		mfsPretty := fstest.MapFS{"test/" + prettyPin + ".json": {Data: pretty.Bytes()}}
		if _, err := bank.Open(mfsPretty, "test", prettyPin); err == nil {
			t.Fatal("bank.Open accepted pretty-printed non-canonical JSON")
		}
	})

	t.Run("RealDirFSDirectoryTrapAndConcurrentRace", func(t *testing.T) {
		dir := t.TempDir()
		roomDir := filepath.Join(dir, "test")
		if err := os.MkdirAll(roomDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(roomDir, first+".json"), rawFirst, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(roomDir, "current"), []byte("poisoned"), 0o600); err != nil {
			t.Fatal(err)
		}
		dirPin := contracttest.PinBytes([]byte("dir-masquerade"))
		if err := os.Mkdir(filepath.Join(roomDir, dirPin+".json"), 0o755); err != nil {
			t.Fatal(err)
		}

		root := os.DirFS(dir)
		missPin := contracttest.PinBytes([]byte("missing-snapshot"))
		_, err := bank.Open(root, "test", missPin)
		assertBankPinnedErr(t, err, pinned.StageOpen, pinned.ErrNotFound, "test/"+missPin+".json", pinned.DefaultMaxBytes)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("missing file error should match fs.ErrNotExist: %v", err)
		}

		_, err = bank.Open(root, "test", dirPin)
		var pe *pinned.Error
		if !errors.As(err, &pe) || pe.Sentinel != pinned.ErrIO || pe.Err == nil {
			t.Fatalf("directory at snapshot path: got %v, want *pinned.Error with ErrIO and non-nil Err", err)
		}

		var wg sync.WaitGroup
		errCh := make(chan error, 16)
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 8 {
					r, rerr := bank.Open(root, "test", first)
					if rerr != nil {
						errCh <- rerr
						return
					}
					fc, qerr := r.Query(1, 2)
					if qerr != nil || fc.Prediction == nil || *fc.Prediction != "C" {
						errCh <- fmt.Errorf("unexpected concurrent forecast: (%+v, %v)", fc, qerr)
						return
					}
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for cerr := range errCh {
			t.Fatal(cerr)
		}
	})
}

func assertBankPinnedErr(
	t *testing.T,
	err error,
	wantStage pinned.Stage,
	wantSentinel error,
	wantPath string,
	wantLimit int64,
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
	return pe
}

type bankSpyFS struct {
	mu     sync.Mutex
	opens  []string
	openFn func(name string) (fs.File, error)
}

func (s *bankSpyFS) Open(name string) (fs.File, error) {
	s.mu.Lock()
	s.opens = append(s.opens, name)
	fn := s.openFn
	s.mu.Unlock()
	if fn != nil {
		return fn(name)
	}
	return nil, fs.ErrNotExist
}

func (s *bankSpyFS) openCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.opens)
}

func (s *bankSpyFS) openedPaths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.opens))
	copy(out, s.opens)
	return out
}

type bankFakeInfo struct {
	name string
	size int64
}

func (i bankFakeInfo) Name() string       { return i.name }
func (i bankFakeInfo) Size() int64        { return i.size }
func (i bankFakeInfo) Mode() fs.FileMode  { return 0o600 }
func (i bankFakeInfo) ModTime() time.Time { return time.Time{} }
func (i bankFakeInfo) IsDir() bool        { return false }
func (i bankFakeInfo) Sys() any           { return nil }

type bankInfiniteFile struct {
	name      string
	limit     int // 0 means unbounded
	bytesRead int64
	closed    bool
}

func (f *bankInfiniteFile) Stat() (fs.FileInfo, error) { return bankFakeInfo{name: f.name}, nil }
func (f *bankInfiniteFile) Close() error               { f.closed = true; return nil }
func (f *bankInfiniteFile) Read(p []byte) (int, error) {
	if f.limit > 0 {
		rem := int64(f.limit) - f.bytesRead
		if rem <= 0 {
			return 0, io.EOF
		}
		if int64(len(p)) > rem {
			p = p[:rem]
		}
	}
	for i := range p {
		p[i] = ' '
	}
	f.bytesRead += int64(len(p))
	return len(p), nil
}

type bankErrReadFile struct {
	name   string
	err    error
	closed bool
}

func (f *bankErrReadFile) Stat() (fs.FileInfo, error) { return bankFakeInfo{name: f.name}, nil }
func (f *bankErrReadFile) Close() error               { f.closed = true; return nil }
func (f *bankErrReadFile) Read([]byte) (int, error)   { return 0, f.err }
