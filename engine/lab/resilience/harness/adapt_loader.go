package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/model"
	"github.com/WillBeebe/memoria/engine/organize"
)

// Question matches the schema of engine/lab/adapt practice and probe JSON files.
type Question struct {
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Sources  []string `json:"sources"`
}

// ObservedRow matches recorded reader observations under engine/lab/adapt/**/observed/reader.json.
type ObservedRow struct {
	Reader   string         `json:"reader,omitempty"`
	Mode     string         `json:"mode"`
	Panel    int            `json:"panel,omitempty"`
	Question string         `json:"question"`
	Hits     []catalog.Note `json:"hits"`
	Raw      *model.Proof   `json:"raw,omitempty"`
	Proposal *model.Bridge  `json:"proposal,omitempty"`
	Input    int            `json:"input"`
	Failed   bool           `json:"failed"`
}

// AdaptDataset holds all portable inputs loaded from an engine/lab/adapt fs.FS root.
type AdaptDataset struct {
	Notes              []catalog.Note             `json:"notes"`
	InitialRevisions   []organize.Revision        `json:"initial_revisions"`
	InitialGroups      []catalog.Group            `json:"initial_groups"`
	Practice           [][]Question               `json:"practice"`
	Probes             [][]Question               `json:"probes"`
	ParaphrasePractice [][]Question               `json:"paraphrase_practice"`
	ParaphraseProbes   [][]Question               `json:"paraphrase_probes"`
	ChallengeNotes     []catalog.Note             `json:"challenge_notes"`
	ChallengeProbes    []Question                 `json:"challenge_probes"`
	ChallengeIntake    *organize.Revision         `json:"challenge_intake,omitempty"`
	ChallengeRooms     map[string][]catalog.Group `json:"challenge_rooms,omitempty"`
}

func readJSONFS(root fs.FS, path string, dst any) error {
	raw, err := fs.ReadFile(root, path)
	if err != nil {
		return fmt.Errorf("harness: read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("harness: decode %s: %w", path, err)
	}
	return nil
}

func readOptionalJSONFS(root fs.FS, path string, dst any) (bool, error) {
	raw, err := fs.ReadFile(root, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("harness: read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("harness: decode %s: %w", path, err)
	}
	return true, nil
}

// MergeInitialRooms combines per-batch organize.Revision room proposals into a
// deterministic sorted catalog partition (matching adapt/cmd/train semantics).
func MergeInitialRooms(revs []organize.Revision) []catalog.Group {
	byName := make(map[string][]string)
	for _, rev := range revs {
		for _, g := range rev.Rooms {
			byName[g.Name] = append(byName[g.Name], g.IDs...)
		}
	}
	groups := make([]catalog.Group, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		ids := slices.Clone(byName[name])
		slices.Sort(ids)
		groups = append(groups, catalog.Group{Name: name, IDs: ids})
	}
	return groups
}

// LoadAdapt loads and validates the engine/lab/adapt corpus (notes, practice,
// probes, initial rooms, paraphrase, and challenge) from any portable fs.FS.
func LoadAdapt(root fs.FS) (*AdaptDataset, error) {
	if root == nil {
		return nil, errors.New("harness: nil fs.FS root")
	}
	ds := &AdaptDataset{}
	for _, item := range []struct {
		path string
		dst  any
	}{
		{"data/notes.json", &ds.Notes},
		{"initial/rooms.json", &ds.InitialRevisions},
		{"data/practice.json", &ds.Practice},
		{"data/probes.json", &ds.Probes},
		{"paraphrase/practice.json", &ds.ParaphrasePractice},
		{"paraphrase/probes.json", &ds.ParaphraseProbes},
		{"challenge/data/notes.json", &ds.ChallengeNotes},
		{"challenge/data/probes.json", &ds.ChallengeProbes},
	} {
		if err := readJSONFS(root, item.path, item.dst); err != nil {
			return nil, err
		}
	}

	var intake organize.Revision
	if ok, err := readOptionalJSONFS(root, "challenge/extended/intake.json", &intake); err != nil {
		return nil, err
	} else if ok {
		ds.ChallengeIntake = &intake
	}

	var chRooms map[string][]catalog.Group
	if ok, err := readOptionalJSONFS(root, "challenge/extended/rooms.json", &chRooms); err != nil {
		return nil, err
	} else if ok {
		ds.ChallengeRooms = chRooms
	}

	if err := catalog.Validate(ds.Notes); err != nil {
		return nil, fmt.Errorf("harness: invalid base notes: %w", err)
	}
	ds.InitialGroups = MergeInitialRooms(ds.InitialRevisions)
	if _, err := catalog.Publish(engine.New(), "validate-init", 0, ds.Notes, ds.InitialGroups); err != nil {
		return nil, fmt.Errorf("harness: invalid initial rooms: %w", err)
	}

	baseIDs := make(map[string]bool, len(ds.Notes))
	for _, n := range ds.Notes {
		baseIDs[n.ID] = true
	}
	for _, batches := range [][][]Question{ds.Practice, ds.Probes, ds.ParaphrasePractice, ds.ParaphraseProbes} {
		if err := validateQuestionBatches(batches, baseIDs); err != nil {
			return nil, err
		}
	}

	combined := ds.AllChallengeNotes()
	if err := catalog.Validate(combined); err != nil {
		return nil, fmt.Errorf("harness: invalid combined challenge notes: %w", err)
	}
	allIDs := make(map[string]bool, len(combined))
	for _, n := range combined {
		allIDs[n.ID] = true
	}
	if err := validateQuestionBatches([][]Question{ds.ChallengeProbes}, allIDs); err != nil {
		return nil, err
	}
	return ds, nil
}

func validateQuestionBatches(batches [][]Question, knownIDs map[string]bool) error {
	for i, batch := range batches {
		for j, q := range batch {
			if strings.TrimSpace(q.Question) == "" {
				return fmt.Errorf("harness: batch %d item %d has blank question", i, j)
			}
			if len(q.Sources) > 2 {
				return fmt.Errorf("harness: batch %d item %d has >2 sources", i, j)
			}
			for k, id := range q.Sources {
				if !knownIDs[id] {
					return fmt.Errorf("harness: batch %d item %d references unknown note %q", i, j, id)
				}
				if slices.Contains(q.Sources[:k], id) {
					return fmt.Errorf("harness: batch %d item %d has duplicate source %q", i, j, id)
				}
			}
		}
	}
	return nil
}

// AllChallengeNotes returns a copy of base notes concatenated with challenge notes.
func (d *AdaptDataset) AllChallengeNotes() []catalog.Note {
	out := make([]catalog.Note, 0, len(d.Notes)+len(d.ChallengeNotes))
	out = append(out, d.Notes...)
	out = append(out, d.ChallengeNotes...)
	return out
}

// SanitizeQuestions extracts only question strings, stripping answer keys and
// ground-truth source IDs before passing queries to readers.
func SanitizeQuestions(qs []Question) []string {
	out := make([]string, len(qs))
	for i, q := range qs {
		out[i] = q.Question
	}
	return out
}

// LoadObserved loads recorded reader observation rows from root at relPath.
func LoadObserved(root fs.FS, relPath string) ([]ObservedRow, error) {
	if root == nil {
		return nil, errors.New("harness: nil fs.FS root")
	}
	var rows []ObservedRow
	if err := readJSONFS(root, relPath, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// LoadReviews loads recorded adaptive practice review waves from root at relPath.
func LoadReviews(root fs.FS, relPath string) ([][]adaptive.Review, error) {
	if root == nil {
		return nil, errors.New("harness: nil fs.FS root")
	}
	var waves [][]adaptive.Review
	if err := readJSONFS(root, relPath, &waves); err != nil {
		return nil, err
	}
	return waves, nil
}
