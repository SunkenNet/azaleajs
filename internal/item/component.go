package item

import (
	"reflect"

	"azaleajs/internal/buf"
	"azaleajs/internal/registry"
)

// Component is the value of one data component. Each kind of
// registry.DataComponentKind has exactly one Go type.
type Component interface {
	Kind() registry.DataComponentKind
}

type componentCodec struct {
	read  func(*buf.Reader) Component
	write func(*buf.Writer, Component)
	typ   reflect.Type
}

func newCodec[T Component](read func(*buf.Reader) T, write func(*buf.Writer, T)) componentCodec {
	return componentCodec{
		func(r *buf.Reader) Component { return read(r) },
		func(w *buf.Writer, c Component) { write(w, c.(T)) },
		reflect.TypeFor[T](),
	}
}

// ReadComponent reads the value of a component of the given kind.
func ReadComponent(r *buf.Reader, kind registry.DataComponentKind) Component {
	if !kind.Valid() {
		r.Failf("unknown data component kind %d", int32(kind))
		return nil
	}
	if !r.Enter() {
		r.Leave()
		return nil
	}
	defer r.Leave()
	c := componentCodecs[kind].read(r)
	if r.Err() != nil {
		return nil
	}
	return c
}

// ReadDataComponent is azalea's AzBuf for DataComponent: a kind, then its
// value.
func ReadDataComponent(r *buf.Reader) Component {
	return ReadComponent(r, registry.Read[registry.DataComponentKind](r))
}

func WriteDataComponent(w *buf.Writer, c Component) {
	registry.Write(w, c.Kind())
	writeComponent(w, c)
}

// writeComponent writes the value of c, without its kind.
func writeComponent(w *buf.Writer, c Component) { componentCodecs[c.Kind()].write(w, c) }

// componentsEqual compares two component values structurally, treating a nil
// and an empty slice alike and comparing nested patches as maps.
func componentsEqual(a, b Component) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return valuesEqual(reflect.ValueOf(a), reflect.ValueOf(b))
}

var patchType = reflect.TypeFor[DataComponentPatch]()

func valuesEqual(a, b reflect.Value) bool {
	if a.Type() != b.Type() {
		return false
	}
	if a.Type() == patchType {
		return a.Interface().(DataComponentPatch).Equal(b.Interface().(DataComponentPatch))
	}
	switch a.Kind() {
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return valuesEqual(a.Elem(), b.Elem())
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return valuesEqual(a.Elem(), b.Elem())
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !valuesEqual(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.Len() != b.Len() {
			return false
		}
		for _, k := range a.MapKeys() {
			bv := b.MapIndex(k)
			if !bv.IsValid() || !valuesEqual(a.MapIndex(k), bv) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			if !valuesEqual(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Float32, reflect.Float64:
		return a.Float() == b.Float()
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.String:
		return a.String() == b.String()
	default:
		return false
	}
}
