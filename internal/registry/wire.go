package registry

import "azaleajs/internal/buf"

// Entry is any built-in registry's typed enum.
type Entry interface {
	~int32
	Valid() bool
	Name() string
}

// Read reads a built-in registry entry as its VarInt protocol id. An unknown
// id reads as the registry's first entry, as azalea's derived enums do.
func Read[T Entry](r *buf.Reader) T {
	id := T(r.VarU32())
	if !id.Valid() {
		return 0
	}
	return id
}

func Write[T Entry](w *buf.Writer, v T) { w.VarU32(uint32(v)) }

// ReadOptional reads an OptionalRegistry: 0 for none, otherwise the id plus
// one. An unknown id is an error.
func ReadOptional[T Entry](r *buf.Reader) *T {
	id := r.VarU32()
	if id == 0 || r.Err() != nil {
		return nil
	}
	v := T(id - 1)
	if !v.Valid() {
		r.Failf("unexpected enum variant %d", int32(id))
		return nil
	}
	return &v
}

func WriteOptional[T Entry](w *buf.Writer, v *T) {
	if v == nil {
		w.VarU32(0)
		return
	}
	w.VarU32(uint32(*v) + 1)
}

// CustomRegistry is a CustomRegistry: either a registry entry or a custom
// value, which is used when Direct is nil.
type CustomRegistry[T Entry, C any] struct {
	Direct *T
	Custom C
}

func ReadCustomRegistry[T Entry, C any](r *buf.Reader, read func(*buf.Reader) C) CustomRegistry[T, C] {
	if direct := ReadOptional[T](r); direct != nil || r.Err() != nil {
		return CustomRegistry[T, C]{Direct: direct}
	}
	return CustomRegistry[T, C]{Custom: read(r)}
}

func WriteCustomRegistry[T Entry, C any](w *buf.Writer, v CustomRegistry[T, C], write func(*buf.Writer, C)) {
	if v.Direct != nil {
		w.VarU32(uint32(*v.Direct) + 1)
		return
	}
	w.VarU32(0)
	write(w, v.Custom)
}
