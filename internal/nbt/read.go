package nbt

import (
	"encoding/binary"
	"math"

	"azaleajs/internal/buf"
)

// ReadTag reads a type id and its payload, as azalea's AzBuf for NbtTag
// (simdnbt's read_tag). An End id fails as unknown tag 0.
func ReadTag(r *buf.Reader) Tag {
	d := decoder{r: r, limit: MaxDepth}
	id := r.U8()
	if r.Err() != nil {
		return nil
	}
	return d.done(d.payload(id, 0))
}

// ReadOptionalTag is ReadTag that reads a lone End id as no tag (nil).
func ReadOptionalTag(r *buf.Reader) Tag {
	d := decoder{r: r, limit: MaxDepth}
	return d.optional()
}

// ReadOptionalTagBorrowed is ReadOptionalTag with the nesting rule of
// simdnbt's borrowing reader, which azalea uses for text components: at most
// 511 nested compounds, lists of compounds and lists of lists. Lists of other
// tags do not count.
func ReadOptionalTagBorrowed(r *buf.Reader) Tag {
	d := decoder{r: r, limit: MaxDepth - 1, leafListsExempt: true}
	return d.optional()
}

// SkipOptionalTagBorrowed is ReadOptionalTagBorrowed for the length of the tag alone: it goes past the same tags and
// fails on the same ones, and makes nothing.
func SkipOptionalTagBorrowed(r *buf.Reader) {
	d := decoder{r: r, limit: MaxDepth - 1, leafListsExempt: true}
	id := r.U8()
	if r.Err() != nil || id == EndID {
		return
	}
	d.skip(id, 0)
}

// ReadCompound reads a tag that must be a compound, as azalea's AzBuf for
// NbtCompound.
func ReadCompound(r *buf.Reader) Compound {
	t := ReadTag(r)
	if r.Err() != nil {
		return nil
	}
	c, ok := t.(Compound)
	if !ok {
		r.Failf("expected compound tag, got tag id %d", t.ID())
		return nil
	}
	return c
}

// ReadRoot reads the network root, as azalea's AzBuf for simdnbt's Nbt: a
// lone End id is no compound (nil); anything but a compound fails.
func ReadRoot(r *buf.Reader) *Compound {
	if !readRootID(r) {
		return nil
	}
	d := decoder{r: r, limit: MaxDepth}
	c := d.compound(0)
	if r.Err() != nil {
		return nil
	}
	return &c
}

// ReadNamed reads the file root: a compound id, a name and the compound. A
// lone End id is no root (nil).
func ReadNamed(r *buf.Reader) *Named {
	if !readRootID(r) {
		return nil
	}
	d := decoder{r: r, limit: MaxDepth}
	name := d.string()
	c := d.compound(0)
	if r.Err() != nil {
		return nil
	}
	return &Named{Name: name, Compound: c}
}

// readRootID reads a root's type id: false for a lone End id, and a failure
// for anything but a compound.
func readRootID(r *buf.Reader) bool {
	id := r.U8()
	if r.Err() != nil || id == EndID {
		return false
	}
	if id != CompoundID {
		r.Fail(&InvalidRootError{ID: id})
		return false
	}
	return true
}

type decoder struct {
	r               *buf.Reader
	limit           int
	leafListsExempt bool
}

func (d *decoder) optional() Tag {
	id := d.r.U8()
	if d.r.Err() != nil || id == EndID {
		return nil
	}
	return d.done(d.payload(id, 0))
}

func (d *decoder) done(t Tag) Tag {
	if d.r.Err() != nil {
		return nil
	}
	return t
}

// bytes takes n bytes, failing before any allocation when fewer remain.
func (d *decoder) bytes(n uint64) []byte {
	if d.r.Err() != nil {
		return nil
	}
	if n > uint64(d.r.Len()) {
		d.r.Fail(&buf.EOFError{Attempted: int(min(n, math.MaxInt)), Available: d.r.Len()})
		return nil
	}
	return d.r.Bytes(int(n))
}

func (d *decoder) string() string {
	n := d.r.U16()
	b := d.bytes(uint64(n))
	if d.r.Err() != nil {
		return ""
	}
	return DecodeMUTF8(b)
}

func (d *decoder) payload(id byte, depth int) Tag {
	r := d.r
	switch id {
	case ByteID:
		return Byte(r.I8())
	case ShortID:
		return Short(r.I16())
	case IntID:
		return Int(r.I32())
	case LongID:
		return Long(r.I64())
	case FloatID:
		return Float(r.F32())
	case DoubleID:
		return Double(r.F64())
	case ByteArrayID:
		b := d.bytes(uint64(r.U32()))
		if r.Err() != nil {
			return nil
		}
		return ByteArray(append([]byte{}, b...))
	case StringID:
		return String(d.string())
	case ListID:
		return d.list(depth + 1)
	case CompoundID:
		return d.compound(depth + 1)
	case IntArrayID:
		b := d.bytes(uint64(r.U32()) * 4)
		if r.Err() != nil {
			return nil
		}
		out := make(IntArray, len(b)/4)
		for i := range out {
			out[i] = int32(binary.BigEndian.Uint32(b[i*4:]))
		}
		return out
	case LongArrayID:
		b := d.bytes(uint64(r.U32()) * 8)
		if r.Err() != nil {
			return nil
		}
		out := make(LongArray, len(b)/8)
		for i := range out {
			out[i] = int64(binary.BigEndian.Uint64(b[i*8:]))
		}
		return out
	}
	r.Fail(&UnknownTagError{ID: id})
	return nil
}

// skip goes past the payload that d.payload reads.
func (d *decoder) skip(id byte, depth int) {
	r := d.r
	switch id {
	case ByteID, ShortID, IntID, LongID, FloatID, DoubleID:
		d.bytes(listElementWidth[id])
	case ByteArrayID:
		d.bytes(uint64(r.U32()))
	case StringID:
		d.bytes(uint64(r.U16()))
	case IntArrayID:
		d.bytes(uint64(r.U32()) * 4)
	case LongArrayID:
		d.bytes(uint64(r.U32()) * 8)
	case CompoundID:
		if depth+1 > d.limit {
			r.Fail(ErrMaxDepth)
			return
		}
		for r.Err() == nil {
			id := r.U8()
			if r.Err() != nil || id == EndID {
				return
			}
			d.bytes(uint64(r.U16()))
			d.skip(id, depth+1)
		}
	case ListID:
		id, ok := d.listElement(depth + 1)
		if !ok {
			return
		}
		switch id {
		case EndID:
			d.bytes(4)
		case ByteID, ShortID, IntID, LongID, FloatID, DoubleID:
			d.bytes(uint64(r.U32()) * listElementWidth[id])
		default:
			for n := r.U32(); n > 0 && r.Err() == nil; n-- {
				d.skip(id, depth+1)
			}
		}
	default:
		r.Fail(&UnknownTagError{ID: id})
	}
}

func (d *decoder) compound(depth int) Compound {
	if depth > d.limit {
		d.r.Fail(ErrMaxDepth)
		return nil
	}
	c := Compound{}
	for {
		id := d.r.U8()
		if d.r.Err() != nil {
			return nil
		}
		if id == EndID {
			return c
		}
		name := d.string()
		value := d.payload(id, depth)
		if d.r.Err() != nil {
			return nil
		}
		c = append(c, Entry{Name: name, Value: value})
	}
}

var listElementWidth = [...]uint64{ByteID: 1, ShortID: 2, IntID: 4, LongID: 8, FloatID: 4, DoubleID: 8}

// listElement reads the type of a list's elements; false when the list fails.
func (d *decoder) listElement(depth int) (id byte, ok bool) {
	r := d.r
	if !d.leafListsExempt && depth > d.limit {
		r.Fail(ErrMaxDepth)
		return 0, false
	}
	id = r.U8()
	if r.Err() != nil {
		return 0, false
	}
	if d.leafListsExempt && (id == CompoundID || id == ListID) && depth > d.limit {
		r.Fail(ErrMaxDepth)
		return 0, false
	}
	if id > LongArrayID {
		r.Fail(&UnknownTagError{ID: id})
		return 0, false
	}
	return id, true
}

func (d *decoder) list(depth int) Tag {
	r := d.r
	id, ok := d.listElement(depth)
	if !ok {
		return nil
	}
	switch id {
	case EndID:
		d.bytes(4)
		return List{}
	case ByteID, ShortID, IntID, LongID, FloatID, DoubleID:
		width := listElementWidth[id]
		b := d.bytes(uint64(r.U32()) * width)
		if r.Err() != nil {
			return nil
		}
		elements := make([]Tag, len(b)/int(width))
		for i := range elements {
			elements[i] = primitive(id, b[uint64(i)*width:])
		}
		return List{ElementID: id, Elements: elements}
	case ByteArrayID, StringID, ListID, CompoundID, IntArrayID, LongArrayID:
		n := r.U32()
		if r.Err() != nil {
			return nil
		}
		// Every element takes at least one byte, so what remains bounds the
		// capacity whatever the length prefix claims.
		elements := make([]Tag, 0, min(uint64(n), uint64(r.Len())))
		for range n {
			e := d.payload(id, depth)
			if r.Err() != nil {
				return nil
			}
			elements = append(elements, e)
		}
		return List{ElementID: id, Elements: elements}
	}
	r.Fail(&UnknownTagError{ID: id})
	return nil
}

func primitive(id byte, b []byte) Tag {
	switch id {
	case ByteID:
		return Byte(int8(b[0]))
	case ShortID:
		return Short(int16(binary.BigEndian.Uint16(b)))
	case IntID:
		return Int(int32(binary.BigEndian.Uint32(b)))
	case LongID:
		return Long(int64(binary.BigEndian.Uint64(b)))
	case FloatID:
		return Float(math.Float32frombits(binary.BigEndian.Uint32(b)))
	default:
		return Double(math.Float64frombits(binary.BigEndian.Uint64(b)))
	}
}
