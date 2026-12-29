// Package buf is the Java Edition wire encoding: big-endian primitives,
// VarInts, length-prefixed strings, lists and optionals.
//
// A Reader keeps its first error and returns zero values after it, so decoders
// read every field and check Err once at the end.
package buf

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

// MaxString is the default limit of a string, in UTF-16 code units.
const MaxString = 32767

// MaxDepth bounds recursion in nested structures such as text components.
const MaxDepth = 255

// The longest a list is preallocated for, whatever its length prefix says.
const maxPrealloc = 65536

var ErrDepth = errors.New("the recursion depth limit was exceeded")

// EOFError is a read past the end of the data.
type EOFError struct{ Attempted, Available int }

func (e *EOFError) Error() string {
	return fmt.Sprintf("tried to read %d bytes but there were only %d", e.Attempted, e.Available)
}

type Reader struct {
	b     []byte
	off   int
	depth int
	err   error
}

func NewReader(b []byte) *Reader { return &Reader{b: b} }

// Err is the first error the reader met, or nil.
func (r *Reader) Err() error { return r.err }

// Fail records err unless an earlier error is already recorded.
func (r *Reader) Fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *Reader) Failf(format string, args ...any) { r.Fail(fmt.Errorf(format, args...)) }

// Len is the number of unread bytes.
func (r *Reader) Len() int { return len(r.b) - r.off }

func (r *Reader) Offset() int { return r.off }

// Enter counts one level of nesting; callers pair it with Leave.
func (r *Reader) Enter() bool {
	r.depth++
	if r.depth > MaxDepth {
		r.Fail(ErrDepth)
		return false
	}
	return r.err == nil
}

func (r *Reader) Leave() { r.depth-- }

// Bytes returns the next n bytes without copying.
func (r *Reader) Bytes(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > r.Len() {
		r.Fail(&EOFError{Attempted: n, Available: r.Len()})
		return nil
	}
	s := r.b[r.off : r.off+n : r.off+n]
	r.off += n
	return s
}

// Since returns the bytes read from offset start on, aliasing the buffer.
func (r *Reader) Since(start int) []byte { return r.b[start:r.off] }

// Rest returns every unread byte, copied.
func (r *Reader) Rest() []byte {
	if r.err != nil {
		return nil
	}
	return append([]byte(nil), r.Bytes(r.Len())...)
}

func (r *Reader) U8() uint8 {
	b := r.Bytes(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *Reader) I8() int8 { return int8(r.U8()) }

func (r *Reader) Bool() bool { return r.U8() != 0 }

func (r *Reader) U16() uint16 {
	b := r.Bytes(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func (r *Reader) I16() int16 { return int16(r.U16()) }

func (r *Reader) U32() uint32 {
	b := r.Bytes(4)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}

func (r *Reader) I32() int32 { return int32(r.U32()) }

func (r *Reader) U64() uint64 {
	b := r.Bytes(8)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint64(b)
}

// U64s fills dst with big-endian longs.
func (r *Reader) U64s(dst []uint64) {
	b := r.Bytes(len(dst) * 8)
	if b == nil {
		return
	}
	for i := range dst {
		dst[i] = binary.BigEndian.Uint64(b[i*8:])
	}
}

func (r *Reader) I64() int64 { return int64(r.U64()) }

func (r *Reader) F32() float32 { return math.Float32frombits(r.U32()) }

func (r *Reader) F64() float64 { return math.Float64frombits(r.U64()) }

// VarInt reads at most five bytes. Like the vanilla client it stops after the
// fifth byte even when its continuation bit is set.
func (r *Reader) VarInt() int32 {
	var v uint32
	for i := range 5 {
		b := r.U8()
		if r.err != nil {
			return 0
		}
		v |= uint32(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			break
		}
	}
	return int32(v)
}

func (r *Reader) VarLong() int64 {
	var v uint64
	for i := range 10 {
		b := r.U8()
		if r.err != nil {
			return 0
		}
		v |= uint64(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			break
		}
	}
	return int64(v)
}

func (r *Reader) VarU32() uint32 { return uint32(r.VarInt()) }

func (r *Reader) VarU64() uint64 { return uint64(r.VarLong()) }

// Length reads a VarInt list length; a negative one fails.
func (r *Reader) Length() int {
	n := r.VarInt()
	if n < 0 {
		r.Failf("negative length %d", n)
		return 0
	}
	return int(n)
}

// LimitedLength reads a list length and fails when it exceeds limit.
func (r *Reader) LimitedLength(limit int) int {
	n := int(r.VarU32())
	if r.err == nil && n > limit {
		r.Failf("the received list length is longer than maximum allowed (%d > %d)", n, limit)
		return 0
	}
	return n
}

// ByteArray reads a VarInt-prefixed byte array, copied.
func (r *Reader) ByteArray() []byte {
	n := r.Length()
	return append([]byte(nil), r.Bytes(n)...)
}

// Text reads a VarInt-prefixed UTF-8 string of at most max code units. The
// byte length may be up to four times max, as in vanilla.
func (r *Reader) Text() string { return r.LimitedText(MaxString) }

func (r *Reader) LimitedText(max int) string {
	n := int(r.VarU32())
	if r.err != nil {
		return ""
	}
	if n > max*4 {
		r.Failf("the received encoded string buffer length is longer than maximum allowed (%d > %d)", n, max*4)
		return ""
	}
	b := r.Bytes(n)
	if r.err != nil {
		return ""
	}
	if !utf8.Valid(b) {
		r.Failf("invalid UTF-8: %q", b)
		return ""
	}
	return string(b)
}

// Prealloc bounds a capacity taken from untrusted input.
func Prealloc(n int) int { return min(n, maxPrealloc) }

// List reads a VarInt length then that many elements.
func List[T any](r *Reader, read func(*Reader) T) []T {
	n := r.Length()
	if r.err != nil {
		return nil
	}
	return Fixed(r, n, read)
}

// ByteList is List(r, (*Reader).U8) in one copy, failing as it would: at the first missing byte.
func ByteList(r *Reader) []uint8 {
	n := r.Length()
	if r.err != nil {
		return nil
	}
	if n > r.Len() {
		r.Bytes(r.Len())
		r.Fail(&EOFError{Attempted: 1, Available: 0})
		return nil
	}
	return append(make([]uint8, 0, n), r.Bytes(n)...)
}

// LimitedList is List with a maximum length.
func LimitedList[T any](r *Reader, limit int, read func(*Reader) T) []T {
	n := r.LimitedLength(limit)
	if r.err != nil {
		return nil
	}
	return Fixed(r, n, read)
}

// Option reads a presence flag then, when set, the value.
func Option[T any](r *Reader, read func(*Reader) T) *T {
	if !r.Bool() || r.err != nil {
		return nil
	}
	v := read(r)
	if r.err != nil {
		return nil
	}
	return &v
}

// Fixed reads exactly n elements with no length prefix.
func Fixed[T any](r *Reader, n int, read func(*Reader) T) []T {
	out := make([]T, 0, Prealloc(n))
	for range n {
		v := read(r)
		if r.err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// Map reads a VarInt length then key/value pairs, keeping their order.
func Map[K comparable, V any](r *Reader, key func(*Reader) K, value func(*Reader) V) []Pair[K, V] {
	return List(r, func(r *Reader) Pair[K, V] {
		k := key(r)
		return Pair[K, V]{k, value(r)}
	})
}

// Pair is one entry of a map on the wire, whose order is kept.
type Pair[K comparable, V any] struct {
	Key   K
	Value V
}

// Done fails when bytes remain unread, for decoders that must consume their
// whole input.
func (r *Reader) Done() error {
	if r.err == nil && r.Len() != 0 {
		r.Failf("%d bytes left over", r.Len())
	}
	return r.err
}
