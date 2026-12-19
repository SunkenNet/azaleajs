package data

import (
	"fmt"
	"math"

	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// LevelBasedValue is a number that depends on an enchantment's level.
type LevelBasedValue interface {
	Calculate(level int32) float32
}

type (
	LevelConstant float32
	LevelExponent struct{ Base, Power LevelBasedValue }
	LevelLinear   struct{ Base, PerLevelAboveFirst float32 }
	LevelsSquared struct{ Added float32 }
	LevelClamped  struct {
		Value    LevelBasedValue
		Min, Max float32
	}
	LevelFraction struct{ Numerator, Denominator LevelBasedValue }
	LevelLookup   struct {
		Values   []float32
		Fallback LevelBasedValue
	}
)

func (v LevelConstant) Calculate(int32) float32 { return float32(v) }

func (v LevelExponent) Calculate(n int32) float32 {
	return float32(math.Pow(float64(v.Base.Calculate(n)), float64(v.Power.Calculate(n))))
}

func (v LevelLinear) Calculate(n int32) float32 {
	return v.Base + v.PerLevelAboveFirst*float32(n-1)
}

func (v LevelsSquared) Calculate(n int32) float32 { return float32(n*n) + v.Added }

// Calculate clamps as Rust's f32::clamp, which leaves NaN as it is.
func (v LevelClamped) Calculate(n int32) float32 {
	x := v.Value.Calculate(n)
	if x < v.Min {
		return v.Min
	}
	if x > v.Max {
		return v.Max
	}
	return x
}

func (v LevelFraction) Calculate(n int32) float32 {
	d := v.Denominator.Calculate(n)
	if d == 0 {
		return 0
	}
	return v.Numerator.Calculate(n) / d
}

func (v LevelLookup) Calculate(n int32) float32 {
	if i := int64(n) - 1; i >= 0 && i < int64(len(v.Values)) {
		return v.Values[i]
	}
	return v.Fallback.Calculate(n)
}

// DecodeLevelBasedValue reads a number as a constant, or else a value
// dispatched on its "type".
func DecodeLevelBasedValue(tag nbt.Tag, ctx codec.Ctx) (LevelBasedValue, error) {
	c, err1 := codec.Float32(tag, ctx)
	if err1 == nil {
		return LevelConstant(c), nil
	}
	v, err2 := decodeDispatchLevelBasedValue(tag, ctx)
	if err2 == nil {
		return v, nil
	}
	return nil, &codec.NoVariantError{Variants: []string{"Constant", "Dispatch"}, Errors: []error{err1, err2}}
}

var decodeLevelBasedValueKind = codec.Registry(registry.EnchantmentLevelBasedValueKindByName)

func decodeDispatchLevelBasedValue(tag nbt.Tag, ctx codec.Ctx) (LevelBasedValue, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeLevelBasedValueKind)
	if err != nil {
		return nil, err
	}
	value := func(dst *LevelBasedValue) func(nbt.Tag, codec.Ctx) error {
		return codec.Into(dst, DecodeLevelBasedValue)
	}
	switch kind {
	case registry.EnchantmentLevelBasedValueKindExponent:
		var v LevelExponent
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("base", value(&v.Base)),
			codec.Required("power", value(&v.Power)))
	case registry.EnchantmentLevelBasedValueKindLinear:
		var v LevelLinear
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("base", codec.Into(&v.Base, codec.Float32)),
			codec.Required("per_level_above_first", codec.Into(&v.PerLevelAboveFirst, codec.Float32)))
	case registry.EnchantmentLevelBasedValueKindLevelsSquared:
		var v LevelsSquared
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("added", codec.Into(&v.Added, codec.Float32)))
	case registry.EnchantmentLevelBasedValueKindClamped:
		var v LevelClamped
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("value", value(&v.Value)),
			codec.Required("min", codec.Into(&v.Min, codec.Float32)),
			codec.Required("max", codec.Into(&v.Max, codec.Float32)))
	case registry.EnchantmentLevelBasedValueKindFraction:
		var v LevelFraction
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("numerator", value(&v.Numerator)),
			codec.Required("denominator", value(&v.Denominator)))
	case registry.EnchantmentLevelBasedValueKindLookup:
		var v LevelLookup
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("values", codec.Into(&v.Values, codec.ListOf(codec.Float32))),
			codec.Required("fallback", value(&v.Fallback)))
	}
	return nil, fmt.Errorf("unsupported level based value type %s", kind)
}

// ValueEffect changes a number an enchantment affects.
type ValueEffect interface {
	Kind() registry.EnchantmentValueEffectKind
}

type (
	ValueSet            struct{ Value LevelBasedValue }
	ValueAdd            struct{ Value LevelBasedValue }
	ValueMultiply       struct{ Factor LevelBasedValue }
	ValueRemoveBinomial struct{ Chance LevelBasedValue }
	ValueAllOf          struct{ Effects []ValueEffect }
	ValueExponential    struct{ Base, Exponent LevelBasedValue }
)

func (ValueSet) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindSet
}

func (ValueAdd) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindAdd
}

func (ValueMultiply) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindMultiply
}

func (ValueRemoveBinomial) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindRemoveBinomial
}

func (ValueAllOf) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindAllOf
}

func (ValueExponential) Kind() registry.EnchantmentValueEffectKind {
	return registry.EnchantmentValueEffectKindExponential
}

var decodeValueEffectKind = codec.Registry(registry.EnchantmentValueEffectKindByName)

func DecodeValueEffect(tag nbt.Tag, ctx codec.Ctx) (ValueEffect, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeValueEffectKind)
	if err != nil {
		return nil, err
	}
	value := func(dst *LevelBasedValue) func(nbt.Tag, codec.Ctx) error {
		return codec.Into(dst, DecodeLevelBasedValue)
	}
	switch kind {
	case registry.EnchantmentValueEffectKindSet:
		var v ValueSet
		return decodeVariant(&v, tag, ctx, false, codec.Required("value", value(&v.Value)))
	case registry.EnchantmentValueEffectKindAdd:
		var v ValueAdd
		return decodeVariant(&v, tag, ctx, false, codec.Required("value", value(&v.Value)))
	case registry.EnchantmentValueEffectKindMultiply:
		var v ValueMultiply
		return decodeVariant(&v, tag, ctx, false, codec.Required("factor", value(&v.Factor)))
	case registry.EnchantmentValueEffectKindRemoveBinomial:
		var v ValueRemoveBinomial
		return decodeVariant(&v, tag, ctx, false, codec.Required("chance", value(&v.Chance)))
	case registry.EnchantmentValueEffectKindAllOf:
		var v ValueAllOf
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("effects", codec.Into(&v.Effects, codec.ListOf(DecodeValueEffect))))
	case registry.EnchantmentValueEffectKindExponential:
		var v ValueExponential
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("base", value(&v.Base)),
			codec.Required("exponent", value(&v.Exponent)))
	}
	return nil, fmt.Errorf("unsupported value effect type %s", kind)
}

// AttributeEffect is an attribute modifier an enchantment applies.
type AttributeEffect struct {
	ID        core.Identifier
	Attribute registry.Attribute
	Amount    LevelBasedValue
	Operation core.AttributeModifierOperation
}

func DecodeAttributeEffect(tag nbt.Tag, ctx codec.Ctx) (AttributeEffect, error) {
	var out AttributeEffect
	return decodeStruct(&out, tag, ctx,
		codec.Required("id", codec.Into(&out.ID, codec.Identifier)),
		codec.Required("attribute", codec.Into(&out.Attribute, codec.Registry(registry.AttributeByName))),
		codec.Required("amount", codec.Into(&out.Amount, DecodeLevelBasedValue)),
		codec.Required("operation", codec.Into(&out.Operation, decodeAttributeModifierOperation)),
	)
}

// FloatProvider is a random or constant number.
type FloatProvider interface {
	Kind() registry.FloatProviderKind
}

type (
	ConstantFloat      float32
	UniformFloat       struct{ MinInclusive, MaxExclusive float32 }
	ClampedNormalFloat struct{ Mean, Deviation, Min, Max float32 }
	TrapezoidFloat     struct{ Min, Max, Plateau float32 }
)

func (ConstantFloat) Kind() registry.FloatProviderKind { return registry.FloatProviderKindConstant }
func (UniformFloat) Kind() registry.FloatProviderKind  { return registry.FloatProviderKindUniform }
func (ClampedNormalFloat) Kind() registry.FloatProviderKind {
	return registry.FloatProviderKindClampedNormal
}
func (TrapezoidFloat) Kind() registry.FloatProviderKind { return registry.FloatProviderKindTrapezoid }

var decodeFloatProviderKind = codec.Registry(registry.FloatProviderKindByName)

// DecodeFloatProvider reads a number as a constant, or else a provider
// dispatched on its "type", where "constant" is not one.
func DecodeFloatProvider(tag nbt.Tag, ctx codec.Ctx) (FloatProvider, error) {
	c, err1 := codec.Float32(tag, ctx)
	if err1 == nil {
		return ConstantFloat(c), nil
	}
	v, err2 := decodeFloatProviderDispatch(tag, ctx)
	if err2 == nil {
		return v, nil
	}
	return nil, &codec.NoVariantError{Variants: []string{"Constant", "Dispatch"}, Errors: []error{err1, err2}}
}

func decodeFloatProviderDispatch(tag nbt.Tag, ctx codec.Ctx) (FloatProvider, error) {
	kind, err := codec.Tagged(tag, ctx, "type", decodeFloatProviderKind)
	if err != nil {
		return nil, err
	}
	f := func(dst *float32) func(nbt.Tag, codec.Ctx) error { return codec.Into(dst, codec.Float32) }
	switch kind {
	case registry.FloatProviderKindUniform:
		var v UniformFloat
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("min_inclusive", f(&v.MinInclusive)),
			codec.Required("max_exclusive", f(&v.MaxExclusive)))
	case registry.FloatProviderKindClampedNormal:
		var v ClampedNormalFloat
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("mean", f(&v.Mean)),
			codec.Required("deviation", f(&v.Deviation)),
			codec.Required("min", f(&v.Min)),
			codec.Required("max", f(&v.Max)))
	case registry.FloatProviderKindTrapezoid:
		var v TrapezoidFloat
		return decodeVariant(&v, tag, ctx, false,
			codec.Required("min", f(&v.Min)),
			codec.Required("max", f(&v.Max)),
			codec.Required("plateau", f(&v.Plateau)))
	}
	return nil, fmt.Errorf("unsupported float provider type %s", kind)
}
