package mater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// EvidenceDiffSchema identifies Vestigium's V01 neutral evidence diff wire format.
	EvidenceDiffSchema = "vestigium/evidence-diff/v1"

	// MaxInvalidationBytes caps neutral invalidation diff JSON payloads before decoding.
	MaxInvalidationBytes = 256 << 10

	// MaxInvalidationChanges caps change items admitted from a single V01 diff payload.
	MaxInvalidationChanges = 256

	// MaxInvalidationReasons caps reason/cause/root entries per change item.
	MaxInvalidationReasons = 64
)

var (
	// ErrInvalidDiff reports malformed, duplicate-key, noncanonical, or schema-mismatched diff JSON.
	ErrInvalidDiff = errors.New("memoria/mater: invalid evidence diff")
	// ErrDiffTooLarge reports an evidence diff exceeding bounded size or collection caps.
	ErrDiffTooLarge = errors.New("memoria/mater: evidence diff exceeds bounds")
)

// StaleReason mirrors V01's neutral stale reason item without importing Vestigium.
type StaleReason struct {
	Kind     string `json:"kind"`
	SourceID string `json:"source_id"`
	ViaID    string `json:"via_id"`
	Detail   string `json:"detail"`
}

// EvidenceCause mirrors V01's neutral cause attribution item without importing Vestigium.
type EvidenceCause struct {
	RootClaimID           string   `json:"root_claim_id"`
	ImmediateCauseID      string   `json:"immediate_cause_id"`
	ReasonKind            string   `json:"reason_kind"`
	ReasonDetail          string   `json:"reason_detail"`
	PinnedPriorRevision   uint64   `json:"pinned_prior_revision"`
	PinnedCurrentRevision uint64   `json:"pinned_current_revision"`
	PriorEvidenceSHA256   string   `json:"prior_evidence_sha256"`
	CurrentEvidenceSHA256 string   `json:"current_evidence_sha256"`
	DependencyPath        []string `json:"dependency_path"`
}

// EvidenceChange mirrors one V01 claim change record in neutral wire format.
type EvidenceChange struct {
	ClaimID                     string          `json:"claim_id"`
	Kind                        string          `json:"kind"`
	Depth                       int             `json:"depth"`
	Current                     bool            `json:"current"`
	Stale                       bool            `json:"stale"`
	Expired                     bool            `json:"expired"`
	RequiresRevalidation        bool            `json:"requires_revalidation"`
	RootClaimID                 string          `json:"root_claim_id"`
	RootClaimIDs                []string        `json:"root_claim_ids"`
	ImmediateCause              string          `json:"immediate_cause"`
	ImmediateCauses             []string        `json:"immediate_causes"`
	BlockingDependencies        []string        `json:"blocking_dependencies"`
	DependencyPath              []string        `json:"dependency_path"`
	DependencyPaths             [][]string      `json:"dependency_paths"`
	StaleReasons                []StaleReason   `json:"stale_reasons"`
	Causes                      []EvidenceCause `json:"causes"`
	PriorRevision               uint64          `json:"prior_revision"`
	CurrentRevision             uint64          `json:"current_revision"`
	PinnedPriorRevision         uint64          `json:"pinned_prior_revision"`
	PinnedCurrentRevision       uint64          `json:"pinned_current_revision"`
	Expiry                      string          `json:"expiry"`
	PriorEvidenceSHA256         string          `json:"prior_evidence_sha256"`
	CurrentEvidenceSHA256       string          `json:"current_evidence_sha256"`
	PinnedPriorEvidenceSHA256   string          `json:"pinned_prior_evidence_sha256"`
	PinnedCurrentEvidenceSHA256 string          `json:"pinned_current_evidence_sha256"`
}

// EvidenceDiff represents V01's neutral read-only evidence diff payload.
type EvidenceDiff struct {
	Schema            string           `json:"schema"`
	Tenant            string           `json:"tenant,omitempty"`
	BeforeHead        string           `json:"before_head"`
	AfterHead         string           `json:"after_head"`
	BeforeEvaluatedAt string           `json:"before_evaluated_at"`
	EvaluatedAt       string           `json:"evaluated_at"`
	Changes           []EvidenceChange `json:"changes"`
}

// InvalidationNotice is Memoria/Mater's bounded neutral invalidation entry mapped from V01.
type InvalidationNotice struct {
	Tenant                string
	ClaimID               string
	Kind                  string
	Current               bool
	Stale                 bool
	Expired               bool
	PriorRevision         uint64
	CurrentRevision       uint64
	PinnedPriorRevision   uint64
	PinnedCurrentRevision uint64
	PriorDigest           string
	CurrentDigest         string
	RootClaimIDs          []string
	ImmediateCauses       []string
	ReasonKinds           []string
	RequiresInvalidation  bool
}

// DecodeEvidenceDiff decodes a bounded neutral V01 evidence diff from r.
func DecodeEvidenceDiff(r io.Reader) (EvidenceDiff, error) {
	if r == nil {
		return EvidenceDiff{}, fmt.Errorf("%w: nil reader", ErrInvalidDiff)
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxInvalidationBytes+1))
	if err != nil {
		return EvidenceDiff{}, fmt.Errorf("%w: %v", ErrInvalidDiff, err)
	}
	return DecodeEvidenceDiffBytes(raw)
}

// DecodeEvidenceDiffBytes decodes and validates bounded neutral V01 evidence diff JSON bytes.
func DecodeEvidenceDiffBytes(raw []byte) (EvidenceDiff, error) {
	if len(raw) == 0 {
		return EvidenceDiff{}, fmt.Errorf("%w: empty payload", ErrInvalidDiff)
	}
	if len(raw) > MaxInvalidationBytes {
		return EvidenceDiff{}, fmt.Errorf("%w: payload %d exceeds %d bytes", ErrDiffTooLarge, len(raw), MaxInvalidationBytes)
	}
	if !utf8.Valid(raw) {
		return EvidenceDiff{}, fmt.Errorf("%w: invalid UTF-8", ErrInvalidDiff)
	}
	if err := checkUniqueJSONObjectKeys(raw); err != nil {
		return EvidenceDiff{}, fmt.Errorf("%w: %v", ErrInvalidDiff, err)
	}

	var diff EvidenceDiff
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&diff); err != nil {
		return EvidenceDiff{}, fmt.Errorf("%w: %v", ErrInvalidDiff, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return EvidenceDiff{}, fmt.Errorf("%w: unexpected trailing JSON data", ErrInvalidDiff)
	}
	if diff.Schema != EvidenceDiffSchema {
		return EvidenceDiff{}, fmt.Errorf("%w: unsupported schema %q", ErrInvalidDiff, diff.Schema)
	}
	if diff.Tenant != "" && strings.TrimSpace(diff.Tenant) != diff.Tenant {
		return EvidenceDiff{}, fmt.Errorf("%w: invalid tenant %q", ErrInvalidDiff, diff.Tenant)
	}
	if len(diff.Changes) > MaxInvalidationChanges {
		return EvidenceDiff{}, fmt.Errorf("%w: %d changes exceed %d", ErrDiffTooLarge, len(diff.Changes), MaxInvalidationChanges)
	}

	seen := make(map[string]struct{}, len(diff.Changes))
	for i, ch := range diff.Changes {
		id := strings.TrimSpace(ch.ClaimID)
		if id == "" || id != ch.ClaimID {
			return EvidenceDiff{}, fmt.Errorf("%w: change[%d] invalid claim_id %q", ErrInvalidDiff, i, ch.ClaimID)
		}
		if _, dup := seen[id]; dup {
			return EvidenceDiff{}, fmt.Errorf("%w: duplicate claim_id %q", ErrInvalidDiff, id)
		}
		seen[id] = struct{}{}
		if ch.Depth < 0 {
			return EvidenceDiff{}, fmt.Errorf("%w: change[%d] negative depth %d", ErrInvalidDiff, i, ch.Depth)
		}
		if len(ch.RootClaimIDs) > MaxInvalidationReasons ||
			len(ch.ImmediateCauses) > MaxInvalidationReasons ||
			len(ch.BlockingDependencies) > MaxInvalidationReasons ||
			len(ch.DependencyPaths) > MaxInvalidationReasons ||
			len(ch.Causes) > MaxInvalidationReasons ||
			len(ch.StaleReasons) > MaxInvalidationReasons {
			return EvidenceDiff{}, fmt.Errorf("%w: change[%d] reasons/dependencies exceed %d", ErrDiffTooLarge, i, MaxInvalidationReasons)
		}
	}
	return diff, nil
}

// MapEvidenceDiff maps a validated V01 EvidenceDiff into a bounded slice of neutral invalidation notices.
func MapEvidenceDiff(diff EvidenceDiff) ([]InvalidationNotice, error) {
	if diff.Schema != EvidenceDiffSchema {
		return nil, fmt.Errorf("%w: unsupported schema %q", ErrInvalidDiff, diff.Schema)
	}
	if diff.Tenant != "" && strings.TrimSpace(diff.Tenant) != diff.Tenant {
		return nil, fmt.Errorf("%w: invalid tenant %q", ErrInvalidDiff, diff.Tenant)
	}
	if len(diff.Changes) > MaxInvalidationChanges {
		return nil, fmt.Errorf("%w: %d changes exceed %d", ErrDiffTooLarge, len(diff.Changes), MaxInvalidationChanges)
	}
	notices := make([]InvalidationNotice, 0, len(diff.Changes))
	seen := make(map[string]struct{}, len(diff.Changes))
	for _, ch := range diff.Changes {
		id := strings.TrimSpace(ch.ClaimID)
		if id == "" || id != ch.ClaimID {
			return nil, fmt.Errorf("%w: invalid claim_id %q", ErrInvalidDiff, ch.ClaimID)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("%w: duplicate claim_id %q", ErrInvalidDiff, id)
		}
		seen[id] = struct{}{}
		if len(ch.RootClaimIDs) > MaxInvalidationReasons ||
			len(ch.ImmediateCauses) > MaxInvalidationReasons ||
			len(ch.StaleReasons) > MaxInvalidationReasons ||
			len(ch.Causes) > MaxInvalidationReasons ||
			len(ch.DependencyPaths) > MaxInvalidationReasons ||
			len(ch.BlockingDependencies) > MaxInvalidationReasons {
			return nil, fmt.Errorf("%w: claim %q exceeds bounded metadata length", ErrDiffTooLarge, id)
		}

		reasons := make([]string, 0, len(ch.StaleReasons))
		for _, r := range ch.StaleReasons {
			if r.Kind != "" && !slices.Contains(reasons, r.Kind) {
				reasons = append(reasons, r.Kind)
			}
		}
		requires := ch.RequiresRevalidation ||
			ch.Expired ||
			ch.Stale ||
			!ch.Current ||
			ch.CurrentRevision != ch.PriorRevision ||
			ch.PinnedCurrentRevision != ch.PinnedPriorRevision ||
			ch.CurrentEvidenceSHA256 != ch.PriorEvidenceSHA256

		notices = append(notices, InvalidationNotice{
			Tenant:                diff.Tenant,
			ClaimID:               id,
			Kind:                  ch.Kind,
			Current:               ch.Current,
			Stale:                 ch.Stale,
			Expired:               ch.Expired,
			PriorRevision:         ch.PriorRevision,
			CurrentRevision:       ch.CurrentRevision,
			PinnedPriorRevision:   ch.PinnedPriorRevision,
			PinnedCurrentRevision: ch.PinnedCurrentRevision,
			PriorDigest:           ch.PriorEvidenceSHA256,
			CurrentDigest:         ch.CurrentEvidenceSHA256,
			RootClaimIDs:          slices.Clone(ch.RootClaimIDs),
			ImmediateCauses:       slices.Clone(ch.ImmediateCauses),
			ReasonKinds:           reasons,
			RequiresInvalidation:  requires,
		})
	}
	return notices, nil
}

// checkUniqueJSONObjectKeys performs a bounded structural JSON walk rejecting duplicate object keys.
func checkUniqueJSONObjectKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return checkJSONValue(dec, 0)
}

func checkJSONValue(dec *json.Decoder, depth int) error {
	if depth > 64 {
		return errors.New("JSON nesting depth exceeds bound")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for dec.More() {
			kTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := kTok.(string)
			if !ok {
				return errors.New("expected string object key")
			}
			if _, dup := seen[key]; dup {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
			if err := checkJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return errors.New("expected closing object brace")
		}
	case '[':
		for dec.More() {
			if err := checkJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return errors.New("expected closing array bracket")
		}
	}
	return nil
}
