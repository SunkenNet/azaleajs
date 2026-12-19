package common

import (
	"azaleajs/internal/buf"
)

type BitSet struct {
	Data []uint8
}

func ReadBitSet(r *buf.Reader) BitSet {
	return BitSet{
		Data: buf.ByteList(r),
	}
}

func WriteBitSet(w *buf.Writer, v BitSet) {
	w.ByteArray(v.Data)
}

// WriteFlags writes the bits as a FixedBitSet of len(bits) bits.
func WriteFlags(w *buf.Writer, bits ...bool) {
	start := len(w.B)
	w.B = append(w.B, make([]byte, (len(bits)+7)/8)...)
	for i, on := range bits {
		if on {
			w.B[start+i/8] |= 1 << (i % 8)
		}
	}
}
