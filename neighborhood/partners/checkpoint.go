package partners

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	n "github.com/WillBeebe/memoria/neighborhood"
)

// Validate the entire room, including inactive edges and the selection
// cursors that determine the first question after a restart.
func (s *snapshot) valid() bool {
	if s.Room != Room || s.Model == "" || uint64(s.Windows) > s.Last || (s.Windows == 0) != (s.Last == 0) {
		return false
	}
	for i := range s.Rows {
		h := &s.Rows[i]
		if h.Tried > h.Used || h.Searched >= 16 || h.Used > 4 || h.Credit > 8 || h.Cursor >= eligible || h.Phase >= 4 || h.Retry >= max(1, h.Used) || h.Active >= Groups {
			return false
		}
		var count uint64
		for p, v := range h.Edges {
			if v.Matches > v.Questions || p/n.Branch == i/n.Branch && v.Questions != 0 {
				return false
			}
			count += uint64(v.Questions)
		}
		if !h.Balance.valid(h, count) || !h.Invitations.valid(h) || h.Invitations.Pending && !s.Delayed {
			return false
		}
		if count > uint64(s.Windows) || count > 0 && h.Edges[h.Active].Questions == 0 || h.Credit > 0 && h.Edges[h.Active].Matches == 0 {
			return false
		}
		if count == 0 && *h != (row{}) {
			return false
		}
		var seen [Groups]bool
		for j, p := range h.Familiar {
			if j >= int(h.Used) {
				if p != 0 {
					return false
				}
				continue
			}
			if p >= Groups || seen[p] || h.Edges[p].Matches < 4 {
				return false
			}
			seen[p] = true
		}
		if h.Credit == 8 && !seen[h.Active] {
			return false
		}
	}
	return true
}

func pin(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Save publishes exact selected-edge counts and bounded learner state by
// atomic replacement. Retain the returned digest outside the room.
func (r *Reader) Save(path string) (string, error) {
	if r.inWindow || !r.data.valid() {
		return "", errors.New("partners: invalid relationship room")
	}
	raw, err := json.Marshal(r.data)
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')
	f, err := os.CreateTemp(filepath.Dir(path), ".partners-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return pin(raw), nil
}

func Load(model *n.Model, path, digest string, recall Strategy) (*Reader, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if digest != pin(raw) {
		return nil, errors.New("partners: digest mismatch")
	}
	s := new(snapshot)
	if err = json.Unmarshal(raw, s); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(s)
	if err != nil || !bytes.Equal(append(encoded, '\n'), raw) || s.Model != model.Fingerprint() || !s.valid() {
		return nil, errors.New("partners: incompatible or invalid room")
	}
	return open(model, s, recall)
}
