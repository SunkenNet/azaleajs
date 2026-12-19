package nbt

import (
	"encoding/binary"
	"math"

	"azaleajs/internal/buf"
)

// WriteTag writes the type id of t then its payload, as azalea's AzBuf for
// NbtTag.
func WriteTag(w *buf.Writer, t Tag) {
	if t == nil {
		w.Fail(ErrNilTag)
		return
	}
	w.U8(t.ID())
	writePayload(w, t)
}

// WriteOptionalTag writes nil as a lone End id.
func WriteOptionalTag(w *buf.Writer, t Tag) {
	if t == nil {
		w.U8(EndID)
		return
	}
	WriteTag(w, t)
}

// WriteCompound writes c as a tag, as azalea's AzBuf for NbtCompound.
func WriteCompound(w *buf.Writer, c Compound) { WriteTag(w, c) }

// WriteRoot is the writer for ReadRoot: nil is a lone End id.
func WriteRoot(w *buf.Writer, c *Compound) {
	if c == nil {
		w.U8(EndID)
		return
	}
	WriteTag(w, *c)
}

// WriteNamed is the writer for ReadNamed: nil is a lone End id.
func WriteNamed(w *buf.Writer, n *Named) {
	if n == nil {
		w.U8(EndID)
		return
	}
	w.U8(CompoundID)
	writeString(w, n.Name)
	writePayload(w, n.Compound)
}

// Encode is t as a network tag.
func Encode(t Tag) ([]byte, error) {
	var w buf.Writer
	WriteTag(&w, t)
	return w.B, w.Err()
}

// simdnbt truncates the length of a longer string to 16 bits and writes a
// corrupt tag; failing is the only safe choice.
func writeString(w *buf.Writer, s string) {
	w.U16(0)
	start := len(w.B)
	w.B = AppendMUTF8(w.B, s)
	n := len(w.B) - start
	if n > MaxStringBytes {
		w.B = w.B[:start-2]
		w.Failf("NBT string too long (%d bytes of modified UTF-8, max %d)", n, MaxStringBytes)
		return
	}
	binary.BigEndian.PutUint16(w.B[start-2:], uint16(n))
}

func writeLength(w *buf.Writer, n int) bool {
	if uint64(n) > math.MaxUint32 {
		w.Failf("NBT array too long (%d elements)", n)
		return false
	}
	w.U32(uint32(n))
	return true
}

func writePayload(w *buf.Writer, t Tag) {
	switch v := t.(type) {
	case Byte:
		w.I8(int8(v))
	case Short:
		w.I16(int16(v))
	case Int:
		w.I32(int32(v))
	case Long:
		w.I64(int64(v))
	case Float:
		w.F32(float32(v))
	case Double:
		w.F64(float64(v))
	case ByteArray:
		if writeLength(w, len(v)) {
			w.Raw(v)
		}
	case String:
		writeString(w, string(v))
	case List:
		writeList(w, v)
	case Compound:
		for _, e := range v {
			if e.Value == nil {
				w.Failf("compound entry %q: %w", e.Name, ErrNilTag)
				return
			}
			w.U8(e.Value.ID())
			writeString(w, e.Name)
			writePayload(w, e.Value)
		}
		w.U8(EndID)
	case IntArray:
		if writeLength(w, len(v)) {
			for _, x := range v {
				w.I32(x)
			}
		}
	case LongArray:
		if writeLength(w, len(v)) {
			for _, x := range v {
				w.I64(x)
			}
		}
	default:
		w.Fail(ErrNilTag)
	}
}

func writeList(w *buf.Writer, l List) {
	if l.ElementID == EndID && len(l.Elements) > 0 {
		w.Failf("NBT list of element id 0 has %d elements", len(l.Elements))
		return
	}
	w.U8(l.ElementID)
	if !writeLength(w, len(l.Elements)) {
		return
	}
	for i, e := range l.Elements {
		if e == nil {
			w.Failf("NBT list element %d: %w", i, ErrNilTag)
			return
		}
		if e.ID() != l.ElementID {
			w.Failf("NBT list of element id %d holds a tag of id %d at index %d", l.ElementID, e.ID(), i)
			return
		}
		writePayload(w, e)
	}
}
