// Package pinned provides a bounded, immutable, SHA-256 content-addressed
// snapshot byte reader under Memoria's Design-B pin-only invariant.
//
// Callers supply an explicit lowercase 64-hex SHA-256 version pin; Read opens
// only "<room>/<version>.json" and never follows mutable "<room>/current"
// pointers. JSON decoding, canonical formatting, schema checks, room-policy
// extensions, trust/age checks, and tie handling stay with each caller.
package pinned

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"strings"
)

// DefaultMaxBytes is the default 4 KiB snapshot byte cap matching memoria/bank.Open.
const DefaultMaxBytes int64 = 4096

// Options configures bounded immutable snapshot reads.
type Options struct {
	// MaxBytes is required (> 0) and bounds the maximum accepted snapshot size in bytes.
	MaxBytes int64
	// RoomCheck is an optional caller room-grammar policy executed AFTER the
	// non-overridable path-safety floor. When nil, DefaultRoomCheck is applied.
	RoomCheck func(string) bool
}

// Stage identifies which fail-closed execution stage rejected a pinned read.
type Stage string

const (
	StageValidate Stage = "validate"
	StageOpen     Stage = "open"
	StageRead     Stage = "read"
	StageDigest   Stage = "digest"
)

var (
	ErrNilFS          = errors.New("memoria/pinned: nil filesystem")
	ErrInvalidLimit   = errors.New("memoria/pinned: non-positive max bytes")
	ErrInvalidRoom    = errors.New("memoria/pinned: invalid room")
	ErrInvalidPin     = errors.New("memoria/pinned: invalid version pin")
	ErrNotFound       = errors.New("memoria/pinned: snapshot not found")
	ErrIO             = errors.New("memoria/pinned: filesystem i/o error")
	ErrTooLarge       = errors.New("memoria/pinned: snapshot exceeds max bytes")
	ErrDigestMismatch = errors.New("memoria/pinned: sha256 digest mismatch")
)

// Error preserves the failing stage, canonical sentinel, validated path metadata,
// and any underlying filesystem error for caller adapters.
type Error struct {
	Stage    Stage  // Failing stage (validate|open|read|digest).
	Sentinel error  // Canonical package sentinel above (always non-nil from Read).
	Room     string // Requested room.
	Pin      string // Requested version pin.
	Path     string // "<room>/<pin>.json" once validated; empty on StageValidate.
	Limit    int64  // Requested MaxBytes.
	Err      error  // Underlying open/read/probe error preserved for callers (nil if none).
}

// Error formats the failing stage, canonical sentinel, and underlying error
// without echoing unvalidated Room or Pin strings.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	msg := "memoria/pinned"
	if e.Stage != "" {
		msg += ": " + string(e.Stage)
	}
	if e.Sentinel != nil {
		msg += ": " + e.Sentinel.Error()
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap exposes the canonical sentinel and optional underlying filesystem error
// so callers can match either via errors.Is or errors.As.
func (e *Error) Unwrap() []error {
	if e == nil {
		return nil
	}
	if e.Sentinel == nil && e.Err == nil {
		return nil
	}
	if e.Sentinel == nil {
		return []error{e.Err}
	}
	if e.Err != nil {
		return []error{e.Sentinel, e.Err}
	}
	return []error{e.Sentinel}
}

// DefaultRoomCheck enforces the canonical bank room grammar ^[a-z0-9][a-z0-9_-]{0,62}$.
func DefaultRoomCheck(room string) bool {
	if len(room) < 1 || len(room) > 63 {
		return false
	}
	if !isLowerAlnum(room[0]) {
		return false
	}
	for i := 1; i < len(room); i++ {
		c := room[i]
		if !isLowerAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// IsValidPin reports whether version is an exact 64-byte lowercase ASCII hex SHA-256 digest.
func IsValidPin(version string) bool {
	if len(version) != 64 {
		return false
	}
	for i := 0; i < 64; i++ {
		c := version[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// roomPathSafe enforces the non-overridable path-safety floor before any caller RoomCheck.
func roomPathSafe(room string) bool {
	if len(room) < 1 || len(room) > 64 {
		return false
	}
	if !isASCIIAlnum(room[0]) {
		return false
	}
	for i := 0; i < len(room); i++ {
		c := room[i]
		if !isASCIIAlnum(c) && c != '.' && c != '_' && c != ':' && c != '-' {
			return false
		}
	}
	return !strings.Contains(room, "..")
}

func isLowerAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func isASCIIAlnum(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

type eofReader struct {
	r      io.Reader
	sawEOF bool
}

func (e *eofReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) {
		e.sawEOF = true
	}
	return n, err
}

// Read validates arguments fail-closed, opens "<room>/<version>.json" (never "<room>/current"),
// reads within opts.MaxBytes without integer overflow, verifies exact SHA-256 digest equality,
// and returns the verified snapshot bytes.
func Read(root fs.FS, room, version string, opts Options) ([]byte, error) {
	// Step 1: Validate inputs fail-closed before touching root.
	if root == nil {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrNilFS,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}
	if opts.MaxBytes <= 0 {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrInvalidLimit,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}
	if !roomPathSafe(room) {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrInvalidRoom,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}
	roomCheck := opts.RoomCheck
	if roomCheck == nil {
		roomCheck = DefaultRoomCheck
	}
	if !roomCheck(room) {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrInvalidRoom,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}
	if !IsValidPin(version) {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrInvalidPin,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}

	// Step 2: Construct pinned relative path (Design B: never read "<room>/current").
	relPath := room + "/" + version + ".json"
	if !fs.ValidPath(relPath) {
		return nil, &Error{
			Stage:    StageValidate,
			Sentinel: ErrInvalidRoom,
			Room:     room,
			Pin:      version,
			Limit:    opts.MaxBytes,
		}
	}

	// Step 3: Open strictly before deferring Close, guarding against nil fs.File.
	f, err := root.Open(relPath)
	if err != nil {
		sentinel := ErrIO
		if errors.Is(err, fs.ErrNotExist) {
			sentinel = ErrNotFound
		}
		return nil, &Error{
			Stage:    StageOpen,
			Sentinel: sentinel,
			Room:     room,
			Pin:      version,
			Path:     relPath,
			Limit:    opts.MaxBytes,
			Err:      err,
		}
	}
	if f == nil {
		return nil, &Error{
			Stage:    StageOpen,
			Sentinel: ErrIO,
			Room:     room,
			Pin:      version,
			Path:     relPath,
			Limit:    opts.MaxBytes,
			Err:      errors.New("nil fs.File"),
		}
	}
	defer f.Close()

	// Step 4: Overflow-free bounded read (never compute opts.MaxBytes + 1).
	er := &eofReader{r: f}
	raw, err := io.ReadAll(io.LimitReader(er, opts.MaxBytes))
	if err != nil {
		return nil, &Error{
			Stage:    StageRead,
			Sentinel: ErrIO,
			Room:     room,
			Pin:      version,
			Path:     relPath,
			Limit:    opts.MaxBytes,
			Err:      err,
		}
	}

	// Step 5: Guarded 1-byte oversize probe with zero post-EOF reads.
	if int64(len(raw)) == opts.MaxBytes && !er.sawEOF {
		var probe [1]byte
		_, probeErr := io.ReadFull(f, probe[:])
		switch {
		case probeErr == nil:
			return nil, &Error{
				Stage:    StageRead,
				Sentinel: ErrTooLarge,
				Room:     room,
				Pin:      version,
				Path:     relPath,
				Limit:    opts.MaxBytes,
			}
		case errors.Is(probeErr, io.EOF):
			// Exact-limit payload; proceed to digest check.
		default:
			return nil, &Error{
				Stage:    StageRead,
				Sentinel: ErrIO,
				Room:     room,
				Pin:      version,
				Path:     relPath,
				Limit:    opts.MaxBytes,
				Err:      probeErr,
			}
		}
	}

	// Step 6: Verify exact lowercase SHA-256 hex digest.
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != version {
		return nil, &Error{
			Stage:    StageDigest,
			Sentinel: ErrDigestMismatch,
			Room:     room,
			Pin:      version,
			Path:     relPath,
			Limit:    opts.MaxBytes,
		}
	}

	return raw, nil
}
