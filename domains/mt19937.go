package domains

import (
	"math"
	"math/bits"
)

// pyRandom reproduces CPython 3's random.Random (MT19937) exactly for
// positive 32-bit integer seeds so bootstrap and permutation intervals match
// archived JSON results byte-for-byte.
type pyRandom struct {
	mt    [624]uint32
	index int
}

func newPyRandom(seed uint32) *pyRandom {
	r := &pyRandom{}
	r.initByArray([]uint32{seed})
	return r
}

func (r *pyRandom) initGenrand(s uint32) {
	r.mt[0] = s
	for i := 1; i < 624; i++ {
		r.mt[i] = 1812433253*(r.mt[i-1]^(r.mt[i-1]>>30)) + uint32(i)
	}
	r.index = 624
}

func (r *pyRandom) initByArray(initKey []uint32) {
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

func (r *pyRandom) uint32() uint32 {
	const (
		n         = 624
		m         = 397
		matrixA   = uint32(0x9908b0df)
		upperMask = uint32(0x80000000)
		lowerMask = uint32(0x7fffffff)
	)
	if r.index >= n {
		for kk := 0; kk < n-m; kk++ {
			y := (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+m] ^ (y >> 1) ^ (-(y & 1) & matrixA)
		}
		for kk := n - m; kk < n-1; kk++ {
			y := (r.mt[kk] & upperMask) | (r.mt[kk+1] & lowerMask)
			r.mt[kk] = r.mt[kk+(m-n)] ^ (y >> 1) ^ (-(y & 1) & matrixA)
		}
		y := (r.mt[n-1] & upperMask) | (r.mt[0] & lowerMask)
		r.mt[n-1] = r.mt[m-1] ^ (y >> 1) ^ (-(y & 1) & matrixA)
		r.index = 0
	}
	y := r.mt[r.index]
	r.index++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

// Float64 matches CPython genrand_res53 (53-bit resolution in [0, 1)).
func (r *pyRandom) Float64() float64 {
	a := r.uint32() >> 5
	b := r.uint32() >> 6
	return (float64(a)*67108864.0 + float64(b)) * (1.0 / 9007199254740992.0)
}

// getRandBits matches CPython random.Random.getrandbits(k) for 0 < k <= 32.
func (r *pyRandom) getRandBits(k int) uint32 {
	return r.uint32() >> uint(32-k)
}

// randBelow matches CPython _randbelow_with_getrandbits(n) for 0 < n <= 2^31.
func (r *pyRandom) randBelow(n int) int {
	k := bits.Len(uint(n))
	for {
		v := int(r.getRandBits(k))
		if v < n {
			return v
		}
	}
}

// ChoiceInt matches CPython random.Random.choice(seq).
func (r *pyRandom) ChoiceInt(seq []int) int {
	return seq[r.randBelow(len(seq))]
}

// ChoicesSumInt matches CPython sum(random.Random.choices(pop, k=k)).
func (r *pyRandom) ChoicesSumInt(pop []int, k int) int {
	n := float64(len(pop))
	sum := 0
	for i := 0; i < k; i++ {
		idx := int(math.Floor(r.Float64() * n))
		sum += pop[idx]
	}
	return sum
}
