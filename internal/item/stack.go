package item

import (
	"slices"

	"azaleajs/internal/buf"
	"azaleajs/internal/registry"
)

// ItemStack is an item in an inventory, or nothing. The zero value is empty:
// a stack is empty when its count is not positive or its kind is air, and
// empty stacks are normalised to the zero value wherever azalea turns them
// into ItemStack::Empty.
type ItemStack struct {
	Kind  registry.ItemKind
	Count int32
	// Components are the item's components that differ from its defaults.
	Components DataComponentPatch
}

// NewItemStack is count of kind, or the empty stack when kind is air or count
// is not positive.
func NewItemStack(kind registry.ItemKind, count int32) ItemStack {
	s := ItemStack{Kind: kind, Count: count}
	s.UpdateEmpty()
	return s
}

// One is a single item of kind.
func One(kind registry.ItemKind) ItemStack { return NewItemStack(kind, 1) }

func (s ItemStack) IsEmpty() bool { return s.Count <= 0 || s.Kind == registry.ItemKindAir }

func (s ItemStack) IsPresent() bool { return !s.IsEmpty() }

// UpdateEmpty turns s into the empty stack if it is empty.
func (s *ItemStack) UpdateEmpty() {
	if s.IsEmpty() {
		*s = ItemStack{}
	}
}

// Split removes up to count items from s and returns them, keeping their
// components. s becomes empty when nothing is left.
func (s *ItemStack) Split(count uint32) ItemStack {
	if s.IsEmpty() {
		return ItemStack{}
	}
	taking := min(int32(count), s.Count)
	returning := *s
	returning.Count = taking
	s.Count -= taking
	s.UpdateEmpty()
	return returning
}

// IsSameItemAndComponents compares kind and components, ignoring the count.
func (s ItemStack) IsSameItemAndComponents(o ItemStack) bool {
	return s.Kind == o.Kind && s.Components.Equal(o.Components)
}

// Equal compares two stacks as azalea's PartialEq does.
func (s ItemStack) Equal(o ItemStack) bool {
	if s.IsEmpty() || o.IsEmpty() {
		return s.IsEmpty() == o.IsEmpty()
	}
	return s.Count == o.Count && s.IsSameItemAndComponents(o)
}

// WithComponent is s with c set in its patch. Empty stacks stay empty.
func (s ItemStack) WithComponent(c Component) ItemStack {
	if s.IsEmpty() {
		return s
	}
	s.Components = s.Components.With(c)
	return s
}

// WithoutComponent is s with kind marked removed in its patch.
func (s ItemStack) WithoutComponent(kind registry.DataComponentKind) ItemStack {
	if s.IsEmpty() {
		return s
	}
	s.Components = s.Components.Without(kind)
	return s
}

// GetComponent is the stack's component of type T: the patched value, or
// else the item's default. As in azalea, a component the patch removes still
// falls back to the default.
func GetComponent[T Component](s ItemStack) (T, bool) {
	var zero T
	if s.IsEmpty() {
		return zero, false
	}
	if c, ok := s.Components.Get(zero.Kind()); ok {
		if v, ok := c.(T); ok {
			return v, true
		}
	}
	return DefaultComponent[T](s.Kind)
}

// MaxStackSizeOf is the kind's default max_stack_size component, or 64.
func MaxStackSizeOf(kind registry.ItemKind) int32 {
	if c, ok := DefaultComponent[MaxStackSize](kind); ok {
		return c.Count
	}
	return 64
}

// Stackable reports whether more than one of kind fits in a stack.
func Stackable(kind registry.ItemKind) bool { return MaxStackSizeOf(kind) > 1 }

// ReadItemStack reads a VarInt count, then, when it is positive, the item kind
// and the component patch. A stack that turns out empty reads as the zero
// value.
func ReadItemStack(r *buf.Reader) ItemStack {
	count := r.VarInt()
	if r.Err() != nil || count <= 0 {
		return ItemStack{}
	}
	if !r.Enter() {
		r.Leave()
		return ItemStack{}
	}
	defer r.Leave()
	s := ItemStack{Kind: registry.Read[registry.ItemKind](r), Count: count}
	s.Components = ReadDataComponentPatch(r)
	if r.Err() != nil {
		return ItemStack{}
	}
	s.UpdateEmpty()
	return s
}

func WriteItemStack(w *buf.Writer, s ItemStack) {
	if s.IsEmpty() {
		w.VarInt(0)
		return
	}
	w.VarInt(s.Count)
	registry.Write(w, s.Kind)
	WriteDataComponentPatch(w, s.Components)
}

// ReadUntrustedItemStack is vanilla's OPTIONAL_UNTRUSTED_STREAM_CODEC, which
// a client uses to send a whole stack: like ReadItemStack, but the patch is
// delimited.
func ReadUntrustedItemStack(r *buf.Reader) ItemStack {
	count := r.VarInt()
	if r.Err() != nil || count <= 0 {
		return ItemStack{}
	}
	if !r.Enter() {
		r.Leave()
		return ItemStack{}
	}
	defer r.Leave()
	s := ItemStack{Kind: registry.Read[registry.ItemKind](r), Count: count}
	s.Components = ReadDelimitedDataComponentPatch(r)
	if r.Err() != nil {
		return ItemStack{}
	}
	s.UpdateEmpty()
	return s
}

func WriteUntrustedItemStack(w *buf.Writer, s ItemStack) {
	if s.IsEmpty() {
		w.VarInt(0)
		return
	}
	w.VarInt(s.Count)
	registry.Write(w, s.Kind)
	WriteDelimitedDataComponentPatch(w, s.Components)
}

// ReadOptionalItemStack is Option<ItemStack>: a presence flag, then a stack.
func ReadOptionalItemStack(r *buf.Reader) *ItemStack { return buf.Option(r, ReadItemStack) }

func WriteOptionalItemStack(w *buf.Writer, s *ItemStack) { buf.WriteOption(w, s, WriteItemStack) }

// ItemStackTemplate is an item kind, a count and a patch, all always present.
type ItemStackTemplate struct {
	Kind       registry.ItemKind
	Count      int32
	Components DataComponentPatch
}

func ReadItemStackTemplate(r *buf.Reader) ItemStackTemplate {
	return ItemStackTemplate{
		Kind:       registry.Read[registry.ItemKind](r),
		Count:      r.VarInt(),
		Components: ReadDataComponentPatch(r),
	}
}

func WriteItemStackTemplate(w *buf.Writer, t ItemStackTemplate) {
	registry.Write(w, t.Kind)
	w.VarInt(t.Count)
	WriteDataComponentPatch(w, t.Components)
}

// ReadTemplateStack reads an ItemStackTemplate as a stack. Vanilla 26.3 sends
// the items inside components (bundles, containers, charged projectiles, use
// remainders, pot decorations) as templates: the kind before the count.
func ReadTemplateStack(r *buf.Reader) ItemStack {
	t := ReadItemStackTemplate(r)
	if r.Err() != nil {
		return ItemStack{}
	}
	s := ItemStack{Kind: t.Kind, Count: t.Count, Components: t.Components}
	s.UpdateEmpty()
	return s
}

func WriteTemplateStack(w *buf.Writer, s ItemStack) {
	WriteItemStackTemplate(w, ItemStackTemplate{Kind: s.Kind, Count: s.Count, Components: s.Components})
}

func ReadOptionalTemplateStack(r *buf.Reader) *ItemStack { return buf.Option(r, ReadTemplateStack) }

func WriteOptionalTemplateStack(w *buf.Writer, s *ItemStack) {
	buf.WriteOption(w, s, WriteTemplateStack)
}

// PatchEntry is one component of a patch; a nil Value marks the component
// removed.
type PatchEntry struct {
	Kind  registry.DataComponentKind
	Value Component
}

// DataComponentPatch is an item's changes to its default components, in
// insertion order. Setting a kind that is already there keeps its place, as
// in azalea's IndexMap. The zero value is the empty patch; methods never
// modify a patch that another value shares.
type DataComponentPatch struct {
	entries []PatchEntry
}

// NewDataComponentPatch builds a patch from entries, in order.
func NewDataComponentPatch(entries ...PatchEntry) DataComponentPatch {
	var p DataComponentPatch
	for _, e := range entries {
		p = p.insert(e.Kind, e.Value)
	}
	return p
}

func (p DataComponentPatch) Len() int { return len(p.entries) }

func (p DataComponentPatch) IsEmpty() bool { return len(p.entries) == 0 }

// Entries is a copy of the patch's entries in order.
func (p DataComponentPatch) Entries() []PatchEntry { return slices.Clone(p.entries) }

func (p DataComponentPatch) find(kind registry.DataComponentKind) int {
	for i, e := range p.entries {
		if e.Kind == kind {
			return i
		}
	}
	return -1
}

// Get is the patched value of kind; false when the patch does not set it.
func (p DataComponentPatch) Get(kind registry.DataComponentKind) (Component, bool) {
	if i := p.find(kind); i >= 0 && p.entries[i].Value != nil {
		return p.entries[i].Value, true
	}
	return nil, false
}

// Has reports whether the patch sets kind to a value.
func (p DataComponentPatch) Has(kind registry.DataComponentKind) bool {
	_, ok := p.Get(kind)
	return ok
}

// Removes reports whether the patch marks kind removed.
func (p DataComponentPatch) Removes(kind registry.DataComponentKind) bool {
	i := p.find(kind)
	return i >= 0 && p.entries[i].Value == nil
}

// With is p with c set.
func (p DataComponentPatch) With(c Component) DataComponentPatch { return p.insert(c.Kind(), c) }

// Without is p with kind marked removed.
func (p DataComponentPatch) Without(kind registry.DataComponentKind) DataComponentPatch {
	return p.insert(kind, nil)
}

func (p DataComponentPatch) insert(kind registry.DataComponentKind, value Component) DataComponentPatch {
	if value != nil && value.Kind() != kind {
		panic("item: component " + value.Kind().Name() + " inserted as " + kind.Name())
	}
	entries := slices.Clone(p.entries)
	if i := p.find(kind); i >= 0 {
		entries[i].Value = value
	} else {
		entries = append(entries, PatchEntry{Kind: kind, Value: value})
	}
	return DataComponentPatch{entries: entries}
}

// Equal compares p and o as maps, as IndexMap's PartialEq does, so the order
// of entries does not matter.
func (p DataComponentPatch) Equal(o DataComponentPatch) bool {
	if len(p.entries) != len(o.entries) {
		return false
	}
	// A patch never changes, so one compared with a copy of itself needs no look at what it holds.
	if len(p.entries) == 0 || &p.entries[0] == &o.entries[0] {
		return true
	}
	for _, e := range p.entries {
		i := o.find(e.Kind)
		if i < 0 || !componentsEqual(e.Value, o.entries[i].Value) {
			return false
		}
	}
	return true
}

// ReadDataComponentPatch reads the counts of added and removed components,
// then each added component (its kind and value) and each removed kind.
func ReadDataComponentPatch(r *buf.Reader) DataComponentPatch { return readPatch(r, ReadComponent) }

// ReadDelimitedDataComponentPatch reads vanilla's untrusted patch form, in
// which every added component carries a VarInt byte length.
func ReadDelimitedDataComponentPatch(r *buf.Reader) DataComponentPatch {
	return readPatch(r, readDelimitedComponent)
}

func readDelimitedComponent(r *buf.Reader, kind registry.DataComponentKind) Component {
	n := r.Length()
	b := r.Bytes(n)
	if r.Err() != nil {
		return nil
	}
	sub := buf.NewReader(b)
	c := ReadComponent(sub, kind)
	if err := sub.Done(); err != nil {
		r.Fail(err)
	}
	return c
}

func readPatch(r *buf.Reader, readValue func(*buf.Reader, registry.DataComponentKind) Component) DataComponentPatch {
	added := r.VarU32()
	removed := r.VarU32()
	if r.Err() != nil || (added == 0 && removed == 0) {
		return DataComponentPatch{}
	}
	var p DataComponentPatch
	for range added {
		kind := registry.Read[registry.DataComponentKind](r)
		c := readValue(r, kind)
		if r.Err() != nil {
			return DataComponentPatch{}
		}
		p = p.insert(kind, c)
	}
	for range removed {
		kind := registry.Read[registry.DataComponentKind](r)
		if r.Err() != nil {
			return DataComponentPatch{}
		}
		p = p.insert(kind, nil)
	}
	return p
}

func WriteDataComponentPatch(w *buf.Writer, p DataComponentPatch) {
	writePatch(w, p, writeComponent)
}

func WriteDelimitedDataComponentPatch(w *buf.Writer, p DataComponentPatch) {
	writePatch(w, p, func(w *buf.Writer, c Component) {
		var sub buf.Writer
		writeComponent(&sub, c)
		if err := sub.Err(); err != nil {
			w.Fail(err)
		}
		w.ByteArray(sub.B)
	})
}

func writePatch(w *buf.Writer, p DataComponentPatch, writeValue func(*buf.Writer, Component)) {
	var added, removed uint32
	for _, e := range p.entries {
		if e.Value != nil {
			added++
		} else {
			removed++
		}
	}
	w.VarU32(added)
	w.VarU32(removed)
	for _, e := range p.entries {
		if e.Value != nil {
			registry.Write(w, e.Kind)
			writeValue(w, e.Value)
		}
	}
	for _, e := range p.entries {
		if e.Value == nil {
			registry.Write(w, e.Kind)
		}
	}
}
