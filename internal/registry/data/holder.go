package data

import (
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"

	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
)

// RegistryType is one registry's entries in the order the server sent them,
// which is their protocol id order. Replacing an entry keeps its place;
// removing one shifts those after it down.
type RegistryType[T any] struct {
	keys   []core.Identifier
	values []T
	index  map[core.Identifier]int
}

func (r *RegistryType[T]) Len() int { return len(r.keys) }

func (r *RegistryType[T]) Get(key core.Identifier) (T, bool) {
	if i, ok := r.index[key]; ok {
		return r.values[i], true
	}
	var zero T
	return zero, false
}

// GetIndex gives the entry with protocol id i.
func (r *RegistryType[T]) GetIndex(i int) (core.Identifier, T, bool) {
	if i < 0 || i >= len(r.keys) {
		var zero T
		return core.Identifier{}, zero, false
	}
	return r.keys[i], r.values[i], true
}

// IndexOf gives the protocol id of key.
func (r *RegistryType[T]) IndexOf(key core.Identifier) (int, bool) {
	i, ok := r.index[key]
	return i, ok
}

func (r *RegistryType[T]) Keys() []core.Identifier { return slices.Clone(r.keys) }

func (r *RegistryType[T]) All() iter.Seq2[core.Identifier, T] {
	return func(yield func(core.Identifier, T) bool) {
		for i, k := range r.keys {
			if !yield(k, r.values[i]) {
				return
			}
		}
	}
}

func (r *RegistryType[T]) Insert(key core.Identifier, value T) {
	if i, ok := r.index[key]; ok {
		r.values[i] = value
		return
	}
	if r.index == nil {
		r.index = map[core.Identifier]int{}
	}
	r.index[key] = len(r.keys)
	r.keys = append(r.keys, key)
	r.values = append(r.values, value)
}

func (r *RegistryType[T]) Remove(key core.Identifier) {
	i, ok := r.index[key]
	if !ok {
		return
	}
	delete(r.index, key)
	r.keys = slices.Delete(r.keys, i, i+1)
	r.values = slices.Delete(r.values, i, i+1)
	for j := i; j < len(r.keys); j++ {
		r.index[r.keys[j]] = j
	}
}

func (r *RegistryType[T]) Clone() *RegistryType[T] {
	return &RegistryType[T]{keys: slices.Clone(r.keys), values: slices.Clone(r.values), index: maps.Clone(r.index)}
}

// RegistryEntry is one entry of a registry data packet. A nil Value removes
// the entry, except for a dimension type, which then takes vanilla's data.
type RegistryEntry struct {
	Key   core.Identifier
	Value *nbt.Compound
}

// RegistryHolder is every registry the server has sent.
type RegistryHolder struct {
	DimensionType RegistryType[DimensionKindElement]
	Enchantment   RegistryType[EnchantmentData]
	WorldClock    RegistryType[struct{}]
	// Extra holds the registries that stay as NBT, by registry identifier.
	Extra map[core.Identifier]*RegistryType[nbt.Compound]
}

var (
	dimensionTypeID = core.MinecraftID("dimension_type")
	enchantmentID   = core.MinecraftID("enchantment")
	worldClockID    = core.MinecraftID("world_clock")
)

// EntryError is an entry that did not decode and was left out.
type EntryError struct {
	Registry core.Identifier
	Key      core.Identifier
	Err      error
}

func (e *EntryError) Error() string {
	return fmt.Sprintf("error deserializing %s entry %s: %v", e.Registry, e.Key, e.Err)
}

func (e *EntryError) Unwrap() error { return e.Err }

// Append applies a registry data packet. Entries decode against the
// registries as they were before it. An entry that does not decode is left
// out and reported in the returned error; the rest still apply.
func (h *RegistryHolder) Append(id core.Identifier, entries []RegistryEntry) error {
	if id == dimensionTypeID {
		entries = slices.Clone(entries)
		for i, e := range entries {
			if e.Value == nil {
				if v, ok := Vanilla(e.Key); ok {
					entries[i].Value = &v
				}
			}
		}
	}
	switch id {
	case dimensionTypeID:
		return appendEntries(&h.DimensionType, id, entries, h, DecodeDimensionType)
	case enchantmentID:
		return appendEntries(&h.Enchantment, id, entries, h, DecodeEnchantment)
	case worldClockID:
		return appendEntries(&h.WorldClock, id, entries, h, codec.Unit)
	}
	if h.Extra == nil {
		h.Extra = map[core.Identifier]*RegistryType[nbt.Compound]{}
	}
	r := h.Extra[id]
	if r == nil {
		r = &RegistryType[nbt.Compound]{}
		h.Extra[id] = r
	}
	return appendEntries(r, id, entries, h, codec.ConvertCompound)
}

func appendEntries[T any](r *RegistryType[T], id core.Identifier, entries []RegistryEntry, ctx codec.Ctx, dec codec.Decoder[T]) error {
	type change struct {
		key    core.Identifier
		value  T
		remove bool
		failed bool
	}
	changes := make([]change, len(entries))
	var errs []error
	for i, e := range entries {
		changes[i].key = e.Key
		if e.Value == nil {
			changes[i].remove = true
			continue
		}
		v, err := dec(*e.Value, ctx)
		if err != nil {
			changes[i].failed = true
			errs = append(errs, &EntryError{Registry: id, Key: e.Key, Err: err})
			continue
		}
		changes[i].value = v
	}
	for _, c := range changes {
		switch {
		case c.failed:
		case c.remove:
			r.Remove(c.key)
		default:
			r.Insert(c.key, c.value)
		}
	}
	return errors.Join(errs...)
}

// Extend takes other's typed registries in place of h's, and adds its NBT
// registries to h's, replacing any of the same name.
func (h *RegistryHolder) Extend(other *RegistryHolder) {
	h.DimensionType = other.DimensionType
	h.Enchantment = other.Enchantment
	h.WorldClock = other.WorldClock
	if len(other.Extra) > 0 && h.Extra == nil {
		h.Extra = map[core.Identifier]*RegistryType[nbt.Compound]{}
	}
	maps.Copy(h.Extra, other.Extra)
}

func (h *RegistryHolder) Clone() *RegistryHolder {
	out := &RegistryHolder{
		DimensionType: *h.DimensionType.Clone(),
		Enchantment:   *h.Enchantment.Clone(),
		WorldClock:    *h.WorldClock.Clone(),
	}
	if h.Extra != nil {
		out.Extra = make(map[core.Identifier]*RegistryType[nbt.Compound], len(h.Extra))
		for k, v := range h.Extra {
			out.Extra[k] = v.Clone()
		}
	}
	return out
}

// ProtocolIDToIdentifier gives the identifier of the entry with the protocol
// id in a registry.
func (h *RegistryHolder) ProtocolIDToIdentifier(registry core.Identifier, protocolID uint32) (core.Identifier, bool) {
	i := int(protocolID)
	var key core.Identifier
	var ok bool
	switch registry {
	case dimensionTypeID:
		key, _, ok = h.DimensionType.GetIndex(i)
	case enchantmentID:
		key, _, ok = h.Enchantment.GetIndex(i)
	case worldClockID:
		key, _, ok = h.WorldClock.GetIndex(i)
	default:
		if r := h.Extra[registry]; r != nil {
			key, _, ok = r.GetIndex(i)
		}
	}
	return key, ok
}

// IdentifierToProtocolID gives the protocol id of key in a registry, named
// as data registry ids name theirs ("enchantment", "worldgen/biome").
func (h *RegistryHolder) IdentifierToProtocolID(registry string, key core.Identifier) (uint32, bool) {
	var i int
	var ok bool
	switch id := registryID(registry); id {
	case dimensionTypeID:
		i, ok = h.DimensionType.IndexOf(key)
	case enchantmentID:
		i, ok = h.Enchantment.IndexOf(key)
	case worldClockID:
		i, ok = h.WorldClock.IndexOf(key)
	default:
		if r := h.Extra[id]; r != nil {
			i, ok = r.IndexOf(key)
		}
	}
	return uint32(i), ok
}

// DimensionTypeElement resolves a dimension type id.
func (h *RegistryHolder) DimensionTypeElement(id DimensionKind) (core.Identifier, DimensionKindElement, bool) {
	return h.DimensionType.GetIndex(int(id))
}

// EnchantmentData resolves an enchantment id.
func (h *RegistryHolder) EnchantmentData(id Enchantment) (core.Identifier, EnchantmentData, bool) {
	return h.Enchantment.GetIndex(int(id))
}

// Resolve gives the NBT of an entry of a registry kept as NBT.
func Resolve[T Kind](h *RegistryHolder, id T) (core.Identifier, nbt.Compound, bool) {
	r := h.Extra[registryID(id.RegistryName())]
	if r == nil {
		return core.Identifier{}, nil, false
	}
	return r.GetIndex(int(id))
}
