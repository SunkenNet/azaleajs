package item

import (
	"fmt"
	"sync"

	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/registry"
)

type defaultValue struct {
	kind registry.DataComponentKind
	json string
}

type decodedDefault struct {
	once  sync.Once
	value Component
	err   error
}

// Each distinct default value in defaults_gen.go is decoded the first time
// any item needs it.
var decodedDefaults [len(defaultComponentValues)]decodedDefault

func defaultValueAt(i uint16) (Component, error) {
	d := &decodedDefaults[i]
	d.once.Do(func() {
		dv := defaultComponentValues[i]
		j, err := jsonvalue.Unmarshal([]byte(dv.json))
		if err != nil {
			d.err = fmt.Errorf("item: default %s: %w", dv.kind.Name(), err)
			return
		}
		d.value, d.err = DecodeComponentJSON(dv.kind, j)
	})
	return d.value, d.err
}

// DefaultComponents is every default component of an item kind, from the
// server's data reports.
func DefaultComponents(kind registry.ItemKind) ([]Component, error) {
	if !kind.Valid() {
		return nil, nil
	}
	indices := defaultItemComponents[kind]
	out := make([]Component, 0, len(indices))
	for _, i := range indices {
		c, err := defaultValueAt(i)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// DefaultComponent is the default component of type T for an item kind.
func DefaultComponent[T Component](kind registry.ItemKind) (T, bool) {
	var zero T
	if !kind.Valid() {
		return zero, false
	}
	want := zero.Kind()
	for _, i := range defaultItemComponents[kind] {
		if defaultComponentValues[i].kind != want {
			continue
		}
		c, err := defaultValueAt(i)
		if err != nil {
			return zero, false
		}
		v, ok := c.(T)
		return v, ok
	}
	return zero, false
}
