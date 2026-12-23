package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// ErrAuditCorrupt reports a hash-chain mismatch or tampered audit entry.
var ErrAuditCorrupt = errors.New("harness: audit trail integrity failure")

// AuditEntry is an immutable, hash-chained record in the append-only audit log.
// It stores only structural edit metadata, hashes, and reasons—never answer keys
// or reader transcripts.
type AuditEntry struct {
	Seq             uint64         `json:"seq"`
	Version         uint64         `json:"version"`
	PrevVersion     uint64         `json:"prev_version"`
	Kind            string         `json:"kind"`
	Edits           []EditProposal `json:"edits,omitempty"`
	TargetVersion   uint64         `json:"target_version,omitempty"`
	Reason          string         `json:"reason"`
	StateSHA256     string         `json:"state_sha256"`
	PrevEntrySHA256 string         `json:"prev_entry_sha256"`
	EntrySHA256     string         `json:"entry_sha256"`
}

func (e AuditEntry) clone() AuditEntry {
	out := e
	if e.Edits != nil {
		out.Edits = make([]EditProposal, len(e.Edits))
		for i, ed := range e.Edits {
			ed.MoveIDs = slices.Clone(ed.MoveIDs)
			out.Edits[i] = ed
		}
	}
	return out
}

func computeEntryHash(e AuditEntry) (string, error) {
	payload := struct {
		Seq             uint64         `json:"seq"`
		Version         uint64         `json:"version"`
		PrevVersion     uint64         `json:"prev_version"`
		Kind            string         `json:"kind"`
		Edits           []EditProposal `json:"edits,omitempty"`
		TargetVersion   uint64         `json:"target_version,omitempty"`
		Reason          string         `json:"reason"`
		StateSHA256     string         `json:"state_sha256"`
		PrevEntrySHA256 string         `json:"prev_entry_sha256"`
	}{
		Seq:             e.Seq,
		Version:         e.Version,
		PrevVersion:     e.PrevVersion,
		Kind:            e.Kind,
		Edits:           e.Edits,
		TargetVersion:   e.TargetVersion,
		Reason:          e.Reason,
		StateSHA256:     e.StateSHA256,
		PrevEntrySHA256: e.PrevEntrySHA256,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return sha256Hex(raw), nil
}

// AuditTrail maintains an append-only, SHA-256 hash-chained history of host transitions.
type AuditTrail struct {
	mu      sync.RWMutex
	entries []AuditEntry
}

// NewAuditTrail creates an empty append-only AuditTrail.
func NewAuditTrail() *AuditTrail {
	return &AuditTrail{}
}

// Append hashes and appends a new entry to the tail of the audit trail.
func (a *AuditTrail) Append(entry AuditEntry) (AuditEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	prevHash := ""
	if n := len(a.entries); n > 0 {
		prev := a.entries[n-1]
		prevHash = prev.EntrySHA256
		if entry.Version < prev.Version {
			return AuditEntry{}, fmt.Errorf("%w: non-monotonic version %d < %d", ErrAuditCorrupt, entry.Version, prev.Version)
		}
	}
	clean := entry.clone()
	clean.Seq = uint64(len(a.entries) + 1)
	clean.PrevEntrySHA256 = prevHash
	hash, err := computeEntryHash(clean)
	if err != nil {
		return AuditEntry{}, err
	}
	clean.EntrySHA256 = hash
	a.entries = append(a.entries, clean)
	return clean.clone(), nil
}

// Entries returns a deep copy of all audit entries in append order.
func (a *AuditTrail) Entries() []AuditEntry {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]AuditEntry, len(a.entries))
	for i, e := range a.entries {
		out[i] = e.clone()
	}
	return out
}

// Len returns the number of entries in the audit trail.
func (a *AuditTrail) Len() int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return len(a.entries)
}

// EntryForVersion returns the first audit entry that published version.
func (a *AuditTrail) EntryForVersion(version uint64) (AuditEntry, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, e := range a.entries {
		if e.Version == version && e.Kind != "abstain" {
			return e.clone(), true
		}
	}
	return AuditEntry{}, false
}

// Verify checks sequence numbers, monotonic versions, prev-hash links, and
// SHA-256 digests across the entire audit trail.
func (a *AuditTrail) Verify() error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return VerifyEntries(a.entries)
}

// VerifyEntries verifies an exported slice of AuditEntry records.
func VerifyEntries(entries []AuditEntry) error {
	prevHash := ""
	var prevVersion uint64
	for i, e := range entries {
		wantSeq := uint64(i + 1)
		if e.Seq != wantSeq {
			return fmt.Errorf("%w: entry %d has seq %d, want %d", ErrAuditCorrupt, i, e.Seq, wantSeq)
		}
		if e.PrevEntrySHA256 != prevHash {
			return fmt.Errorf("%w: entry %d prev hash mismatch", ErrAuditCorrupt, wantSeq)
		}
		if len(e.StateSHA256) != 64 {
			return fmt.Errorf("%w: entry %d invalid state sha256", ErrAuditCorrupt, wantSeq)
		}
		if i > 0 && e.Version < prevVersion {
			return fmt.Errorf("%w: entry %d version regression %d < %d", ErrAuditCorrupt, wantSeq, e.Version, prevVersion)
		}
		gotHash, err := computeEntryHash(e)
		if err != nil {
			return err
		}
		if gotHash != e.EntrySHA256 {
			return fmt.Errorf("%w: entry %d digest mismatch", ErrAuditCorrupt, wantSeq)
		}
		prevHash = e.EntrySHA256
		prevVersion = e.Version
	}
	return nil
}
