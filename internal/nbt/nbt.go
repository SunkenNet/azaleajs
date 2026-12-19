// Package nbt is Minecraft's Named Binary Tag format as azalea reads and
// writes it through the simdnbt crate (0.10).
//
// A Tag is one of Byte, Short, Int, Long, Float, Double, ByteArray, String,
// List, Compound, IntArray or LongArray. Compounds keep their entries in the
// order they were read or built, duplicates included, as simdnbt does. Lists
// hold one element type.
//
// Packets carry NBT unnamed: a type id then the payload (ReadTag, ReadCompound,
// ReadRoot and their writers). Files carry a named root compound and are
// usually compressed (DecodeFile, EncodeFile). Strings are Java's modified
// UTF-8 on the wire and Go strings in memory.
package nbt

import (
	"errors"
	"fmt"
	"slices"
)

const (
	EndID       byte = 0
	ByteID      byte = 1
	ShortID     byte = 2
	IntID       byte = 3
	LongID      byte = 4
	FloatID     byte = 5
	DoubleID    byte = 6
	ByteArrayID byte = 7
	StringID    byte = 8
	ListID      byte = 9
	CompoundID  byte = 10
	IntArrayID  byte = 11
	LongArrayID byte = 12
)

// MaxDepth is simdnbt's nesting limit: reading fails once a compound or list
// sits deeper than this.
const MaxDepth = 512

// MaxStringBytes is the longest string the format can carry, in modified
// UTF-8 bytes.
const MaxStringBytes = 65535

var ErrMaxDepth = fmt.Errorf("tried to read NBT tag with too high complexity, depth > %d", MaxDepth)

var ErrNilTag = errors.New("nil NBT tag")

type UnknownTagError struct{ ID byte }

func (e *UnknownTagError) Error() string { return fmt.Sprintf("unknown tag id %d", e.ID) }

type InvalidRootError struct{ ID byte }

func (e *InvalidRootError) Error() string { return fmt.Sprintf("invalid root type %d", e.ID) }

// Tag is one NBT value. The set of tags is closed.
type Tag interface {
	ID() byte
	isTag()
}

type (
	Byte      int8
	Short     int16
	Int       int32
	Long      int64
	Float     float32
	Double    float64
	ByteArray []byte
	String    string
	IntArray  []int32
	LongArray []int64
)

// List is a list of tags that all have the id ElementID. An empty list may
// have any element id; one read with element id End is always empty.
type List struct {
	ElementID byte
	Elements  []Tag
}

// Compound is an ordered list of named tags.
type Compound []Entry

type Entry struct {
	Name  string
	Value Tag
}

// Named is a root compound with its name, as files store it.
type Named struct {
	Name     string
	Compound Compound
}

func (Byte) ID() byte      { return ByteID }
func (Short) ID() byte     { return ShortID }
func (Int) ID() byte       { return IntID }
func (Long) ID() byte      { return LongID }
func (Float) ID() byte     { return FloatID }
func (Double) ID() byte    { return DoubleID }
func (ByteArray) ID() byte { return ByteArrayID }
func (String) ID() byte    { return StringID }
func (List) ID() byte      { return ListID }
func (Compound) ID() byte  { return CompoundID }
func (IntArray) ID() byte  { return IntArrayID }
func (LongArray) ID() byte { return LongArrayID }

func (Byte) isTag()      {}
func (Short) isTag()     {}
func (Int) isTag()       {}
func (Long) isTag()      {}
func (Float) isTag()     {}
func (Double) isTag()    {}
func (ByteArray) isTag() {}
func (String) isTag()    {}
func (List) isTag()      {}
func (Compound) isTag()  {}
func (IntArray) isTag()  {}
func (LongArray) isTag() {}

// Get is the value of the first entry called name.
func (c Compound) Get(name string) (Tag, bool) {
	for _, e := range c {
		if e.Name == name {
			return e.Value, true
		}
	}
	return nil, false
}

// Lookup is the value of the first entry called name when it has type T.
func Lookup[T Tag](c Compound, name string) (T, bool) {
	var zero T
	v, ok := c.Get(name)
	if !ok {
		return zero, false
	}
	t, ok := v.(T)
	return t, ok
}

// Homogenize is simdnbt's NbtList::from(Vec<NbtTag>): tags of one type make
// a list of that type; mixed tags, and no tags at all, make a list of
// compounds in which every tag that is not already a compound (or is a
// compound whose only key is "") is wrapped as {"": tag}.
func Homogenize(tags []Tag) List {
	if len(tags) > 0 {
		id := tags[0].ID()
		if !slices.ContainsFunc(tags[1:], func(t Tag) bool { return t.ID() != id }) {
			return List{ElementID: id, Elements: tags}
		}
	}
	elements := make([]Tag, len(tags))
	for i, t := range tags {
		elements[i] = WrapInCompound(t)
	}
	return List{ElementID: CompoundID, Elements: elements}
}

// WrapInCompound is simdnbt's From<NbtTag> for NbtCompound.
func WrapInCompound(t Tag) Compound {
	if c, ok := t.(Compound); ok && !(len(c) == 1 && c[0].Name == "") {
		return c
	}
	return Compound{{Name: "", Value: t}}
}
