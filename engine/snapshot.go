package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"math"
	"slices"
)

const magic = "memoria-engine-v1\n"

var ErrSnapshot = errors.New("engine: invalid snapshot")

// Save serializes the current versions, sorted by scope. The checksum
// detects accidental corruption. Callers must establish trust separately.
func (c *Coordinator) Save(w io.Writer) error {
	c.mu.RLock()
	entries := maps.Clone(c.entries)
	c.mu.RUnlock()
	return saveEntries(w, entries)
}

// Save exports only the explicitly granted scopes that existed when the
// view was created. Versions are preserved. Load restores their data into
// a separate coordinator. The receiving host chooses its own grants.
func (v View) Save(w io.Writer) error {
	return saveEntries(w, v.grants)
}

func saveEntries(w io.Writer, entries map[string]entry) error {
	hash := sha256.New()
	out := io.MultiWriter(w, hash)
	if _, err := io.WriteString(out, magic); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		e := entries[name]
		if e.version == 0 {
			continue // A view can pin the absence of a requested scope.
		}
		header := append([]byte{byte(len(name))}, name...)
		header = binary.BigEndian.AppendUint64(header, e.version)
		header = binary.BigEndian.AppendUint64(header, uint64(len(e.data)))
		if _, err := out.Write(header); err != nil {
			return err
		}
		if _, err := out.Write(e.data); err != nil {
			return err
		}
	}
	// Zero length terminates the sorted records. A scope is never empty.
	if _, err := out.Write([]byte{0}); err != nil {
		return err
	}
	_, err := io.Copy(w, bytes.NewReader(hash.Sum(nil)))
	return err
}

// Load validates one complete snapshot. No partially restored scopes become
// available on failure. Use a bounded, trusted input appropriate to the host.
func Load(r io.Reader) (*Coordinator, error) {
	hash := sha256.New()
	in := io.TeeReader(r, hash)
	var tag [len(magic)]byte
	if _, err := io.ReadFull(in, tag[:]); err != nil || string(tag[:]) != magic {
		return nil, ErrSnapshot
	}
	c := &Coordinator{entries: make(map[string]entry)}
	prev := ""
	for {
		var size [1]byte
		if _, err := io.ReadFull(in, size[:]); err != nil {
			return nil, ErrSnapshot
		}
		if size[0] == 0 {
			break
		}
		raw := make([]byte, int(size[0]))
		if _, err := io.ReadFull(in, raw); err != nil {
			return nil, ErrSnapshot
		}
		name := string(raw)
		if name <= prev || !validScope(name) {
			return nil, ErrSnapshot
		}
		var header [2]uint64
		if err := binary.Read(in, binary.BigEndian, &header); err != nil || header[0] == 0 || header[1] > math.MaxInt {
			return nil, ErrSnapshot
		}
		// Allocate in proportion to actual bytes, never a claimed size.
		data, err := io.ReadAll(io.LimitReader(in, int64(header[1])))
		if err != nil || uint64(len(data)) != header[1] {
			return nil, ErrSnapshot
		}
		c.entries[name] = entry{version: header[0], data: data}
		prev = name
	}
	tail, err := io.ReadAll(io.LimitReader(r, sha256.Size+1))
	if err != nil || !bytes.Equal(tail, hash.Sum(nil)) {
		return nil, ErrSnapshot
	}
	return c, nil
}
