package curiosity

import (
	"crypto/sha512"
	"encoding/binary"
	"math"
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

	// Convert big-endian bytes to little-endian uint32 slice (matching Python's int -> init_by_array).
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
