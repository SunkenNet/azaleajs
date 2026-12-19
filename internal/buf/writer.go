package buf

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf16"
)

// Writer appends to a byte slice. Like Reader it keeps its first error.
type Writer struct {
	B   []byte
	err error
}

func (w *Writer) Err() error { return w.err }

func (w *Writer) Fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *Writer) Failf(format string, args ...any) { w.Fail(fmt.Errorf(format, args...)) }

func (w *Writer) Raw(b []byte)  { w.B = append(w.B, b...) }
func (w *Writer) U8(v uint8)    { w.B = append(w.B, v) }
func (w *Writer) I8(v int8)     { w.B = append(w.B, uint8(v)) }
func (w *Writer) U16(v uint16)  { w.B = binary.BigEndian.AppendUint16(w.B, v) }
func (w *Writer) I16(v int16)   { w.U16(uint16(v)) }
func (w *Writer) U32(v uint32)  { w.B = binary.BigEndian.AppendUint32(w.B, v) }
func (w *Writer) I32(v int32)   { w.U32(uint32(v)) }
func (w *Writer) U64(v uint64)  { w.B = binary.BigEndian.AppendUint64(w.B, v) }
func (w *Writer) I64(v int64)   { w.U64(uint64(v)) }
func (w *Writer) F32(v float32) { w.U32(math.Float32bits(v)) }
func (w *Writer) F64(v float64) { w.U64(math.Float64bits(v)) }

func (w *Writer) Bool(v bool) {
	if v {
		w.U8(1)
	} else {
		w.U8(0)
	}
}

func (w *Writer) VarInt(v int32) { w.B = AppendVarInt(w.B, v) }

func (w *Writer) VarLong(v int64) {
	u := uint64(v)
	for u >= 0x80 {
		w.B = append(w.B, byte(u)|0x80)
		u >>= 7
	}
	w.B = append(w.B, byte(u))
}

func (w *Writer) VarU32(v uint32) { w.VarInt(int32(v)) }
func (w *Writer) VarU64(v uint64) { w.VarLong(int64(v)) }

func (w *Writer) Length(n int) { w.VarInt(int32(n)) }

func (w *Writer) ByteArray(b []byte) {
	w.Length(len(b))
	w.Raw(b)
}

func (w *Writer) Text(s string) { w.LimitedText(s, MaxString) }

// LimitedText fails for strings longer than max UTF-16 code units.
func (w *Writer) LimitedText(s string, max int) {
	if n := utf16Len(s); n > max {
		w.Failf("string too big (was %d code units, max %d)", n, max)
		return
	}
	w.Length(len(s))
	w.B = append(w.B, s...)
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// AppendVarInt is the VarInt form of v appended to b.
func AppendVarInt(b []byte, v int32) []byte {
	u := uint32(v)
	for u >= 0x80 {
		b = append(b, byte(u)|0x80)
		u >>= 7
	}
	return append(b, byte(u))
}

// VarIntSize is the number of bytes v takes as a VarInt.
func VarIntSize(v int32) int {
	u, n := uint32(v), 1
	for u >= 0x80 {
		u >>= 7
		n++
	}
	return n
}

func WriteList[T any](w *Writer, xs []T, write func(*Writer, T)) {
	w.Length(len(xs))
	for _, x := range xs {
		write(w, x)
	}
}

func WriteOption[T any](w *Writer, v *T, write func(*Writer, T)) {
	w.Bool(v != nil)
	if v != nil {
		write(w, *v)
	}
}

func WriteMap[K comparable, V any](w *Writer, m []Pair[K, V], key func(*Writer, K), value func(*Writer, V)) {
	w.Length(len(m))
	for _, p := range m {
		key(w, p.Key)
		value(w, p.Value)
	}
}
