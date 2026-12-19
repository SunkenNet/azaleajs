package registry

import (
	"errors"
	"slices"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
)

// Holder is a reference to a registry entry, or a value given inline when
// Direct is set.
type Holder[R Entry, D any] struct {
	Reference R
	Direct    *D
}

func ReferenceHolder[R Entry, D any](v R) Holder[R, D] { return Holder[R, D]{Reference: v} }

func DirectHolder[R Entry, D any](v D) Holder[R, D] { return Holder[R, D]{Direct: &v} }

// ReadHolder reads a VarInt that is 0 for an inline value and otherwise the
// entry's id plus one. An unknown id is an error.
func ReadHolder[R Entry, D any](r *buf.Reader, readDirect func(*buf.Reader) D) Holder[R, D] {
	id := r.VarU32()
	if r.Err() != nil {
		return Holder[R, D]{}
	}
	if id == 0 {
		return DirectHolder[R](readDirect(r))
	}
	v := R(id - 1)
	if !v.Valid() {
		r.Failf("unexpected enum variant %d", int32(id-1))
		return Holder[R, D]{}
	}
	return Holder[R, D]{Reference: v}
}

func WriteHolder[R Entry, D any](w *buf.Writer, h Holder[R, D], writeDirect func(*buf.Writer, D)) {
	if h.Direct == nil {
		w.VarU32(uint32(h.Reference) + 1)
		return
	}
	w.VarU32(0)
	writeDirect(w, *h.Direct)
}

// DecodeHolder reads a registry entry's name, or failing that an inline
// value.
func DecodeHolder[R Entry, D any](byName func(string) (R, bool), direct codec.Decoder[D]) codec.Decoder[Holder[R, D]] {
	reference := codec.Registry(byName)
	return func(tag nbt.Tag, ctx codec.Ctx) (Holder[R, D], error) {
		if v, err := reference(tag, ctx); err == nil {
			return Holder[R, D]{Reference: v}, nil
		}
		v, err := direct(tag, ctx)
		if err != nil {
			return Holder[R, D]{}, err
		}
		return Holder[R, D]{Direct: &v}, nil
	}
}

// HolderSet is either a tag, when Named is set, or a list of values.
// Contents of a tag are never filled in from the wire.
type HolderSet[D any] struct {
	Named    bool
	Key      core.Identifier
	Contents []D
	Tagged   []core.Identifier
}

func NamedHolderSet[D any](key core.Identifier) HolderSet[D] {
	return HolderSet[D]{Named: true, Key: key}
}

func DirectHolderSet[D any](contents ...D) HolderSet[D] { return HolderSet[D]{Contents: contents} }

// IsDefault reports whether s is an empty list.
func (s HolderSet[D]) IsDefault() bool { return !s.Named && len(s.Contents) == 0 }

// ReadHolderSet reads a VarInt size plus one, where 0 is followed by a tag
// name and anything else by that many values.
func ReadHolderSet[D any](r *buf.Reader, read func(*buf.Reader) D) HolderSet[D] {
	size := r.VarInt() - 1
	if r.Err() != nil {
		return HolderSet[D]{}
	}
	if size == -1 {
		return NamedHolderSet[D](core.ReadIdentifier(r))
	}
	var contents []D
	for range max(size, 0) {
		v := read(r)
		if r.Err() != nil {
			return HolderSet[D]{}
		}
		contents = append(contents, v)
	}
	return HolderSet[D]{Contents: contents}
}

func WriteHolderSet[D any](w *buf.Writer, s HolderSet[D], write func(*buf.Writer, D)) {
	if s.Named {
		w.VarInt(0)
		core.WriteIdentifier(w, s.Key)
		return
	}
	w.VarInt(int32(len(s.Contents)) + 1)
	for _, v := range s.Contents {
		write(w, v)
	}
}

// ReadRegistryHolderSet is ReadHolderSet for built-in registry entries.
func ReadRegistryHolderSet[T Entry](r *buf.Reader) HolderSet[T] {
	return ReadHolderSet(r, Read[T])
}

func WriteRegistryHolderSet[T Entry](w *buf.Writer, s HolderSet[T]) {
	WriteHolderSet(w, s, Write[T])
}

var errInvalidHolderSet = errors.New("invalid holderset")

// DecodeHolderSet reads a tag name, kept with its leading '#' as azalea
// does, then a single value, then a list of values.
func DecodeHolderSet[D any](dec codec.Decoder[D]) codec.Decoder[HolderSet[D]] {
	list := codec.ListOf(dec)
	return func(tag nbt.Tag, ctx codec.Ctx) (HolderSet[D], error) {
		if key, err := codec.Identifier(tag, ctx); err == nil {
			return NamedHolderSet[D](key), nil
		}
		if v, err := dec(tag, ctx); err == nil {
			return HolderSet[D]{Contents: []D{v}}, nil
		}
		if contents, err := list(tag, ctx); err == nil {
			return HolderSet[D]{Contents: contents}, nil
		}
		return HolderSet[D]{}, errInvalidHolderSet
	}
}

// DecodeRegistryHolderSet is DecodeHolderSet for built-in registry entries.
func DecodeRegistryHolderSet[T Entry](byName func(string) (T, bool)) codec.Decoder[HolderSet[T]] {
	return DecodeHolderSet(codec.Registry(byName))
}

// Contains reports whether v is in the list, or among the tag's contents.
func Contains[T Entry](s HolderSet[T], v T) bool {
	if s.Named {
		return slices.Contains(s.Tagged, core.NewIdentifier(v.Name()))
	}
	return slices.Contains(s.Contents, v)
}
