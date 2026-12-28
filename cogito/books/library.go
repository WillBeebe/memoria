// Package books adds a lossless page store and a sparse quotation index to
// the Cogito experiments. The separate predict package uses native ABC rooms.
package books

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"path/filepath"
)

const (
	PageSize    = 4096
	maxManifest = 256 << 20
	maxRoutes   = 100_000_000
	version     = "shelves-v1"
)

type Book struct {
	Title   string
	URL     string
	Start   int64
	Size    int
	Digests []byte
}

type manifest struct {
	Version  string
	Books    []Book
	Routes   int
	IndexPin string
}

type Library struct {
	manifest
	pages *os.File
	index routes
}

func (l *Library) Close() error { return l.pages.Close() }

type Writer struct {
	*Library
	file   *os.File
	writer *bufio.Writer
	digest hash.Hash
	failed error
	dir    string
}

// Create requires a new directory. Checkpoints share append-only prefixes.
func Create(dir string) (*Writer, error) {
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	create := func(name string) (*os.File, error) {
		return os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	}
	pages, err := create("pages")
	if err != nil {
		return nil, err
	}
	f, err := create("anchors")
	if err != nil {
		pages.Close()
		return nil, err
	}
	h := sha256.New()
	l := &Library{manifest: manifest{Version: version}, pages: pages}
	l.index.init(0)
	return &Writer{Library: l, file: f, digest: h, writer: bufio.NewWriterSize(io.MultiWriter(f, h), 1<<20), dir: dir}, nil
}

func (w *Writer) Close() error {
	return errors.Join(w.writer.Flush(), w.file.Close(), w.Library.Close())
}

func (l *Library) Size() int64 {
	if len(l.Books) == 0 {
		return 0
	}
	b := l.Books[len(l.Books)-1]
	return b.Start + int64(b.Size)
}

func (w *Writer) Add(title, url string, text []byte) error {
	if w.failed != nil {
		return w.failed
	}
	if len(text) == 0 || len(text) > math.MaxInt32 || len(w.Books) >= math.MaxInt32 {
		return errors.New("unsupported book size or count")
	}
	b := Book{Title: title, URL: url, Start: w.Size(), Size: len(text)}
	for off := 0; off < len(text); off += PageSize {
		sum := sha256.Sum256(text[off:min(off+PageSize, len(text))])
		b.Digests = append(b.Digests, sum[:]...)
	}
	if _, err := w.pages.Write(text); err != nil {
		w.failed = err
		return err
	}
	w.Books = append(w.Books, b)
	var raw [16]byte
	for i, s := range spans(text) {
		if i%stride != 0 {
			continue
		}
		if w.Routes >= maxRoutes {
			w.failed = errors.New("book index exceeds route budget")
			return w.failed
		}
		key := fingerprint(text[s.start:s.end])
		id := uint32(len(w.Books))
		binary.LittleEndian.PutUint64(raw[:], key)
		binary.LittleEndian.PutUint32(raw[8:], id)
		binary.LittleEndian.PutUint32(raw[12:], uint32(s.start))
		if _, err := w.writer.Write(raw[:]); err != nil {
			w.failed = err
			return err
		}
		w.index.add(key, id, uint32(s.start))
		w.Routes++
	}
	return nil
}

func pin(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func (w *Writer) Freeze() (string, error) {
	if w.failed != nil {
		return "", w.failed
	}
	if err := errors.Join(w.writer.Flush(), w.file.Sync(), w.pages.Sync()); err != nil {
		return "", err
	}
	w.IndexPin = fmt.Sprintf("%x", w.digest.Sum(nil))
	raw, err := json.Marshal(w.manifest)
	if err != nil {
		return "", err
	}
	if len(raw) > maxManifest {
		return "", errors.New("manifest exceeds reader budget")
	}
	p := pin(raw)
	return p, os.WriteFile(filepath.Join(w.dir, p+".json"), raw, 0600)
}

// Open verifies the caller's pin, loads the route table and defers checking
// the source pages until requested. Later checkpoints may append to both files.
func Open(dir, p string) (*Library, error) {
	if len(p) != 64 || !filepath.IsLocal(p) || filepath.Base(p) != p {
		return nil, errors.New("invalid checkpoint pin")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(p + ".json")
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	f.Close()
	if err != nil || len(raw) > maxManifest || pin(raw) != p {
		return nil, errors.New("damaged book manifest")
	}
	l := &Library{}
	if json.Unmarshal(raw, &l.manifest) != nil || l.Version != version || l.Routes < 0 || l.Routes > maxRoutes {
		return nil, errors.New("invalid book manifest")
	}
	var off int64
	for _, b := range l.Books {
		if b.Start != off || b.Size < 1 || b.Size > math.MaxInt32 || len(b.Digests) != 32*((b.Size-1)/PageSize+1) {
			return nil, errors.New("invalid page directory")
		}
		off += int64(b.Size)
	}
	data, err := root.Open("anchors")
	if err != nil {
		return nil, err
	}
	defer data.Close()
	h := sha256.New()
	src := bufio.NewReaderSize(io.TeeReader(io.LimitReader(data, int64(l.Routes)*16), h), 1<<20)
	l.index.init(l.Routes)
	var a [16]byte
	for range l.Routes {
		if _, err = io.ReadFull(src, a[:]); err != nil {
			return nil, err
		}
		id, pos := binary.LittleEndian.Uint32(a[8:]), binary.LittleEndian.Uint32(a[12:])
		if id == 0 || uint64(id) > uint64(len(l.Books)) || int64(pos) >= int64(l.Books[id-1].Size) {
			return nil, errors.New("invalid phrase pointer")
		}
		l.index.add(binary.LittleEndian.Uint64(a[:]), id, pos)
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != l.IndexPin {
		return nil, errors.New("damaged quotation index")
	}
	l.pages, err = root.Open("pages")
	if err != nil {
		return nil, err
	}
	info, err := l.pages.Stat()
	if err != nil || info.Size() < off {
		l.Close()
		return nil, errors.New("truncated book archive")
	}
	return l, nil
}

// Page uses one-based book IDs and zero-based page numbers. No scan of the
// library is needed after Open. Every successful call verifies its page.
func (l *Library) Page(id, page int) ([]byte, error) {
	if id < 1 || id > len(l.Books) {
		return nil, errors.New("unknown book")
	}
	b := l.Books[id-1]
	if page < 0 || page >= len(b.Digests)/32 {
		return nil, errors.New("unknown page")
	}
	pos := page * PageSize
	buf := make([]byte, min(PageSize, b.Size-pos))
	if _, err := l.pages.ReadAt(buf, b.Start+int64(pos)); err != nil {
		return nil, err
	}
	h := sha256.Sum256(buf)
	if !bytes.Equal(h[:], b.Digests[page*32:(page+1)*32]) {
		return nil, errors.New("damaged book page")
	}
	return buf, nil
}
