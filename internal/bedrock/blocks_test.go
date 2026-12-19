package bedrock

import (
	"image"
	"image/color"
	"testing"
)

func stripes(w int, colors ...color.NRGBA) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, w, w*len(colors)))
	for f, c := range colors {
		for y := f * w; y < (f+1)*w; y++ {
			for x := range w {
				im.SetNRGBA(x, y, c)
			}
		}
	}
	return pngBytes(im)
}

func blockPack(prefix string) map[string][]byte {
	return map[string][]byte{
		"blocks.json": []byte(`{"format_version":[1,1,0],"minecraft:stone":{"textures":"` + prefix + `_glow"},
			"bricks":{"textures":{"up":"` + prefix + `_top","side":"` + prefix + `_wall"}},"tall_grass":{"textures":"` + prefix + `_wall"}}`),
		"textures/terrain_texture.json": []byte(`{"texture_name":"atlas.terrain","texture_data":{
			"` + prefix + `_glow":{"textures":"textures/blocks/` + prefix + `_glow"},
			"` + prefix + `_top":{"textures":["textures/blocks/` + prefix + `_top"]},
			"` + prefix + `_wall":{"textures":{"variations":[{"path":"textures/blocks/` + prefix + `_wall","weight":2}]}}}}`),
		"textures/flipbook_textures.json":         []byte(`[{"flipbook_texture":"textures/blocks/` + prefix + `_glow","atlas_tile":"` + prefix + `_glow","ticks_per_frame":4,"frames":[0,2,1]}]`),
		"textures/blocks/" + prefix + "_glow.png": stripes(4, color.NRGBA{200, 0, 0, 255}, color.NRGBA{0, 200, 0, 255}, color.NRGBA{0, 0, 200, 255}),
		"textures/blocks/" + prefix + "_top.png":  stripes(2, color.NRGBA{255, 255, 255, 255}),
		"textures/blocks/" + prefix + "_wall.png": stripes(2, color.NRGBA{40, 80, 120, 255}),
	}
}

func TestBlockTexturesAndFlipbooks(t *testing.T) {
	for _, prefix := range []string{"lab", "kit"} {
		a := loadAssets([]layer{{name: prefix, files: blockPack(prefix)}})
		if len(a.problems) > 0 {
			t.Fatal(prefix, a.problems)
		}
		for _, c := range []struct {
			tick uint64
			want uint32
		}{{0, 0xc80000}, {4, 0x0000c8}, {8, 0x00c800}, {12, 0xc80000}, {2, 0x640064}} {
			if got, ok := a.blockColor("stone", c.tick); !ok || got != c.want {
				t.Fatalf("%s stone at tick %d: %06x, want %06x", prefix, c.tick, got, c.want)
			}
		}
		if got, _ := a.blockColor("minecraft:bricks", 0); got != 0x285078 {
			t.Fatalf("%s bricks use the side texture: %06x", prefix, got)
		}
		if _, ok := a.blockColor("dirt", 0); ok {
			t.Fatal(prefix, "an untextured block took a pack colour")
		}
		s := &session{assets: a}
		s.names = []string{"air", "stone", "tall_grass", "dirt"}
		s.tick = 4
		colors := s.blockColors()
		if colors[0] != 0 || colors[1] != 0x0000c8 || colors[2] != 0 || colors[3] != materialColor("dirt") {
			t.Fatalf("%s palette colours %06x", prefix, colors)
		}
	}
}

func TestBlockTexturesMergeAcrossPacks(t *testing.T) {
	top := map[string][]byte{
		"blocks.json":                   []byte(`{"dirt":{"textures":"over_dirt"}}`),
		"textures/terrain_texture.json": []byte(`{"texture_data":{"over_dirt":{"textures":"textures/blocks/over_dirt"},"lab_wall":{"textures":"textures/blocks/over_dirt"}}}`),
		"textures/blocks/over_dirt.png": stripes(2, color.NRGBA{10, 20, 30, 255}),
	}
	a := loadAssets([]layer{{name: "top", files: top}, {name: "base", files: blockPack("lab")}})
	if len(a.problems) > 0 {
		t.Fatal(a.problems)
	}
	if got, ok := a.blockColor("dirt", 0); !ok || got != 0x0a141e {
		t.Fatalf("top pack's block missing: %06x", got)
	}
	if got, ok := a.blockColor("stone", 0); !ok || got != 0xc80000 {
		t.Fatalf("lower pack's block lost in the merge: %06x", got)
	}
	if got, _ := a.blockColor("bricks", 0); got != 0x0a141e {
		t.Fatalf("higher pack's alias should win: %06x", got)
	}
}

func TestBlockTextureValidation(t *testing.T) {
	for name, files := range map[string]map[string][]byte{
		"zero ticks":  {"textures/flipbook_textures.json": []byte(`[{"flipbook_texture":"t","atlas_tile":"a","ticks_per_frame":0}]`)},
		"no tile":     {"textures/flipbook_textures.json": []byte(`[{"flipbook_texture":"t"}]`)},
		"bad faces":   {"blocks.json": []byte(`{"stone":{"textures":[1,2]}}`)},
		"empty list":  {"textures/terrain_texture.json": []byte(`{"texture_data":{"a":{"textures":[]}}}`)},
		"no path":     {"textures/terrain_texture.json": []byte(`{"texture_data":{"a":{"textures":{"overlay_color":"#fff"}}}}`)},
		"bad frames":  {"textures/flipbook_textures.json": []byte(`[{"flipbook_texture":"t","atlas_tile":"a","frames":[-1]}]`)},
		"broken json": {"blocks.json": []byte(`{`)},
	} {
		if a := loadAssets([]layer{{name: "p", files: files}}); len(a.problems) != 1 {
			t.Errorf("%s: %v", name, a.problems)
		}
	}
	a := loadAssets([]layer{{name: "p", files: map[string][]byte{
		"blocks.json":                   []byte(`{"stone":{"textures":"gone"}}`),
		"textures/terrain_texture.json": []byte(`{"texture_data":{"gone":{"textures":"textures/blocks/gone"}}}`),
	}}})
	if _, ok := a.blockColor("stone", 0); ok || len(a.problems) != 1 {
		t.Fatal("missing texture file should fall back with a problem", a.problems)
	}
}
