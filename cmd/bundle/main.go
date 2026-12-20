// Command bundle packages a no-download prediction demo (Memoria.zip) from outputs of verify.sh.
package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/WillBeebe/memoria/cmd/bundle/internal/policy"
)

const startMD = `# Shared memory in Fari

Open **Local.html** to see how far a single alert reaches and compare local and global evidence budgets.

Open **Efficiency.html** to compare fixed and adaptive budgets for gathering evidence.

Open **Recall.html** to compare a returning partnership with a stale one.

Open **Links.html** to see domains discover, drop and restore connections.

Open **DomainTrust.html** to compare four domains learning in opposite directions.

Open **Adaptive.html** to compare the response to hidden changes in who improves.

Open **Targeting.html** to explore how quickly the reader finds silent improvements and when accuracy falls.

Open **Intrinsic.html** to compare two learned policies for revisiting neglected contributors.

Open **Renewal.html** to see a Fari reader restart exploration after repeated changes.

Open **Horizon.html** to follow the cost and payoff of early exploration across 10,000 rounds.

Open **Budget.html** to compare the cost of exploration with the chance of finding a better source.

Open **Curiosity.html** to see how a reader rediscovers a source with only one grade per round.

Open **Shift.html** to explore hidden specialty changes, outages, recovery and false redirects.

Open **Domains.html** to compare six topics and see a cold reader choose a source.

Open **Trust.html** to compare learned contributor trust, fixed receipts and peer advice.

Open **Flash.html** to compare the two readers and switch between strict and diagnostic scoring.

Open **Twelve.html** to compare the twelve finalists, their relative support and delayed receipts.

Open **Retrieve.html** to explore two wordings of 128 recorded searches.

Open **Compose.html** to replay two- and three-step routes from separate memories.

Open **Handoff.html** to change teacher support and student temperature on the validation set.

Open **Memory.html** locally. You can select a writer count and switch between rooms that saw the same sequence. The stored Qwen decisions are from the recorded experiment. Reveal the outcome before moving to the next pair.

For a live memory read in a fresh process, use Node 22 or later in the extracted directory.

` + "```sh" + `
node share.cjs predict memory second00 CABBAC --decimals auto
` + "```" + `

Try a different room from second00 to second31. These are read-only snapshots from 4,096 simulated contributors each. They work without downloads. Use a separate directory for writes with your own agents. See README.md for the format and experiments. To rebuild the generated code, install the Fari compiler and point FARIC at it. Regeneration of model outputs is optional and requires the pinned model, which is excluded from this archive.
`

var runtimeFiles = []string{
	"runtime/collective.cjs",
	"runtime/precision.cjs",
	"runtime/votes.cjs",
	"runtime/route.cjs",
	"runtime/search.cjs",
	"runtime/frontier.cjs",
	"runtime/trust.cjs",
	"runtime/recent.cjs",
	"runtime/curiosity.cjs",
	"runtime/budget.cjs",
	"runtime/renewal.cjs",
	"runtime/interest.cjs",
	"runtime/rank.cjs",
	"runtime/adapt.cjs",
	"runtime/localtrust.cjs",
	"runtime/links.cjs",
	"runtime/recall.cjs",
	"runtime/attention.cjs",
}

var buildHTMLFiles = []string{
	"Memory.html",
	"Handoff.html",
	"Local.html",
	"Efficiency.html",
	"Recall.html",
	"Links.html",
	"DomainTrust.html",
	"Adaptive.html",
	"Targeting.html",
	"Intrinsic.html",
	"Renewal.html",
	"Horizon.html",
	"Budget.html",
	"Curiosity.html",
	"Shift.html",
	"Domains.html",
	"Trust.html",
	"Flash.html",
	"Twelve.html",
	"Retrieve.html",
	"Compose.html",
}

var bundleFolders = []string{
	"results", "precision", "docs", "site", "assets", "handoff", "compose",
	"retrieve", "beam", "flash", "trust", "domains", "shift", "curiosity",
	"budget", "renewal", "intrinsic", "targeting", "adaptive", "localtrust",
	"links", "recall", "efficiency", "local",
}

func addFileToZip(zw *zip.Writer, srcPath, arcName string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(arcName)
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

func addBytesToZip(zw *zip.Writer, arcName string, data []byte) error {
	hdr := &zip.FileHeader{
		Name:   filepath.ToSlash(arcName),
		Method: zip.Deflate,
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func hasPycache(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "__pycache__" {
			return true
		}
	}
	return false
}

func verifyZip(zipPath string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		_, copyErr := io.Copy(io.Discard, rc)
		closeErr := rc.Close()
		if copyErr != nil {
			return 0, copyErr
		}
		if closeErr != nil {
			return 0, closeErr
		}
	}
	return len(zr.File), nil
}

func buildBundle(repoRoot, deliveryDir string) (int, error) {
	buildDir := filepath.Join(repoRoot, "build")
	rootBytes, err := os.ReadFile(filepath.Join(buildDir, "extended-root"))
	if err != nil {
		return 0, err
	}
	snapRoot := strings.TrimSpace(string(rootBytes))

	if err := os.MkdirAll(deliveryDir, 0o755); err != nil {
		return 0, err
	}
	zipPath := filepath.Join(deliveryDir, "Memoria.zip")
	outFile, err := os.Create(zipPath)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(outFile)

	writeEntries := func() error {
		for _, html := range buildHTMLFiles[:2] {
			if err := addFileToZip(zw, filepath.Join(buildDir, html), html); err != nil {
				return err
			}
		}
		for _, rt := range runtimeFiles {
			if err := addFileToZip(zw, filepath.Join(repoRoot, rt), rt); err != nil {
				return err
			}
		}
		for _, html := range buildHTMLFiles[2:] {
			if err := addFileToZip(zw, filepath.Join(buildDir, html), html); err != nil {
				return err
			}
		}
		if err := addBytesToZip(zw, "START.md", []byte(startMD)); err != nil {
			return err
		}

		rootEntries, err := os.ReadDir(repoRoot)
		if err != nil {
			return err
		}
		for _, e := range rootEntries {
			info, err := e.Info()
			if err != nil {
				return err
			}
			act, err := policy.ClassifyBundleEntry(info.Mode().IsRegular(), strings.HasPrefix(e.Name(), "."), false)
			if err != nil {
				return err
			}
			if act == policy.BundleEntryActionBundleInclude {
				if err := addFileToZip(zw, filepath.Join(repoRoot, e.Name()), e.Name()); err != nil {
					return err
				}
			}
		}

		for _, folder := range bundleFolders {
			rootFolder := filepath.Join(repoRoot, folder)
			if _, err := os.Stat(rootFolder); os.IsNotExist(err) {
				continue
			}
			err := filepath.WalkDir(rootFolder, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				rel, err := filepath.Rel(repoRoot, path)
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				act, err := policy.ClassifyBundleEntry(info.Mode().IsRegular(), false, hasPycache(rel))
				if err != nil {
					return err
				}
				if act == policy.BundleEntryActionBundleInclude {
					return addFileToZip(zw, path, rel)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}

		tree := map[string]map[string]string{}
		rawTree, err := os.ReadFile(filepath.Join(buildDir, "scale", "build", "tree.json"))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(rawTree, &tree); err != nil {
			return err
		}
		keys := make([]string, 0, len(tree))
		for k := range tree {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			v := tree[key]["4096"]
			for _, name := range []string{"current", v + ".json"} {
				if err := addFileToZip(zw, filepath.Join(snapRoot, key, name), filepath.Join("memory", key, name)); err != nil {
					return err
				}
			}
		}
		return nil
	}

	writeErr := writeEntries()
	closeZipErr := zw.Close()
	closeFileErr := outFile.Close()
	if writeErr != nil {
		return 0, writeErr
	}
	if closeZipErr != nil {
		return 0, closeZipErr
	}
	if closeFileErr != nil {
		return 0, closeFileErr
	}
	return verifyZip(zipPath)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: bundle <delivery-dir>")
		os.Exit(2)
	}
	n, err := buildBundle(".", os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "bundle: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Archive %d entries\n", n)
}
