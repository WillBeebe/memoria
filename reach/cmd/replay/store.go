package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"os"

	"github.com/WillBeebe/memoria/reach"
)

// Only the generator and the independent scorer see traversal order.
func ring(n int, offset uint64) []reach.Record {
	rng := rand.New(rand.NewPCG(1+offset, 2+offset))
	records := make([]reach.Record, n)
	used := make(map[uint64]bool, n)
	for i := range records {
		key := rng.Uint64()
		for used[key] {
			key = rng.Uint64()
		}
		used[key] = true
		records[i] = reach.Record{Key: key, Digit: uint8(rng.IntN(10))}
	}
	for i := range records {
		records[i].Next = records[(i+1)%n].Key
	}
	return records
}

// Store shuffled records as 17-byte rows. Both index configurations reopen
// the same snapshot. No path positions are persisted.
func persist(path string, records []reach.Record, offset uint64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, i := range rand.New(rand.NewPCG(3+offset, 4+offset)).Perm(len(records)) {
		r := records[i]
		var b [17]byte
		binary.LittleEndian.PutUint64(b[:8], r.Key)
		binary.LittleEndian.PutUint64(b[8:16], r.Next)
		b[16] = r.Digit
		if _, err := w.Write(b[:]); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type directory [reach.Shards][][]reach.Record

func (d *directory) bucket(key uint64) *[]reach.Record {
	owner := d[key%reach.Shards]
	return &owner[(key/reach.Shards)%uint64(len(owner))]
}

func (d *directory) Candidate(key uint64, rank int) (reach.Record, bool) {
	rows := *d.bucket(key)
	if rank < 0 || rank >= len(rows) {
		return reach.Record{}, false
	}
	return rows[rank], true
}

func reopen(path string, buckets, n int) (*directory, error) {
	if buckets < reach.Shards || buckets%reach.Shards != 0 {
		return nil, fmt.Errorf("invalid bucket count %d", buckets)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	reader := bufio.NewReader(f)
	var d directory
	for i := range d {
		d[i] = make([][]reach.Record, buckets/reach.Shards)
	}
	for range n {
		var b [17]byte
		if _, err := io.ReadFull(reader, b[:]); err != nil {
			return nil, err
		}
		r := reach.Record{Key: binary.LittleEndian.Uint64(b[:8]), Next: binary.LittleEndian.Uint64(b[8:16]), Digit: b[16]}
		rows := d.bucket(r.Key)
		*rows = append(*rows, r)
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		return nil, fmt.Errorf("unexpected snapshot tail or read error: %v", err)
	}
	return &d, nil
}
