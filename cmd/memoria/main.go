// Command memoria learns local outcomes, publishes checked contributions
// and reads frozen observations. It uses the native Fari bank implementation.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/WillBeebe/memoria/bank"
)

const usage = "memoria learn DIR GROUP\nmemoria publish DIR GROUP initial|SHA256\nmemoria predict DIR GROUP HISTORY [SHA256] [--decimals auto|0..5]"

// Each request fits in a few hundred bytes. Bound per-record memory even
// while streaming a large publication.
const maxPacket = 4096

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return
	}
	answer, err := run(args, os.Stdin)
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(answer)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader) (any, error) {
	if len(args) < 3 || args[1] == "" || args[2] == "" {
		return nil, errors.New(usage)
	}
	op, dir, room, params := args[0], args[1], args[2], args[3:]
	switch {
	case op == "learn" && len(params) == 0:
		raw, err := io.ReadAll(io.LimitReader(in, maxPacket+1))
		if err != nil {
			return nil, err
		}
		if len(raw) > maxPacket {
			return nil, errors.New("memoria: oversized learning request")
		}
		return bank.LearnJSON(room, raw)
	case op == "publish" && len(params) == 1 && params[0] != "":
		return publish(dir, room, params[0], in)
	case op == "predict":
		return predict(dir, room, params)
	}
	return nil, errors.New(usage)
}

type publication struct {
	Group   string `json:"group"`
	Version string `json:"version"`
	Writers int    `json:"writers"`
}

func open(dir, room, version string) (*bank.Reader, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return bank.Open(root.FS(), room, version)
}

func publish(dir, room, base string, in io.Reader) (publication, error) {
	if base == "initial" {
		base = ""
	}
	packets := bank.NewCollection(room)
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, maxPacket+2), maxPacket+2)
	line := 0
	for scanner.Scan() {
		line++
		raw := scanner.Bytes()
		if len(raw) > maxPacket || len(bytes.TrimSpace(raw)) == 0 {
			return publication{}, fmt.Errorf("memoria: invalid packet size on line %d", line)
		}
		var p bank.Contribution
		if err := json.Unmarshal(raw, &p); err != nil {
			return publication{}, fmt.Errorf("memoria: invalid contribution on line %d", line)
		}
		if err := packets.Add(p); err != nil {
			return publication{}, fmt.Errorf("line %d: %w", line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return publication{}, err
	}
	version, err := packets.Publish(dir, base)
	if err != nil {
		return publication{}, err
	}
	r, err := open(dir, room, version)
	if err != nil {
		return publication{}, err
	}
	return publication{room, version, r.Writers()}, nil
}

type response struct {
	bank.Forecast
	Decimals *int    `json:"decimals"`
	Prompt   *string `json:"prompt"`
	Advice   string  `json:"advice"`
}

func predict(dir, room string, args []string) (response, error) {
	digits := 0
	if n := len(args); n >= 2 && args[n-2] == "--decimals" {
		value := args[n-1]
		switch {
		case value == "auto":
			digits = bank.Auto
		case len(value) == 1 && value[0] >= '0' && value[0] <= '5':
			digits = int(value[0] - '0')
		default:
			return response{}, errors.New("memoria: expected --decimals auto or 0 to 5")
		}
		args = args[:n-2]
	}
	if len(args) < 1 || len(args) > 2 {
		return response{}, errors.New(usage)
	}
	a, b, err := bank.Context(args[0])
	if err != nil {
		return response{}, err
	}
	var version string
	if len(args) == 2 {
		version = args[1]
	} else {
		version, err = bank.Current(dir, room)
		if err != nil {
			return response{}, err
		}
	}
	r, err := open(dir, room, version)
	if err != nil {
		return response{}, err
	}
	f, err := r.Query(a, b)
	if err != nil {
		return response{}, err
	}
	prompt, places, err := bank.Prompt(args[0], f.Counts, digits)
	if err != nil {
		return response{}, err
	}
	advice := "No unique historical favorite."
	if f.Prediction != nil {
		advice = "The learned Fari forecast for this pattern is " + *f.Prediction + "."
	}
	return response{f, places, prompt, advice}, nil
}
