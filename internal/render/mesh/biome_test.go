package mesh

import (
	"testing"

	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry/data"
)

func TestParseBiome(t *testing.T) {
	parsed := ParseBiome(nbt.Compound{
		{Name: "temperature", Value: nbt.Float(0.5)},
		{Name: "downfall", Value: nbt.Double(0.8)},
		{Name: "effects", Value: nbt.Compound{
			{Name: "water_color", Value: nbt.Int(0x3f76e4)},
			{Name: "grass_color", Value: nbt.String("#91bd59")},
			{Name: "foliage_color", Value: nbt.Long(0x1abf2c)},
		}},
	})
	if parsed.Temperature != 0.5 || parsed.Downfall != 0.8 || parsed.WaterColor != 0x3f76e4 {
		t.Errorf("%+v", parsed)
	}
	if parsed.GrassColor == nil || *parsed.GrassColor != 0x91bd59 || parsed.FoliageColor == nil || *parsed.FoliageColor != 0x1abf2c {
		t.Errorf("colours %v %v", parsed.GrassColor, parsed.FoliageColor)
	}

	defaults := ParseBiome(nbt.Compound{
		{Name: "temperature", Value: nbt.Int(2)},
		{Name: "effects", Value: nbt.Compound{{Name: "grass_color", Value: nbt.String("not hex")}}},
	})
	if defaults.Temperature != 0.8 || defaults.Downfall != 0.4 || defaults.WaterColor != 0x3f76e4 ||
		defaults.GrassColor != nil || defaults.FoliageColor != nil {
		t.Errorf("defaults %+v", defaults)
	}

	negative := ParseBiome(nbt.Compound{{Name: "effects", Value: nbt.Compound{{Name: "water_color", Value: nbt.String("##ffffffff")}}}})
	if negative.WaterColor != -1 {
		t.Errorf("wrapped colour %d", negative.WaterColor)
	}
}

func TestBiomeRegistryOrder(t *testing.T) {
	if BiomeRegistry(nil) != nil || BiomeRegistry(&data.RegistryHolder{}) != nil {
		t.Error("missing registry")
	}
	biomes := &data.RegistryType[nbt.Compound]{}
	biomes.Insert(core.MinecraftID("plains"), nbt.Compound{{Name: "temperature", Value: nbt.Float(0.8)}})
	biomes.Insert(core.MinecraftID("snowy_plains"), nbt.Compound{{Name: "temperature", Value: nbt.Float(0)}})
	holder := &data.RegistryHolder{Extra: map[core.Identifier]*data.RegistryType[nbt.Compound]{
		core.NewIdentifier("minecraft:worldgen/biome"): biomes,
	}}
	got := BiomeRegistry(holder)
	if len(got) != 2 || got[0].Temperature != 0.8 || got[1].Temperature != 0 {
		t.Errorf("%+v", got)
	}
}

func TestBlockColors(t *testing.T) {
	a := &BlockAssets{Grass: gradientImage(7)}
	section := NewLocalSection(core.ChunkSectionPos{})
	section.SetBiome(0, 0, 0, 1)
	grass := int32(0x112233)
	plainsGrass, _ := a.SampleGrass(float64(float32(0.8)), float64(float32(0.4)))
	if plainsGrass != [3]float32{50.0 / 255, 173.0 / 255, 7.0 / 255} {
		t.Errorf("plains grass %v", plainsGrass)
	}
	c := colorContext{section: section, assets: a, biomes: []BiomeElement{
		plainsBiome(),
		{Temperature: 1, Downfall: 0, WaterColor: 0x445566, GrassColor: &grass},
	}}
	cases := []struct {
		name  string
		color [3]float32
		want  [3]float32
	}{
		{"untinted", c.color(stone, providerOf(stone.Block()), 1, 1, 1, 0), white},
		{"grass from biome", c.color(stone, tintGrass, 1, 1, 1, 0), intColorToRGB(grass)},
		{"grass index -1", c.color(stone, tintGrass, 1, 1, 1, -1), white},
		{"grass from colormap", c.color(stone, tintGrass, 5, 1, 1, 0), plainsGrass},
		{"water", c.color(water, tintWater, 1, 1, 1, 0), intColorToRGB(0x445566)},
		{"birch", c.color(stone, tintBirch, 1, 1, 1, 0), intColorToRGB(-8345771)},
		{"lily pad", c.color(stone, tintLilyPad, 1, 1, 1, 0), intColorToRGB(-14647248)},
		{"redstone off", c.color(stone, tintRedstone, 1, 1, 1, -1), [3]float32{0.3125, 0, 0}},
		{"stem age 0", c.color(stone, tintPumpkinStem, 1, 1, 1, -1), [3]float32{0, 1, 0}},
	}
	for _, tc := range cases {
		if tc.color != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, tc.color, tc.want)
		}
	}
	if got := colorForPower(15); got != [3]float32{1, 0, 0} {
		t.Errorf("power 15 %v", got)
	}
	if got := rgbColor(7*32, 255-7*8, 7*4); got != [3]float32{224.0 / 255, 199.0 / 255, 28.0 / 255} {
		t.Errorf("stem age 7 %v", got)
	}
	if biomeCell(0) != 0 || biomeCell(1) != 0 || biomeCell(5) != 1 || biomeCell(16) != 3 || biomeCell(17) != 3 {
		t.Error("biomeCell")
	}
}
