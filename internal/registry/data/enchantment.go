package data

import (
	"fmt"

	"azaleajs/internal/chat"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// EnchantmentData is an enchantment. Keys azalea does not model are
// ignored.
type EnchantmentData struct {
	Description  chat.FormattedText
	ExclusiveSet registry.HolderSet[Enchantment]
	Effects      Effects
}

// Effects is an enchantment's effects by kind, in the order given.
type Effects []EffectEntry

type EffectEntry struct {
	Kind       registry.EnchantmentEffectComponentKind
	Components EffectComponents
}

func (e Effects) Get(kind registry.EnchantmentEffectComponentKind) (EffectComponents, bool) {
	for _, entry := range e {
		if entry.Kind == kind {
			return entry.Components, true
		}
	}
	return nil, false
}

// EffectsOf gives the effects of a kind as the slice type that kind has.
func EffectsOf[S EffectComponents](e Effects, kind registry.EnchantmentEffectComponentKind) (S, bool) {
	c, ok := e.Get(kind)
	if !ok {
		var zero S
		return zero, false
	}
	s, ok := c.(S)
	return s, ok
}

var (
	decodeEffectComponentKind = codec.Registry(registry.EnchantmentEffectComponentKindByName)
	decodeEnchantments        = registry.DecodeHolderSet(Decode[Enchantment])
)

func decodeFormattedText(tag nbt.Tag, _ codec.Ctx) (chat.FormattedText, error) {
	return chat.FromNBT(tag)
}

// DecodeEffects reads a map of effect kinds to their effects. Any kind that
// fails fails the whole map.
func DecodeEffects(tag nbt.Tag, ctx codec.Ctx) (Effects, error) {
	c, err := codec.Map(tag, ctx)
	if err != nil {
		return nil, err
	}
	var out Effects
	for _, e := range c {
		kind, err := decodeEffectComponentKind(nbt.String(e.Name), ctx)
		if err != nil {
			return nil, err
		}
		components, err := DecodeEffectComponents(kind, e.Value, ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", kind, err)
		}
		replaced := false
		for i := range out {
			if out[i].Kind == kind {
				out[i].Components = components
				replaced = true
			}
		}
		if !replaced {
			out = append(out, EffectEntry{Kind: kind, Components: components})
		}
	}
	return out, nil
}

func DecodeEnchantment(tag nbt.Tag, ctx codec.Ctx) (EnchantmentData, error) {
	var out EnchantmentData
	s := codec.Struct{
		Fields: []codec.Field{
			codec.Required("description", codec.Into(&out.Description, decodeFormattedText)),
			codec.Optional("exclusive_set", codec.Into(&out.ExclusiveSet, decodeEnchantments)),
			codec.Optional("effects", codec.Into(&out.Effects, DecodeEffects)),
		},
		AllowUnknownKeys: true,
	}
	err := s.Decode(tag, ctx)
	return out, err
}
