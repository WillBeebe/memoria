package precision

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// AllowPatterns matches the pinned repository files downloaded by Fetch.
var AllowPatterns = []string{"model*.safetensors", "*.json", "*.jinja", "merges.txt"}

// AllowedModelFile reports whether name matches one of AllowPatterns.
func AllowedModelFile(name string) bool {
	base := filepath.Base(name)
	for _, pat := range AllowPatterns {
		if ok, err := filepath.Match(pat, base); err == nil && ok {
			return true
		}
	}
	return false
}

type hfTreeEntry struct {
	Type string `json:"type"`
	Path string `json:"path"`
}

// Fetch downloads pinned model weights and tokenizer metadata from HuggingFace
// for each size in Revs into outDir/<size>/.
func Fetch(ctx context.Context, client *http.Client, baseURL, outDir string, w io.Writer) error {
	if client == nil {
		client = http.DefaultClient
	}
	if baseURL == "" {
		baseURL = "https://huggingface.co"
	}
	for _, size := range []string{"8B", "14B"} {
		rev := Revs[size]
		if w != nil {
			fmt.Fprintf(w, "Fetching %s\n", size)
		}
		treeURL := fmt.Sprintf("%s/api/models/Qwen/Qwen3-%s/tree/%s", baseURL, size, rev)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, treeURL, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("precision fetch %s tree: %w", size, err)
		}
		var entries []hfTreeEntry
		err = json.NewDecoder(resp.Body).Decode(&entries)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("precision fetch %s decode tree: %w", size, err)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("precision fetch %s tree status %d", size, resp.StatusCode)
		}
		targetDir := filepath.Join(outDir, "Qwen3-"+size)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type != "file" || !AllowedModelFile(entry.Path) {
				continue
			}
			dest := filepath.Join(targetDir, filepath.FromSlash(entry.Path))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			fileURL := fmt.Sprintf("%s/Qwen/Qwen3-%s/resolve/%s/%s", baseURL, size, rev, entry.Path)
			fReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
			if err != nil {
				return err
			}
			fResp, err := client.Do(fReq)
			if err != nil {
				return fmt.Errorf("precision fetch %s %s: %w", size, entry.Path, err)
			}
			if fResp.StatusCode != http.StatusOK {
				fResp.Body.Close()
				return fmt.Errorf("precision fetch %s %s status %d", size, entry.Path, fResp.StatusCode)
			}
			out, err := os.Create(dest)
			if err != nil {
				fResp.Body.Close()
				return err
			}
			_, copyErr := io.Copy(out, fResp.Body)
			closeErr := out.Close()
			fResp.Body.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		if w != nil {
			fmt.Fprintf(w, "Ready %s\n", size)
		}
	}
	return nil
}
