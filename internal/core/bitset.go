package core

import (
	"fmt"
	"math/bits"
	"slices"

	"azaleajs/internal/buf"
)

// BitSet is Java's BitSet: bits in 64-bit words, bit i in word i/64. Its
// length is always a multiple of 64.
type BitSet struct{ words []uint64 }

func NewBitSet(numBits int) BitSet { return BitSet{words: make([]uint64, (numBits+63)/64)} }

func BitSetFromWords(words []uint64) BitSet { return BitSet{words: words} }

// BitSetFromBytes is BitSet.valueOf(byte[]): little-endian bytes.
func BitSetFromBytes(data []byte) BitSet {
	words := make([]uint64, (len(data)+7)/8)
	for i, b := range data {
		words[i/8] |= uint64(b) << (i % 8 * 8)
	}
	return BitSet{words: words}
}

func (s BitSet) Words() []uint64 { return s.words }

func (s BitSet) Len() int { return len(s.words) * 64 }

func (s BitSet) IsEmpty() bool { return s.Len() == 0 }

// Index is the bit at i; it panics past the end.
func (s BitSet) Index(i int) bool {
	v, ok := s.Get(i)
	if !ok {
		panic(fmt.Sprintf("index out of bounds: the len is %d but the index is %d", s.Len(), i))
	}
	return v
}

// Get is the bit at i, and false for ok past the end.
func (s BitSet) Get(i int) (value, ok bool) {
	if i < 0 || i/64 >= len(s.words) {
		return false, false
	}
	return s.words[i/64]&(1<<(i%64)) != 0, true
}

// Set sets the bit at i; it panics past the end.
func (s BitSet) Set(i int) { s.words[i/64] |= 1 << (i % 64) }

// Clear zeroes the bits from start up to but not including end, as
// BitSet.clear(from, to) does.
func (s BitSet) Clear(start, end int) {
	if start > end {
		panic(fmt.Sprintf("Range ends before it starts; %d must be less than or equal to %d", start, end))
	}
	if start == end {
		return
	}
	startWord := start >> 6
	if startWord >= len(s.words) {
		return
	}
	endWord := (end - 1) >> 6
	if endWord >= len(s.words) {
		end = s.Len()
		endWord = len(s.words) - 1
	}
	firstMask := ^uint64(0) << (start & 63)
	lastMask := ^uint64(0) >> ((64 - end%64) & 63)
	if startWord == endWord {
		s.words[startWord] &^= firstMask & lastMask
		return
	}
	s.words[startWord] &^= firstMask
	for i := startWord + 1; i < endWord; i++ {
		s.words[i] = 0
	}
	s.words[endWord] &^= lastMask
}

// NextClearBit is the first unset bit at or after from.
func (s BitSet) NextClearBit(from int) int {
	u := from >> 6
	if u >= len(s.words) {
		return from
	}
	word := ^s.words[u] & (^uint64(0) << (from & 63))
	for {
		if word != 0 {
			return u*64 + bits.TrailingZeros64(word)
		}
		u++
		if u == len(s.words) {
			return len(s.words) * 64
		}
		word = ^s.words[u]
	}
}

// Ones is the indices of the set bits.
func (s BitSet) Ones() []int {
	var out []int
	for w, word := range s.words {
		for word != 0 {
			out = append(out, w*64+bits.TrailingZeros64(word))
			word &= word - 1
		}
	}
	return out
}

func (s BitSet) Clone() BitSet { return BitSet{words: append([]uint64(nil), s.words...)} }

func (s BitSet) Equal(o BitSet) bool { return slices.Equal(s.words, o.words) }

func ReadBitSet(r *buf.Reader) BitSet {
	return BitSet{words: buf.List(r, func(r *buf.Reader) uint64 { return r.U64() })}
}

func WriteBitSet(w *buf.Writer, s BitSet) {
	buf.WriteList(w, s.words, func(w *buf.Writer, v uint64) { w.U64(v) })
}

// FixedBitSet is a bit set of a fixed number of bits written as its
// ceil(n/8) bytes, bit i in byte i/8 at position i%8.
type FixedBitSet struct {
	n    int
	data []byte
}

func NewFixedBitSet(n int) FixedBitSet { return FixedBitSet{n: n, data: make([]byte, (n+7)/8)} }

func (s FixedBitSet) BitLen() int { return s.n }

func (s FixedBitSet) ByteLen() int { return len(s.data) }

func (s FixedBitSet) Bytes() []byte { return s.data }

func (s FixedBitSet) Index(i int) bool { return s.data[i/8]&(1<<(i%8)) != 0 }

// Set sets bit i; it panics when i is not below the set's size.
func (s FixedBitSet) Set(i int) {
	if i < 0 || i >= s.n {
		panic("Out of bounds write to FixedBitSet!")
	}
	s.data[i/8] |= 1 << (i % 8)
}

func (s FixedBitSet) Unset(i int) { s.data[i/8] &^= 1 << (i % 8) }

func (s FixedBitSet) SetTo(i int, value bool) {
	if value {
		s.Set(i)
	} else {
		s.Unset(i)
	}
}

func (s FixedBitSet) Equal(o FixedBitSet) bool {
	return s.n == o.n && string(s.data) == string(o.data)
}

func ReadFixedBitSet(r *buf.Reader, n int) FixedBitSet {
	s := NewFixedBitSet(n)
	copy(s.data, r.Bytes(len(s.data)))
	return s
}

func WriteFixedBitSet(w *buf.Writer, s FixedBitSet) { w.Raw(s.data) }

// ReadFixedBitSetVar reads a 32-bit FixedBitSet written as a VarInt, its
// bytes the big-endian bytes of the value, as azalea's #[var]
// FixedBitSet<32>.
func ReadFixedBitSetVar(r *buf.Reader) FixedBitSet {
	v := r.VarU32()
	return FixedBitSet{n: 32, data: []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}}
}

func WriteFixedBitSetVar(w *buf.Writer, s FixedBitSet) {
	if len(s.data) != 4 {
		w.Failf("only a 32-bit FixedBitSet has a VarInt form, not %d bits", s.n)
		return
	}
	w.VarU32(uint32(s.data[0])<<24 | uint32(s.data[1])<<16 | uint32(s.data[2])<<8 | uint32(s.data[3]))
}
