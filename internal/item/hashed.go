package item

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

// HashedStack is how the client describes an item stack to the server in a
// container click: the item, its count and a checksum per patched
// component. Item is nil for an empty stack.
type HashedStack struct {
	Item *HashedActualItem
}

type HashedActualItem struct {
	Kind       registry.ItemKind
	Count      int32
	Components HashedPatchMap
}

type ComponentChecksum struct {
	Kind     registry.DataComponentKind
	Checksum uint32
}

type HashedPatchMap struct {
	Added   []ComponentChecksum
	Removed []registry.DataComponentKind
}

const maxHashedComponents = 256

func ReadHashedStack(r *buf.Reader) HashedStack {
	return HashedStack{buf.Option(r, ReadHashedActualItem)}
}

func WriteHashedStack(w *buf.Writer, s HashedStack) {
	buf.WriteOption(w, s.Item, WriteHashedActualItem)
}

func ReadHashedActualItem(r *buf.Reader) HashedActualItem {
	return HashedActualItem{
		Kind:       registry.Read[registry.ItemKind](r),
		Count:      r.VarInt(),
		Components: ReadHashedPatchMap(r),
	}
}

func WriteHashedActualItem(w *buf.Writer, i HashedActualItem) {
	registry.Write(w, i.Kind)
	w.VarInt(i.Count)
	WriteHashedPatchMap(w, i.Components)
}

func ReadHashedPatchMap(r *buf.Reader) HashedPatchMap {
	return HashedPatchMap{
		Added: buf.LimitedList(r, maxHashedComponents, func(r *buf.Reader) ComponentChecksum {
			return ComponentChecksum{Kind: registry.Read[registry.DataComponentKind](r), Checksum: r.U32()}
		}),
		Removed: buf.LimitedList(r, maxHashedComponents, registry.Read[registry.DataComponentKind]),
	}
}

func WriteHashedPatchMap(w *buf.Writer, m HashedPatchMap) {
	if len(m.Added) > maxHashedComponents || len(m.Removed) > maxHashedComponents {
		w.Failf("hashed patch: more than %d components", maxHashedComponents)
		return
	}
	buf.WriteList(w, m.Added, func(w *buf.Writer, c ComponentChecksum) {
		registry.Write(w, c.Kind)
		w.U32(c.Checksum)
	})
	buf.WriteList(w, m.Removed, registry.Write[registry.DataComponentKind])
}

// HashedStackFromItemStack is azalea's HashedStack::from_item_stack: a
// checksum for each component the stack's patch sets, in patch order, and
// the kinds it removes.
func HashedStackFromItemStack(s ItemStack, registries *data.RegistryHolder) (HashedStack, error) {
	if s.IsEmpty() {
		return HashedStack{}, nil
	}
	item := HashedActualItem{Kind: s.Kind, Count: s.Count}
	for _, entry := range s.Components.entries {
		if entry.Value == nil {
			item.Components.Removed = append(item.Components.Removed, entry.Kind)
			continue
		}
		sum, err := Checksum(entry.Value, registries)
		if err != nil {
			return HashedStack{}, err
		}
		item.Components.Added = append(item.Components.Added, ComponentChecksum{entry.Kind, sum})
	}
	return HashedStack{&item}, nil
}
