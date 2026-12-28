// Command collect starts five processes with disjoint input streams.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/WillBeebe/memoria/cogito/books"
	"github.com/WillBeebe/memoria/cogito/books/connect/shelf"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func collect(id int, dir string, l *books.Library) (s shelf.Shard, err error) {
	binary, err := os.Executable()
	if err != nil {
		return s, err
	}
	out, err := os.OpenFile(filepath.Join(dir, shelf.Name(id)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return s, err
	}
	defer out.Close()
	c := exec.Command(binary, "-writer", strconv.Itoa(id))
	var result bytes.Buffer
	c.Dir, c.Stdout, c.Stderr = dir, out, &result
	in, err := c.StdinPipe()
	if err != nil {
		return s, err
	}
	if err = c.Start(); err != nil {
		return s, err
	}
	send := shelf.Stream(in, l, id)
	in.Close()
	if err = c.Wait(); err != nil {
		return s, fmt.Errorf("worker %d: %v %s", id, err, result.String())
	}
	if send != nil {
		return s, send
	}
	err = json.Unmarshal(result.Bytes(), &s)
	return s, err
}

func main() {
	writer := flag.Int("writer", -1, "internal writer ID")
	src := flag.String("library", "", "pinned book directory")
	dir := flag.String("out", "", "new partition directory")
	flag.Parse()
	if *writer >= 0 {
		s, err := shelf.Collect(os.Stdin, os.Stdout, *writer)
		check(err)
		check(json.NewEncoder(os.Stderr).Encode(s))
		return
	}
	l, err := books.Open(*src, shelf.Pin)
	check(err)
	defer l.Close()
	check(os.Mkdir(*dir, 0700))
	var group sync.WaitGroup
	m := shelf.Manifest{Archive: shelf.Pin}
	var failures [shelf.Writers]error
	for i := range shelf.Writers {
		group.Go(func() { m.Shards[i], failures[i] = collect(i, *dir, l) })
	}
	group.Wait()
	for _, err := range failures {
		check(err)
	}
	_, err = shelf.Load(*dir, m, len(l.Books))
	check(err)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	check(enc.Encode(m))
}
