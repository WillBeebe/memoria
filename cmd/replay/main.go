// Command replay reproduces the original Memoria pilot, confirmation and scale
// studies offline, using the frozen model responses and fresh private banks.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
)

func verify(files fs.FS, name string, v any, pretty bool) error {
	return verifyJSON(files, "results/"+name, v, pretty)
}

func verifyJSON(files fs.FS, name string, v any, pretty bool) error {
	want, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}
	var got []byte
	if pretty {
		got, err = json.MarshalIndent(v, "", "  ")
	} else {
		got, err = json.Marshal(v)
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(append(got, '\n'), want) {
		return fmt.Errorf("%s differs from the reconstructed record", name)
	}
	return nil
}

// The two earlier logit digests are checked in their score records. Pin the
// scale stream separately because its original report only hashed the inputs.
const scaleDigest = "c6d31bc77ddb3ddfe661ba3a7ef7bce3ab82f4f73f31e98bdd1bae6b92dc8412"

func run(files fs.FS, fari io.Writer) error {
	dir, err := os.MkdirTemp("", "memoria-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, s := range []study{pilot, confirm} {
		p, err := simulate(dir, s)
		if err != nil {
			return err
		}
		manifest, err := p.manifest()
		if err != nil {
			return err
		}
		if err := verify(files, s.name+"/manifest.json", json.RawMessage(manifest), true); err != nil {
			return err
		}
		jobs, large, err := p.promptKeys()
		if err != nil {
			return err
		}
		buf, err := fs.ReadFile(files, "results/"+s.name+"/logits.jsonl")
		if err != nil {
			return err
		}
		out, err := decodeLogits(buf, jobs)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		scores, checks, pairs := p.score(out, digest(manifest), digest(buf))
		if err := verify(files, s.name+"/score.json", scores, true); err != nil {
			return err
		}
		if err := verify(files, s.name+"/checks.json", checks, true); err != nil {
			return err
		}
		if err := verify(files, s.name+"/pairs.json", pairs, false); err != nil {
			return err
		}
		if s.name == "pilot" {
			continue
		}

		if err := verify(files, "scale/tree.json", p.tree, false); err != nil {
			return err
		}
		data, err := fs.ReadFile(files, "results/scale/logits.jsonl")
		if err != nil {
			return err
		}
		if digest(data) != scaleDigest {
			return errors.New("scale logits changed")
		}
		big, err := decodeLogits(data, large)
		if err != nil {
			return fmt.Errorf("scale: %w", err)
		}
		report, err := p.scale(big)
		if err != nil {
			return err
		}
		if err := verify(files, "scale/score.json", report, true); err != nil {
			return err
		}
		if fari != nil {
			return p.writeFari(files, fari, out, big)
		}
	}
	return nil
}

func (p *panel) writeFari(files fs.FS, dst io.Writer, out, large outputs) error {
	top, err := fs.ReadFile(files, "replay.fari")
	if err != nil {
		return err
	}
	view, err := fs.ReadFile(files, "view.fari")
	if err != nil {
		return err
	}
	var b bytes.Buffer
	b.Write(top)
	b.WriteString("\nfn start()\n")
	for j, n := range sizes {
		fmt.Fprintf(&b, "    set sizes(%d) = %d\n", j, n)
	}
	for i, x := range p.rows {
		fmt.Fprintf(&b, "    call record(%d, %d, %d, %d, %d, %d, %d, %d, %d, %d)\n",
			i, x.history, x.room, p.answers[i].Natural, best(out[x.plain]), best(out[x.raw]),
			best(out[x.rates]), best(out[x.advice]), best(out[p.rows[i^1].rates]), best(large[x.large]))
		for j, f := range x.evidence {
			c := f.Counts
			fmt.Fprintf(&b, "    call sample(%d, %d, %d, %d, %d)\n", i, j, c[0], c[1], c[2])
		}
	}
	b.WriteString("end\n")
	b.Write(view)
	_, err = b.WriteTo(dst)
	return err
}

func main() {
	root := flag.String("root", ".", "Memoria checkout containing results and Fari sources")
	source := flag.Bool("fari", false, "print the verified replay as Fari source")
	phase := flag.String("audit", "", "verify build artifacts and score current logits (pilot, confirm or scale)")
	flag.Parse()
	if flag.NArg() != 0 || (*source && *phase != "") {
		flag.Usage()
		os.Exit(2)
	}
	if *phase != "" {
		if err := audit(*root, *phase); err != nil {
			fmt.Fprintln(os.Stderr, "replay:", err)
			os.Exit(1)
		}
		fmt.Printf("Verified %s snapshots, registries, prompts and matched scores.\n", *phase)
		return
	}
	var dst io.Writer
	if *source {
		dst = os.Stdout
	}
	if err := run(os.DirFS(*root), dst); err != nil {
		fmt.Fprintln(os.Stderr, "replay:", err)
		os.Exit(1)
	}
	if !*source {
		fmt.Println("Verified pilot, confirmation and scale. All 416 snapshots, paired checks and frozen scores match.")
	}
}
