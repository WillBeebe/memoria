package budget

import (
	"bytes"
	"crypto/sha512"
	"encoding/binary"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// PyRandom implements CPython 3's MT19937 Random (seed version 2 + random + choices).
type PyRandom struct {
	mt    [624]uint32
	index int
}

func NewPyRandomInt(seed uint64) *PyRandom {
	var key []uint32
	if seed == 0 {
		key = []uint32{0}
	} else {
		for s := seed; s > 0; s >>= 32 {
			key = append(key, uint32(s&0xffffffff))
		}
	}
	r := &PyRandom{}
	r.initByArray(key)
	return r
}

func NewPyRandomString(seed string) *PyRandom {
	b := []byte(seed)
	h := sha512.Sum512(b)
	full := make([]byte, len(b)+len(h))
	copy(full, b)
	copy(full[len(b):], h[:])

	i := 0
	for i < len(full) && full[i] == 0 {
		i++
	}
	full = full[i:]
	if len(full) == 0 {
		return NewPyRandomInt(0)
	}
	words := (len(full) + 3) / 4
	key := make([]uint32, words)
	for w := 0; w < words; w++ {
		end := len(full) - w*4
		start := end - 4
		var buf [4]byte
		if start < 0 {
			copy(buf[4-end:], full[:end])
		} else {
			copy(buf[:], full[start:end])
		}
		key[w] = binary.BigEndian.Uint32(buf[:])
	}
	r := &PyRandom{}
	r.initByArray(key)
	return r
}

func (r *PyRandom) initGenrand(s uint32) {
	r.mt[0] = s
	for i := 1; i < 624; i++ {
		r.mt[i] = 1812433253*(r.mt[i-1]^(r.mt[i-1]>>30)) + uint32(i)
	}
	r.index = 624
}

func (r *PyRandom) initByArray(initKey []uint32) {
	r.initGenrand(19650218)
	i, j := 1, 0
	k := 624
	if len(initKey) > k {
		k = len(initKey)
	}
	for ; k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1664525)) + initKey[j] + uint32(j)
		i++
		j++
		if i >= 624 {
			r.mt[0] = r.mt[623]
			i = 1
		}
		if j >= len(initKey) {
			j = 0
		}
	}
	for k = 623; k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1566083941)) - uint32(i)
		i++
		if i >= 624 {
			r.mt[0] = r.mt[623]
			i = 1
		}
	}
	r.mt[0] = 0x80000000
}

func (r *PyRandom) genrandUint32() uint32 {
	const (
		n         = 624
		m         = 397
		matrixA   = uint32(0x9908b0df)
		upperMask = uint32(0x80000000)
		lowerMask = uint32(0x7fffffff)
	)
	var y uint32
	if r.index >= n {
		mag01 := [2]uint32{0, matrixA}
		var kk int
		for kk = 0; kk < n-m; kk++ {
			y = (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+m] ^ (y >> 1) ^ mag01[y&1]
		}
		for ; kk < n-1; kk++ {
			y = (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+(m-n)] ^ (y >> 1) ^ mag01[y&1]
		}
		y = (r.mt[n-1] & upperMask) | (r.mt[0] & lowerMask)
		r.mt[n-1] = r.mt[m-1] ^ (y >> 1) ^ mag01[y&1]
		r.index = 0
	}
	y = r.mt[r.index]
	r.index++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

func (r *PyRandom) Random() float64 {
	a := r.genrandUint32() >> 5
	b := r.genrandUint32() >> 6
	return (float64(a)*67108864.0 + float64(b)) * (1.0 / 9007199254740992.0)
}

func (r *PyRandom) ChoiceIndex(n int) int {
	return int(r.Random() * float64(n))
}

// BootstrapSamples generates count resamples of 256 indices matching
// [bytes(rng.choices(range(256), k=256)) for _ in range(count)].
func BootstrapSamples(seed string, count int) [][256]byte {
	rng := NewPyRandomString(seed)
	samples := make([][256]byte, count)
	for i := 0; i < count; i++ {
		for j := 0; j < 256; j++ {
			samples[i][j] = byte(rng.ChoiceIndex(256))
		}
	}
	return samples
}

// PyFloat formats a float64 identically to CPython json.dumps (preserving ".0" on whole floats).
type PyFloat float64

func (f PyFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if v == 0 {
		if math.Signbit(v) {
			return []byte("-0.0"), nil
		}
		return []byte("0.0"), nil
	}
	abs := math.Abs(v)
	if abs < 1e-4 || abs >= 1e16 {
		return []byte(strconv.FormatFloat(v, 'g', -1, 64)), nil
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

func PyRound(x float64, digits int) PyFloat {
	p := math.Pow10(digits)
	return PyFloat(math.RoundToEven(x*p) / p)
}

// PyMedian matches Python's statistics.median(ints): nil for empty, int for odd len, PyFloat for even len.
type PyMedian struct {
	Valid  bool
	IsInt  bool
	IntVal int
	FltVal PyFloat
}

func ComputePyMedian(xs []int) PyMedian {
	if len(xs) == 0 {
		return PyMedian{}
	}
	cp := append([]int(nil), xs...)
	sort.Ints(cp)
	n := len(cp)
	if n%2 == 1 {
		return PyMedian{Valid: true, IsInt: true, IntVal: cp[n/2]}
	}
	return PyMedian{Valid: true, IsInt: false, FltVal: PyFloat(float64(cp[n/2-1]+cp[n/2]) / 2.0)}
}

func (m PyMedian) MarshalJSON() ([]byte, error) {
	if !m.Valid {
		return []byte("null"), nil
	}
	if m.IsInt {
		return []byte(strconv.Itoa(m.IntVal)), nil
	}
	return m.FltVal.MarshalJSON()
}

// FSum implements Shewchuk's exact floating-point summation matching Python math.fsum.
func FSum(xs []float64) float64 {
	var partials []float64
	for _, x := range xs {
		i := 0
		for _, y := range partials {
			if math.Abs(x) < math.Abs(y) {
				x, y = y, x
			}
			hi := x + y
			lo := y - (hi - x)
			if lo != 0 {
				partials[i] = lo
				i++
			}
			x = hi
		}
		partials = append(partials[:i], x)
	}
	n := len(partials)
	if n == 0 {
		return 0
	}
	hi := partials[n-1]
	n--
	var lo float64
	for n > 0 {
		x := hi
		n--
		y := partials[n]
		hi = x + y
		yr := hi - x
		lo = y - yr
		if lo != 0 {
			break
		}
	}
	if n > 0 && ((lo < 0 && partials[n-1] < 0) || (lo > 0 && partials[n-1] > 0)) {
		y := lo * 2.0
		x := hi + y
		yr := x - hi
		if y == yr {
			hi = x
		}
	}
	return hi
}

// KV represents one key-value pair in an insertion-ordered JSON object.
type KV struct {
	Key string
	Val any
}

// OrderedObject marshals a slice of KV pairs in exact insertion order.
type OrderedObject []KV

func (o OrderedObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(kv.Key)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(kv.Val)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
