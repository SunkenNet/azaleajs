package mesh

import (
	"strconv"
	"strings"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry/data"
)

type BiomeElement struct {
	Temperature  float32
	Downfall     float32
	WaterColor   int32
	FoliageColor *int32
	GrassColor   *int32
}

func plainsBiome() BiomeElement {
	return BiomeElement{Temperature: 0.8, Downfall: 0.4, WaterColor: 0x3f76e4}
}

func nbtColor(tag nbt.Tag, present bool) (int32, bool) {
	if !present {
		return 0, false
	}
	switch value := tag.(type) {
	case nbt.Int:
		return int32(value), true
	case nbt.Long:
		return int32(value), true
	case nbt.String:
		parsed, err := strconv.ParseInt(strings.TrimLeft(string(value), "#"), 16, 64)
		if err != nil {
			return 0, false
		}
		return int32(parsed), true
	}
	return 0, false
}

func nbtFloat(c nbt.Compound, name string) (float32, bool) {
	tag, ok := c.Get(name)
	if !ok {
		return 0, false
	}
	switch value := tag.(type) {
	case nbt.Float:
		return float32(value), true
	case nbt.Double:
		return float32(value), true
	}
	return 0, false
}

func optionalColor(effects nbt.Compound, hasEffects bool, name string) *int32 {
	if !hasEffects {
		return nil
	}
	color, ok := nbtColor(effects.Get(name))
	if !ok {
		return nil
	}
	return &color
}

func ParseBiome(c nbt.Compound) BiomeElement {
	biome := plainsBiome()
	if t, ok := nbtFloat(c, "temperature"); ok {
		biome.Temperature = t
	}
	if d, ok := nbtFloat(c, "downfall"); ok {
		biome.Downfall = d
	}
	effects, hasEffects := nbt.Lookup[nbt.Compound](c, "effects")
	if hasEffects {
		if water, ok := nbtColor(effects.Get("water_color")); ok {
			biome.WaterColor = water
		}
	}
	biome.FoliageColor = optionalColor(effects, hasEffects, "foliage_color")
	biome.GrassColor = optionalColor(effects, hasEffects, "grass_color")
	return biome
}

func BiomeRegistry(r *data.RegistryHolder) []BiomeElement {
	if r == nil {
		return nil
	}
	registry := r.Extra[core.MinecraftID("worldgen/biome")]
	if registry == nil {
		return nil
	}
	out := make([]BiomeElement, 0, registry.Len())
	for _, compound := range registry.All() {
		out = append(out, ParseBiome(compound))
	}
	return out
}
