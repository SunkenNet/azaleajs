package mesh

import (
	"azaleajs/internal/block"
	"azaleajs/internal/registry"
)

type tintProvider uint8

const (
	tintNone tintProvider = iota
	tintGrass
	tintDoublePlant
	tintFoliage
	tintBirch
	tintSpruce
	tintWater
	tintRedstone
	tintPumpkinStem
	tintMelonStem
	tintAttachedStem
	tintLilyPad
)

var tintProviders = buildTintProviders()

func buildTintProviders() []tintProvider {
	table := make([]tintProvider, registry.NumBlockKind)
	register := func(p tintProvider, kinds ...registry.BlockKind) {
		for _, k := range kinds {
			table[k] = p
		}
	}
	register(tintGrass, registry.BlockKindGrassBlock, registry.BlockKindFern, registry.BlockKindShortGrass,
		registry.BlockKindSugarCane)
	register(tintDoublePlant, registry.BlockKindTallGrass, registry.BlockKindLargeFern)
	register(tintFoliage, registry.BlockKindOakLeaves, registry.BlockKindJungleLeaves, registry.BlockKindAcaciaLeaves,
		registry.BlockKindDarkOakLeaves, registry.BlockKindVine, registry.BlockKindMangroveLeaves)
	register(tintBirch, registry.BlockKindBirchLeaves)
	register(tintSpruce, registry.BlockKindSpruceLeaves)
	register(tintWater, registry.BlockKindWater, registry.BlockKindBubbleColumn)
	register(tintRedstone, registry.BlockKindRedstoneWire)
	register(tintPumpkinStem, registry.BlockKindPumpkinStem)
	register(tintMelonStem, registry.BlockKindMelonStem)
	register(tintAttachedStem, registry.BlockKindAttachedPumpkinStem, registry.BlockKindAttachedMelonStem)
	register(tintLilyPad, registry.BlockKindLilyPad)
	return table
}

func providerOf(kind registry.BlockKind) tintProvider {
	if !kind.Valid() {
		return tintNone
	}
	return tintProviders[kind]
}

var white = [3]float32{1, 1, 1}

type colorContext struct {
	section *LocalSection
	biomes  []BiomeElement
	assets  *BlockAssets
}

func (c *colorContext) color(state block.State, provider tintProvider, x, y, z int, tintIndex int32) [3]float32 {
	switch provider {
	case tintNone:
		return white
	case tintRedstone:
		return colorForPower(propertyInt(state, "power"))
	case tintPumpkinStem, tintMelonStem:
		age := propertyInt(state, "age")
		return rgbColor(age*32, 255-age*8, age*4)
	}
	if tintIndex == -1 {
		return white
	}
	switch provider {
	case tintGrass:
		return c.grassColor(c.biomeAt(x, y, z))
	case tintDoublePlant:
		if half, ok := propertyValue(state, "half"); ok && half == "upper" && y > 0 {
			y--
		}
		return c.grassColor(c.biomeAt(x, y, z))
	case tintFoliage:
		return c.foliageColor(c.biomeAt(x, y, z))
	case tintBirch:
		return intColorToRGB(-8345771)
	case tintSpruce:
		return intColorToRGB(-10380959)
	case tintWater:
		return c.waterColor(c.biomeAt(x, y, z))
	case tintAttachedStem:
		return intColorToRGB(-2046180)
	case tintLilyPad:
		return intColorToRGB(-14647248)
	}
	return white
}

func propertyInt(state block.State, name string) int {
	p, ok := block.PropertyOf(state.Block(), name)
	if !ok {
		return 0
	}
	value, _ := state.Int(p)
	return value
}

func propertyValue(state block.State, name string) (string, bool) {
	p, ok := block.PropertyOf(state.Block(), name)
	if !ok {
		return "", false
	}
	return state.ValueName(p)
}

// own is a local coordinate, which has a block of the neighbours at each end, as one inside the section.
func own(v int) int { return min(max(v-1, 0), 15) }

func (c *colorContext) biomeAt(x, y, z int) *BiomeElement {
	biome := int(c.section.biomes[own(x)][own(y)][own(z)])
	if biome >= len(c.biomes) {
		return nil
	}
	return &c.biomes[biome]
}

func (c *colorContext) grassColor(biome *BiomeElement) [3]float32 {
	if biome == nil {
		return white
	}
	if biome.GrassColor != nil {
		return intColorToRGB(*biome.GrassColor)
	}
	if rgb, ok := c.assets.SampleGrass(float64(clamp01(biome.Temperature)), float64(clamp01(biome.Downfall))); ok {
		return rgb
	}
	return white
}

func (c *colorContext) foliageColor(biome *BiomeElement) [3]float32 {
	if biome == nil {
		return [3]float32{0.2, 0.6, 0.2}
	}
	if biome.FoliageColor != nil {
		return intColorToRGB(*biome.FoliageColor)
	}
	t, d := float64(clamp01(biome.Temperature)), float64(clamp01(biome.Downfall))
	if rgb, ok := c.assets.SampleFoliage(t, d); ok {
		return rgb
	}
	cold := float32(1 - t)
	dry := float32(1 - d)
	return [3]float32{0.1 + float32(dry*0.5), 0.5 + float32(float32(d)*0.4), 0.1 + float32(cold*0.2)}
}

func (c *colorContext) waterColor(biome *BiomeElement) [3]float32 {
	if biome == nil {
		return [3]float32{0.2, 0.4, 0.8}
	}
	return intColorToRGB(biome.WaterColor)
}

func intColorToRGB(c int32) [3]float32 {
	return [3]float32{float32((c>>16)&0xff) / 255, float32((c>>8)&0xff) / 255, float32(c&0xff) / 255}
}

func colorForPower(power int) [3]float32 {
	r := float32(0.3125)
	if power != 0 {
		r = float32(float32(power)/15*0.6875) + 0.3125
	}
	return [3]float32{r, 0, 0}
}

func rgbColor(r, g, b int) [3]float32 {
	return [3]float32{float32(min(max(r, 0), 255)) / 255, float32(min(max(g, 0), 255)) / 255,
		float32(min(max(b, 0), 255)) / 255}
}
