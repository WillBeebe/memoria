// Package site renders the Memoria subpage from verified snapshots and scores.
package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/WillBeebe/memoria/site/internal/policy"
	"github.com/WillBeebe/memoria/site/internal/precisionoptions"
	"github.com/WillBeebe/memoria/site/internal/precisiontable"
)

var (
	rateRe        = regexp.MustCompile(`[0-9.]+%`)
	placeholderRe = regexp.MustCompile(`@[a-z]+@`)
	baseHrefRe    = regexp.MustCompile(`<base href="([^"]+)">`)
)

type precisionRow struct {
	MeanTokens any `json:"meanTokens"`
	Correct    int `json:"correct"`
	Padding    struct {
		Correct int `json:"correct"`
	} `json:"padding"`
}

type precisionModel struct {
	Rows []precisionRow `json:"rows"`
}

type scaleScore struct {
	Fari4096 struct {
		Natural int `json:"natural"`
	} `json:"fari4096"`
	Qwen4096 struct {
		Natural int `json:"natural"`
	} `json:"qwen4096"`
}

type predictSample struct {
	Counts     []int   `json:"counts"`
	Prediction string  `json:"prediction"`
	Prompt     string  `json:"prompt"`
	Evidence   float64 `json:"evidence"`
}

func formatWithCommas(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatMeanTokens(v any) string {
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	default:
		return fmt.Sprintf("%v", v)
	}
}

func resolveURL(base, ref string) (string, error) {
	bu, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	ru, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	return bu.ResolveReference(ru).String(), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// PredictFunc invokes share.cjs predict for decimal width d and returns its parsed JSON sample.
type PredictFunc func(root, snapshotRoot string, d int) (predictSample, error)

// DefaultPredict shells out to node share.cjs predict.
func DefaultPredict(repoRoot, snapshotRoot string, d int) (predictSample, error) {
	nodeBin := os.Getenv("NODE")
	if nodeBin == "" {
		nodeBin = "node"
	}
	cmd := exec.Command(nodeBin, "share.cjs", "predict", snapshotRoot, "second00", "CABBAC", "--decimals", strconv.Itoa(d))
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return predictSample{}, err
	}
	var sample predictSample
	if err := json.Unmarshal(out, &sample); err != nil {
		return predictSample{}, err
	}
	return sample, nil
}

// Build renders the landing page, validates its forecast and publishes the static assets and replay.
func Build(repoRoot string, predict PredictFunc, stdout io.Writer) error {
	if predict == nil {
		predict = DefaultPredict
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	outDir := filepath.Join(repoRoot, "build", "site")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	summary := map[string]precisionModel{}
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "build", "precision", "summary.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &summary); err != nil {
		return err
	}

	var scale scaleScore
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "build", "scale", "build", "score.json")); err != nil {
		return err
	} else if err := json.Unmarshal(raw, &scale); err != nil {
		return err
	}

	rootBytes, err := os.ReadFile(filepath.Join(repoRoot, "build", "extended-root"))
	if err != nil {
		return err
	}
	snapshotRoot := strings.TrimSpace(string(rootBytes))

	tplBytes, err := os.ReadFile(filepath.Join(repoRoot, "site", "index.html"))
	if err != nil {
		return err
	}
	template := string(tplBytes)

	var widths, cards []string
	var optRows []precisionoptions.PrecisionOption
	var sweepRows []precisiontable.SweepRow
	symbols := [3]byte{'A', 'B', 'C'}
	for d := 0; d < 6; d++ {
		sample, err := predict(repoRoot, snapshotRoot, d)
		if err != nil {
			return err
		}
		rates := rateRe.FindAllString(sample.Prompt, -1)
		countsMatch := false
		if len(sample.Counts) == 3 && sample.Counts[0] >= 0 && sample.Counts[1] >= 0 && sample.Counts[2] >= 0 {
			countsMatch, err = policy.EvaluateSampleCounts(uint64(len(sample.Counts)), uint64(sample.Counts[0]), uint64(sample.Counts[1]), uint64(sample.Counts[2]))
			if err != nil {
				countsMatch = false
			}
		}
		sv, err := policy.EvaluateSamplePrediction(countsMatch, sample.Prediction == "A", len(rates) == 3)
		if err != nil {
			return err
		}
		if sv.Tag() == policy.SiteVerdictTagSiteFail {
			reason, _ := sv.SiteFailReason()
			return errors.New("site sample check failed: " + reason.String())
		}

		isDef, err := policy.IsDefaultDecimalPlace(uint64(d))
		if err != nil {
			return err
		}
		checked := ""
		if isDef {
			checked = " checked"
		}
		decStr := strconv.Itoa(d)
		forID := "p" + decStr
		widths = append(widths, fmt.Sprintf(`<input id="%s" name="places" type="radio"%s>`, forID, checked))
		optRow, err := precisionoptions.NewPrecisionOption(forID, decStr)
		if err != nil {
			return err
		}
		optRows = append(optRows, optRow)

		var contents strings.Builder
		for i, sym := range symbols {
			n := sample.Counts[i]
			fmt.Fprintf(&contents, `<b>%c</b><span>%s</span><i data-pct="%.3f"></i><strong>%s</strong>`,
				sym, formatWithCommas(n), 100.0*float64(n)/sample.Evidence, rates[i])
		}
		cards = append(cards, fmt.Sprintf(`<div class="rates d%d">%s</div>`, d, contents.String()))

		small := summary["8b-bf16"].Rows[d]
		large := summary["14b-bf16"].Rows[d]
		sweepRow, err := precisiontable.NewSweepRow(
			decStr,
			formatMeanTokens(small.MeanTokens),
			strconv.Itoa(small.Correct),
			strconv.Itoa(small.Padding.Correct),
			strconv.Itoa(large.Correct),
			strconv.Itoa(large.Padding.Correct),
		)
		if err != nil {
			return err
		}
		sweepRows = append(sweepRows, sweepRow)
	}

	optModel, err := precisionoptions.NewOptionsModel(optRows)
	if err != nil {
		return err
	}
	optFrame, err := precisionoptions.Render(optModel)
	if err != nil {
		return err
	}
	sweepModel, err := precisiontable.NewSweepModel(sweepRows)
	if err != nil {
		return err
	}
	sweepFrame, err := precisiontable.Render(sweepModel)
	if err != nil {
		return err
	}

	replacements := map[string]string{
		"@inputs@":     strings.Join(widths, "\n"),
		"@options@":    optFrame.HTML,
		"@cards@":      strings.Join(cards, "\n"),
		"@sweeptable@": sweepFrame.HTML,
	}
	for placeholder, val := range replacements {
		template = strings.ReplaceAll(template, placeholder, val)
	}

	scaleOK := false
	if scale.Fari4096.Natural >= 0 && scale.Qwen4096.Natural >= 0 {
		scaleOK, err = policy.EvaluateScaleScores(uint64(scale.Fari4096.Natural), uint64(scale.Qwen4096.Natural))
		if err != nil {
			scaleOK = false
		}
	}
	noPlaceholders := !placeholderRe.MatchString(template)
	assetsPresent := strings.Contains(template, "./replay.html") &&
		strings.Contains(template, "./engineering.html") &&
		strings.Contains(template, "./fonts.css") &&
		strings.Contains(template, "./tokens.css") &&
		strings.Contains(template, "./shell.css") &&
		strings.Contains(template, "./identity.css") &&
		strings.Contains(template, "./style.css") &&
		strings.Contains(template, "./ecosystem.js") &&
		strings.Contains(template, "./identity.js") &&
		strings.Contains(template, "./site.js")

	baseMatch := baseHrefRe.FindStringSubmatch(template)
	baseURLsOK := len(baseMatch) == 2
	if baseURLsOK {
		baseHref := baseMatch[1]
		for _, entry := range []string{"https://fari.fyi/memoria", "https://fari.fyi/memoria/"} {
			step1, err := resolveURL(entry, baseHref)
			if err != nil {
				baseURLsOK = false
				break
			}
			for _, asset := range []string{"memoria.svg", "replay.html"} {
				got, err := resolveURL(step1, "./"+asset)
				if err != nil || got != "https://fari.fyi/memoria/"+asset {
					baseURLsOK = false
					break
				}
			}
		}
	}

	rv, err := policy.EvaluateRenderedSite(scaleOK, noPlaceholders, assetsPresent, baseURLsOK)
	if err != nil {
		return err
	}
	if rv.Tag() == policy.SiteVerdictTagSiteFail {
		reason, _ := rv.SiteFailReason()
		return errors.New("site render check failed: " + reason.String())
	}

	if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte(template), 0o644); err != nil {
		return err
	}
	for _, name := range []string{
		"engineering.html", "fonts.css", "tokens.css", "shell.css", "blueprint.css",
		"style.css", "ecosystem.js", "site.js",
		"identity.css", "identity.js", "favicon.svg", "favicon.png", "favicon.ico",
		"device-dark.svg", "device-light.svg",
	} {
		if err := copyFile(filepath.Join(repoRoot, "site", name), filepath.Join(outDir, name)); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(outDir, "fonts"), 0o755); err != nil {
		return err
	}
	for _, fontName := range []string{
		"newsreader-italic.woff2",
		"instrument-sans.woff2",
		"ibm-plex-mono-400.woff2",
		"ibm-plex-mono-500.woff2",
		"ibm-plex-mono-600.woff2",
		"newsreader-OFL.txt",
		"instrument-sans-OFL.txt",
		"ibm-plex-mono-OFL.txt",
	} {
		if err := copyFile(filepath.Join(repoRoot, "site", "fonts", fontName), filepath.Join(outDir, "fonts", fontName)); err != nil {
			return err
		}
	}
	if err := copyFile(filepath.Join(repoRoot, "assets", "memoria.svg"), filepath.Join(outDir, "memoria.svg")); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(repoRoot, "build", "Memory.html"), filepath.Join(outDir, "replay.html")); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Generated the Memoria site and replay.")
	return nil
}
