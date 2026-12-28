// Package shelf learns numeric passage addresses without any query vocabulary.
package shelf

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/WillBeebe/memoria/cogito/books"
)

const (
	Pin     = "68054c309eb7ad9746903e6f3ec9a9cb5036fac588222ae199a14fc4dbebb12b"
	Writers = 5
	MaxSize = 32 << 20
)

type Shard struct {
	ID        int    `json:"writer"`
	Books     int    `json:"books"`
	Locations int    `json:"locations"`
	Bytes     int64  `json:"bytes"`
	Pin       string `json:"pin"`
}

type Manifest struct {
	Archive string         `json:"archive"`
	Shards  [Writers]Shard `json:"shards"`
}

func Name(id int) string { return fmt.Sprintf("reader-%d.bin", id) }

func first(id int) int {
	if id == 0 {
		return Writers
	}
	return id
}

// Stream one verified partition as length-prefixed books. Children receive
// only their own input stream and no path to the library.
func Stream(w io.Writer, l *books.Library, owner int) error {
	if owner < 0 || owner >= Writers {
		return errors.New("invalid writer")
	}
	for id := first(owner); id <= len(l.Books); id += Writers {
		n := l.Books[id-1].Size
		if err := binary.Write(w, binary.LittleEndian, [2]uint32{uint32(id), uint32(n)}); err != nil {
			return err
		}
		for i := 0; i*books.PageSize < n; i++ {
			p, err := l.Page(id, i)
			if err != nil {
				return err
			}
			if _, err = w.Write(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func Number(word []byte) bool {
	for _, c := range word {
		if c >= '0' && c <= '9' {
			return true
		}
	}
	return false
}

// Collect writes a directory of absolute word indices in each book. Each
// entry within a book is a 32-bit word number in strictly increasing order.
func Collect(in io.Reader, out io.Writer, owner int) (Shard, error) {
	s := Shard{ID: owner}
	if owner < 0 || owner >= Writers {
		return s, errors.New("invalid writer")
	}
	h := sha256.New()
	dst := bufio.NewWriterSize(io.MultiWriter(out, h), 128*1024)
	var header [2]uint32
	for {
		err := binary.Read(in, binary.LittleEndian, &header)
		if err == io.EOF {
			break
		}
		if err != nil {
			return s, err
		}
		if header[1] == 0 || header[1] > MaxSize || int(header[0]) != first(owner)+Writers*s.Books {
			return s, errors.New("unexpected source or length")
		}
		raw := make([]byte, header[1])
		if _, err := io.ReadFull(in, raw); err != nil {
			return s, err
		}
		loc := []uint32{header[0], 0}
		i := uint32(0)
		for word := range bytes.FieldsSeq(raw) {
			if Number(word) {
				loc = append(loc, i)
			}
			i++
		}
		loc[1] = uint32(len(loc) - 2)
		if err := binary.Write(dst, binary.LittleEndian, loc); err != nil {
			return s, err
		}
		s.Locations += len(loc) - 2
		s.Bytes += int64(4 * len(loc))
		s.Books++
	}
	if s.Books == 0 {
		return s, errors.New("no books")
	}
	if err := dst.Flush(); err != nil {
		return s, err
	}
	s.Pin = hex.EncodeToString(h.Sum(nil))
	return s, nil
}

type Index [][]uint32

// Load waits for all receipts before exposing any address.
func Load(dir string, m Manifest, n int) (Index, error) {
	if m.Archive != Pin || n < Writers || n > 10000 {
		return nil, errors.New("wrong archive")
	}
	index := make(Index, n+1)
	for owner, s := range m.Shards {
		if owner != s.ID || s.Bytes < 8 || s.Bytes > 256<<20 || s.Bytes != int64(8*s.Books+4*s.Locations) {
			return nil, errors.New("invalid writer receipt")
		}
		file, err := os.Open(filepath.Join(dir, Name(owner)))
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(file, s.Bytes+1))
		file.Close()
		if err != nil || int64(len(raw)) != s.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != s.Pin {
			return nil, errors.New("changed shelf")
		}
		count := 0
		for id := first(owner); id <= n; id += Writers {
			if len(raw) < 8 || int(binary.LittleEndian.Uint32(raw)) != id {
				return nil, errors.New("misrouted book")
			}
			size := binary.LittleEndian.Uint32(raw[4:])
			raw = raw[8:]
			if size > MaxSize || int(size) > len(raw)/4 {
				return nil, errors.New("invalid positions")
			}
			loc := make([]uint32, size)
			for i := range loc {
				loc[i] = binary.LittleEndian.Uint32(raw)
				raw = raw[4:]
				if loc[i] >= MaxSize || i > 0 && loc[i] <= loc[i-1] {
					return nil, errors.New("bad order")
				}
			}
			index[id] = loc
			count++
		}
		if len(raw) != 0 || count != s.Books {
			return nil, errors.New("incomplete shelf")
		}
	}
	return index, nil
}
