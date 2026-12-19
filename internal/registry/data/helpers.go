package data

import (
	"fmt"

	"azaleajs/internal/core"
	"azaleajs/internal/core/codec"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// decodeStruct decodes into *out, then gives it, so that fields reading into
// it are done before it is copied.
func decodeStruct[T any](out *T, tag nbt.Tag, ctx codec.Ctx, fields ...codec.Field) (T, error) {
	s := codec.Struct{Fields: fields}
	err := s.Decode(tag, ctx)
	return *out, err
}

// decodeVariant decodes a variant of an enum tagged by "type", whose tag
// Tagged has already read.
func decodeVariant[T any](out *T, tag nbt.Tag, ctx codec.Ctx, allowUnknownKeys bool, fields ...codec.Field) (T, error) {
	s := codec.Struct{Fields: append([]codec.Field{codec.Tag("type")}, fields...), AllowUnknownKeys: allowUnknownKeys}
	err := s.Decode(tag, ctx)
	return *out, err
}

func decodeAnyMap(tag nbt.Tag, ctx codec.Ctx) (struct{}, error) {
	s := codec.Struct{AllowUnknownKeys: true}
	return struct{}{}, s.Decode(tag, ctx)
}

// snakeCase reads a unit-only enum written as its variant's name.
func snakeCase[T ~uint8 | ~int32](names ...string) codec.Decoder[T] {
	return func(tag nbt.Tag, ctx codec.Ctx) (T, error) {
		s, err := codec.String(tag, ctx)
		if err != nil {
			return 0, err
		}
		for i, name := range names {
			if s == name {
				return T(i), nil
			}
		}
		return 0, fmt.Errorf("invalid variant %s", s)
	}
}

func decodeVec3(tag nbt.Tag, ctx codec.Ctx) (core.Vec3, error) {
	v, err := codec.Array(3, codec.Float64)(tag, ctx)
	if err != nil {
		return core.Vec3{}, err
	}
	return core.Vec3{X: v[0], Y: v[1], Z: v[2]}, nil
}

func decodeVec3i(tag nbt.Tag, ctx codec.Ctx) (core.Vec3i, error) {
	v, err := codec.Array(3, codec.Int32)(tag, ctx)
	if err != nil {
		return core.Vec3i{}, err
	}
	return core.Vec3i{X: v[0], Y: v[1], Z: v[2]}, nil
}

func decodeBlockPos(tag nbt.Tag, ctx codec.Ctx) (core.BlockPos, error) {
	v, err := codec.Array(3, codec.Int32)(tag, ctx)
	if err != nil {
		return core.BlockPos{}, err
	}
	return core.BlockPos{X: v[0], Y: v[1], Z: v[2]}, nil
}

// DecodeRgbColor reads a color as an int or as three floats from 0 to 1.
func DecodeRgbColor(tag nbt.Tag, ctx codec.Ctx) (core.RgbColor, error) {
	if v, err := codec.Int32(tag, ctx); err == nil {
		return core.RgbColor(uint32(v)), nil
	}
	v, err := codec.Array(3, codec.Float32)(tag, ctx)
	if err != nil {
		return 0, err
	}
	return core.RgbColorFromFloats(v[0], v[1], v[2]), nil
}

func decodeCustomSound(tag nbt.Tag, ctx codec.Ctx) (core.CustomSound, error) {
	var out core.CustomSound
	return decodeStruct(&out, tag, ctx,
		codec.Required("sound_id", codec.Into(&out.SoundID, codec.Identifier)),
		codec.Required("range", codec.IntoPointer(&out.Range, codec.Float32)),
	)
}

func decodeAttributeModifierOperation(tag nbt.Tag, ctx codec.Ctx) (core.AttributeModifierOperation, error) {
	return snakeCase[core.AttributeModifierOperation]("add_value", "add_multiplied_base", "add_multiplied_total")(tag, ctx)
}

var (
	decodeSoundEvent  = codec.Registry(registry.SoundEventByName)
	decodeGameEvent   = codec.Registry(registry.GameEventByName)
	decodeBlockKind   = codec.Registry(registry.BlockKindByName)
	decodeBlockKinds  = registry.DecodeRegistryHolderSet(registry.BlockKindByName)
	decodeMobEffects  = registry.DecodeRegistryHolderSet(registry.MobEffectByName)
	decodeEntityKinds = registry.DecodeRegistryHolderSet(registry.EntityKindByName)
	decodeStringMap   = codec.MapOf(codec.String, codec.String)
)
