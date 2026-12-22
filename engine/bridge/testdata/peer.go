// Command memoria-peer is the Memoria side of one local Nectere call.
// It is built separately so the core engine never imports a host runtime.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"time"

	"github.com/WillBeebe/memoria/engine"
	"github.com/WillBeebe/memoria/engine/adaptive"
	"github.com/WillBeebe/memoria/engine/catalog"
	"github.com/WillBeebe/memoria/engine/recall"
	"github.com/WillBeebe/nectere/v2/cogitamus/memread"
)

type reader interface {
	Inventory() ([]catalog.Group, uint64)
	Search(string, []string, int) ([]catalog.Note, error)
}

func serve(ctx context.Context, scope string, f io.Reader) error {
	const maxSnapshot = 32 << 20
	limited := &io.LimitedReader{R: f, N: maxSnapshot + 1}
	state, err := engine.Load(limited)
	if err != nil || limited.N == 0 {
		return errors.New("invalid snapshot")
	}
	v, err := state.View(scope)
	if err != nil {
		return err
	}
	var r reader
	r, err = recall.Open(v, scope)
	if errors.Is(err, catalog.ErrCatalog) {
		r, err = adaptive.Open(v, scope)
	}
	if err != nil {
		return err
	}
	groups, version := r.Inventory()
	grant := memread.Grant{Scope: scope, Version: version}
	for _, room := range groups {
		grant.Rooms = append(grant.Rooms, memread.Room{Name: room.Name, IDs: room.IDs})
	}
	return memread.Answer(ctx, os.Stdin, os.Stdout, grant, func(q memread.Request) ([]memread.Hit, error) {
		notes, err := r.Search(q.Question, q.IDs, q.Limit)
		if err != nil {
			return nil, err
		}
		hits := make([]memread.Hit, len(notes))
		for i, n := range notes {
			hits[i] = memread.Hit{ID: n.ID, Text: n.Text}
		}
		return hits, nil
	})
}

func main() {
	path := flag.String("snapshot", "", "authorized snapshot")
	scope := flag.String("scope", "", "authorized catalog")
	flag.Parse()
	if flag.NArg() != 0 || !memread.ValidScope(*scope) {
		os.Exit(2)
	}
	f, err := os.Open(*path)
	if err != nil {
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	err = serve(ctx, *scope, f)
	cancel()
	f.Close()
	if err != nil {
		os.Exit(1)
	}
}
