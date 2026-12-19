package entity

import (
	"errors"
	"math"
	"slices"

	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/registry"
)

type attributeInfo struct {
	def, min, max float64
	syncable      bool
}

type attributeBase struct {
	attribute registry.Attribute
	base      float64
}

// attributeSet is an entity type's default attributes: a bit per attribute
// it has, and the base values that differ from the attribute's default.
type attributeSet struct {
	has   uint64
	bases []attributeBase
}

// AttributeDefault is the game's default base value of an attribute.
func AttributeDefault(a registry.Attribute) float64 {
	if !a.Valid() {
		return 0
	}
	return attributeInfos[a].def
}

// AttributeRange is the range the game clamps an attribute's value to.
func AttributeRange(a registry.Attribute) (lo, hi float64) {
	if !a.Valid() {
		return math.Inf(-1), math.Inf(1)
	}
	return attributeInfos[a].min, attributeInfos[a].max
}

// AttributeSyncable reports whether the server sends the attribute's value
// to clients.
func AttributeSyncable(a registry.Attribute) bool { return a.Valid() && attributeInfos[a].syncable }

// SanitizeAttribute is RangedAttribute.sanitizeValue: NaN becomes the
// minimum and the value is clamped to the attribute's range.
func SanitizeAttribute(a registry.Attribute, v float64) float64 {
	lo, hi := AttributeRange(a)
	if math.IsNaN(v) {
		return lo
	}
	return min(max(v, lo), hi)
}

// AttributeInstance is one attribute of an entity: a base value and the
// modifiers on it, at most one per id.
type AttributeInstance struct {
	Attribute registry.Attribute
	Base      float64
	modifiers []item.AttributeModifier
}

// ErrAlreadyPresent is azalea's AlreadyPresentError, from TryInsert.
var ErrAlreadyPresent = errors.New("a modifier with this id is already present")

func NewAttributeInstance(a registry.Attribute, base float64) AttributeInstance {
	return AttributeInstance{Attribute: a, Base: base}
}

// Calculate is the attribute's value as the game's
// AttributeInstance.calculateValue has it: the base plus every add_value
// modifier, plus that sum times each add_multiplied_base amount, times one
// plus each add_multiplied_total amount, clamped to the attribute's range.
// azalea adds the modifiers in hash map order and multiplies the bare base,
// which agrees whenever an attribute has no add_value modifier next to a
// multiplying one.
func (a *AttributeInstance) Calculate() float64 {
	base := a.Base
	for _, m := range a.modifiers {
		if m.Operation == core.AddValue {
			base += m.Amount
		}
	}
	total := base
	for _, m := range a.modifiers {
		if m.Operation == core.AddMultipliedBase {
			total += float64(base * m.Amount)
		}
	}
	for _, m := range a.modifiers {
		if m.Operation == core.AddMultipliedTotal {
			total = float64(total * (1 + m.Amount))
		}
	}
	return SanitizeAttribute(a.Attribute, total)
}

func (a *AttributeInstance) find(id core.Identifier) int {
	return slices.IndexFunc(a.modifiers, func(m item.AttributeModifier) bool { return m.ID == id })
}

// Insert adds a modifier, replacing the one with the same id, and returns
// the replaced one.
func (a *AttributeInstance) Insert(m item.AttributeModifier) (item.AttributeModifier, bool) {
	if i := a.find(m.ID); i >= 0 {
		prev := a.modifiers[i]
		a.modifiers = slices.Clone(a.modifiers)
		a.modifiers[i] = m
		return prev, true
	}
	a.modifiers = append(slices.Clip(a.modifiers), m)
	return item.AttributeModifier{}, false
}

// TryInsert adds a modifier unless one with its id is there already.
func (a *AttributeInstance) TryInsert(m item.AttributeModifier) error {
	if a.find(m.ID) >= 0 {
		return ErrAlreadyPresent
	}
	a.modifiers = append(slices.Clip(a.modifiers), m)
	return nil
}

// Remove takes off the modifier with the id and returns it.
func (a *AttributeInstance) Remove(id core.Identifier) (item.AttributeModifier, bool) {
	i := a.find(id)
	if i < 0 {
		return item.AttributeModifier{}, false
	}
	prev := a.modifiers[i]
	a.modifiers = slices.Delete(slices.Clone(a.modifiers), i, i+1)
	return prev, true
}

func (a *AttributeInstance) Modifier(id core.Identifier) (item.AttributeModifier, bool) {
	if i := a.find(id); i >= 0 {
		return a.modifiers[i], true
	}
	return item.AttributeModifier{}, false
}

// Modifiers lists the modifiers in the order they were added.
func (a *AttributeInstance) Modifiers() []item.AttributeModifier { return slices.Clone(a.modifiers) }

// ClearModifiers takes every modifier off, as an update_attributes packet
// replaces them.
func (a *AttributeInstance) ClearModifiers() { a.modifiers = nil }

// Attributes is the attributes an entity has, in attribute id order. Copies
// share their instances; Clone makes an independent one.
type Attributes struct {
	instances []AttributeInstance
}

// NewAttributes is the default attributes of an entity type, from the
// game's DefaultAttributes. Entities that are not living have none. azalea
// gives every entity the player's values for the nine attributes it models;
// a player here has the same values for those.
func NewAttributes(kind registry.EntityKind) Attributes {
	if !kind.Valid() {
		return Attributes{}
	}
	set := entityAttributeSets[kind]
	var out Attributes
	for a := range registry.Attribute(registry.NumAttribute) {
		if set.has&(1<<a) != 0 {
			out.instances = append(out.instances, NewAttributeInstance(a, attributeInfos[a].def))
		}
	}
	for _, b := range set.bases {
		if inst, ok := out.Get(b.attribute); ok {
			inst.Base = b.base
		}
	}
	return out
}

func (s *Attributes) index(a registry.Attribute) (int, bool) {
	return slices.BinarySearchFunc(s.instances, a, func(inst AttributeInstance, a registry.Attribute) int {
		return int(inst.Attribute) - int(a)
	})
}

// Get is the instance of an attribute the entity has, to read or change.
func (s *Attributes) Get(a registry.Attribute) (*AttributeInstance, bool) {
	i, ok := s.index(a)
	if !ok {
		return nil, false
	}
	return &s.instances[i], true
}

// Has reports whether the entity has the attribute.
func (s *Attributes) Has(a registry.Attribute) bool {
	_, ok := s.index(a)
	return ok
}

// Ensure is the instance of an attribute, added with the attribute's
// default base when the entity lacks it.
func (s *Attributes) Ensure(a registry.Attribute) *AttributeInstance {
	i, ok := s.index(a)
	if !ok {
		s.instances = slices.Insert(slices.Clip(s.instances), i, NewAttributeInstance(a, AttributeDefault(a)))
	}
	return &s.instances[i]
}

// Value is the attribute's calculated value, or its default when the entity
// lacks it.
func (s *Attributes) Value(a registry.Attribute) float64 {
	if inst, ok := s.Get(a); ok {
		return inst.Calculate()
	}
	return AttributeDefault(a)
}

// All lists the instances in attribute id order.
func (s *Attributes) All() []AttributeInstance { return slices.Clone(s.instances) }

// Clone is a copy whose instances can change independently.
func (s Attributes) Clone() Attributes {
	return Attributes{instances: slices.Clone(s.instances)}
}

func SprintingModifier() item.AttributeModifier {
	return item.AttributeModifier{ID: core.NewIdentifier("sprinting"), Amount: float64(float32(0.3)), Operation: core.AddMultipliedTotal}
}

func CreativeBlockInteractionRangeModifier() item.AttributeModifier {
	return item.AttributeModifier{ID: core.NewIdentifier("creative_mode_block_range"), Amount: 0.5, Operation: core.AddValue}
}

func CreativeEntityInteractionRangeModifier() item.AttributeModifier {
	return item.AttributeModifier{ID: core.NewIdentifier("creative_mode_entity_range"), Amount: 2, Operation: core.AddValue}
}
