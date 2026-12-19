package assets

import (
	"testing"

	"azaleajs/internal/block"
	"azaleajs/internal/registry"
)

func TestDeserializeBlockModels(t *testing.T) {
	torch, err := ParseRawBlockModel([]byte(`{
   "ambientocclusion": false,
   "textures": {
       "particle": "#torch"
   },
   "elements": [
       {   "from": [ 7, 0, 7 ],
           "to": [ 9, 10, 9 ],
           "shade": false,
           "faces": {
               "down": { "uv": [ 7, 13, 9, 15 ], "texture": "#torch" },
               "up":   { "uv": [ 7,  6, 9,  8 ], "texture": "#torch" }
           }
       },
       {   "from": [ 7, 0, 0 ],
           "to": [ 9, 16, 16 ],
           "shade": false,
           "faces": {
               "west": { "uv": [ 0, 0, 16, 16 ], "texture": "#torch" },
               "east": { "uv": [ 0, 0, 16, 16 ], "texture": "#torch" }
           }
       },
       {   "from": [ 0, 0, 7 ],
           "to": [ 16, 16, 9 ],
           "shade": false,
           "faces": {
               "north": { "uv": [ 0, 0, 16, 16 ], "texture": "#torch" },
               "south": { "uv": [ 0, 0, 16, 16 ], "texture": "#torch" }
           }
       }
   ]
}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(torch.Elements) != 3 || torch.AmbientOcclusion == nil || *torch.AmbientOcclusion {
		t.Fatalf("torch %+v", torch)
	}
	first := torch.Elements[0]
	if first.From != [3]float32{7, 0, 7} || first.To != [3]float32{9, 10, 9} || first.Shade {
		t.Errorf("element %+v", first)
	}
	if first.Faces.Down == nil || *first.Faces.Down.UV != [4]float32{7, 13, 9, 15} || first.Faces.Down.TintIndex != -1 ||
		first.Faces.North != nil {
		t.Errorf("faces %+v", first.Faces)
	}

	display, err := ParseRawBlockModel([]byte(`{
    "gui_light": "side",
    "display": {
        "gui": {
            "rotation": [ 30, 225, 0 ],
            "translation": [ 0, 0, 0],
            "scale":[ 0.625, 0.625, 0.625 ]
        }
    }
}`))
	if err != nil {
		t.Fatal(err)
	}
	if display.Elements != nil || display.Parent != nil {
		t.Errorf("display %+v", display)
	}

	if _, err := ParseRawBlockModel([]byte(`{"elements": [{"from": [0, 0, 0], "to": [1, 1, 1]}]}`)); err == nil ||
		err.Error() != "missing field `faces`" {
		t.Errorf("err %v", err)
	}
}

func TestResolveBlockModelInheritsFromParents(t *testing.T) {
	parent, err := ParseRawBlockModel([]byte(`{"ambientocclusion": false, "textures": {"particle": "#all", "all": "x"},
		"elements": [{"from": [0, 0, 0], "to": [16, 16, 16], "rotation": {"origin": [8, 8, 8], "axis": "y", "angle": 45},
		"faces": {"up": {"texture": "#all", "tintindex": 0, "rotation": 90}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	child, err := ParseRawBlockModel([]byte(`{"parent": "minecraft:block/parent", "textures": {"all": {"sprite": "minecraft:block/stone"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]RawBlockModel{"block/parent": parent, "block/child": child}
	model := ResolveBlockModel(child, all)
	if model.AmbientOcclusion || len(model.Elements) != 1 {
		t.Fatalf("model %+v", model)
	}
	rotation := model.Elements[0].Rotation
	if rotation == nil || *rotation.Axis != AxisY || *rotation.Angle != 45 || rotation.Origin != [3]float32{8, 8, 8} {
		t.Errorf("rotation %+v", rotation)
	}
	up := model.Elements[0].Faces.Up
	if up.TintIndex != 0 || up.Rotation != 90 {
		t.Errorf("up %+v", up)
	}
	if name, ok := model.ResolveTexture("#particle"); !ok || name != "block/stone" {
		t.Errorf("particle %q %v", name, ok)
	}
	if _, ok := model.ResolveTexture("#missing"); ok {
		t.Error("resolved a missing reference")
	}
}

func TestDeserializeBlockStates(t *testing.T) {
	grass, err := ParseBlockRenderState([]byte(`{
    "variants": {
        "snowy=false": [
            { "model": "block/grass_block" },
            { "model": "block/grass_block", "y": 90 },
            { "model": "block/grass_block", "y": 180 },
            { "model": "block/grass_block", "y": 270 }
        ],
        "snowy=true":  { "model": "block/grass_block_snow" }
    }
}`))
	if err != nil {
		t.Fatal(err)
	}
	if grass.IsMultipart || len(grass.Variants) != 2 || grass.Variants[0].States != "snowy=false" ||
		len(grass.Variants[0].Variant) != 4 || grass.Variants[0].Variant[1].YRotation != 90 ||
		grass.Variants[1].Variant[0].Model != "block/grass_block_snow" {
		t.Fatalf("grass %+v", grass)
	}
	snowy := block.Default(registry.BlockKindGrassBlock)
	if value, ok := StateProperty(snowy, "snowy"); !ok || value != "false" {
		t.Fatalf("snowy %q", value)
	}
	if chosen, ok := chooseVariant(grass.Variants, snowy); !ok || len(chosen) != 4 {
		t.Errorf("chosen %+v", chosen)
	}

	fence, err := ParseBlockRenderState([]byte(`{"multipart": [
		{"apply": {"model": "block/oak_fence_post"}},
		{"when": {"north": "true"}, "apply": {"model": "block/oak_fence_side", "uvlock": true}},
		{"when": {"OR": [{"east": "true"}, {"west": "true|false"}]}, "apply": {"model": "block/oak_fence_side", "y": 90}},
		{"when": {"AND": [{"east": "true"}, {"west": "true"}]}, "apply": [{"model": "block/oak_fence_side", "y": 180}]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !fence.IsMultipart || len(fence.Multipart) != 4 || fence.Multipart[0].When != nil ||
		fence.Multipart[1].When.Kind != CaseDirect || fence.Multipart[2].When.Kind != CaseOr ||
		fence.Multipart[3].When.Kind != CaseAnd || !fence.Multipart[1].Apply[0].UVLock {
		t.Fatalf("fence %+v", fence)
	}
	post := block.Default(registry.BlockKindOakFence)
	matched := []bool{}
	for _, c := range fence.Multipart[1:] {
		matched = append(matched, c.When.Matches(post))
	}
	if matched[0] || !matched[1] || matched[2] {
		t.Errorf("matched %v", matched)
	}
}

func TestDeserializeSpriteAtlasSources(t *testing.T) {
	atlas, err := ParseSpriteAtlas([]byte(`{"sources": [
		{"type": "directory", "source": "block", "prefix": "block/"},
		{"type": "minecraft:single", "resource": "item/apple", "sprite": "item/custom_apple"},
		{"type": "filter", "pattern": {"namespace": "minecraft", "path": "block/.*"}},
		{"type": "unstitch", "resource": "font/ascii", "divisor_x": 16.0, "divisor_y": 16.0,
			"regions": [{"sprite": "font/space", "x": 0.0, "y": 0.0, "width": 4.0, "height": 8.0}]},
		{"type": "paletted_permutations", "textures": ["block/leather_boots"],
			"palette_key": "colormap/color_palettes/leather_armor_color_key",
			"permutations": {"overlay": "colormap/color_palettes/leather_armor_color"}},
		{"type": "filter", "pattern": {}}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	sources := atlas.Sources
	if len(sources) != 6 {
		t.Fatalf("sources %+v", sources)
	}
	if s := sources[0]; s.Kind != SourceDirectory || s.Source != "block" || s.Prefix != "block/" {
		t.Errorf("directory %+v", s)
	}
	if s := sources[1]; s.Kind != SourceSingle || s.Resource != "item/apple" || *s.Sprite != "item/custom_apple" {
		t.Errorf("single %+v", s)
	}
	if s := sources[2]; s.Kind != SourceFilter || *s.PatternNamespace != "minecraft" || *s.PatternPath != "block/.*" {
		t.Errorf("filter %+v", s)
	}
	if s := sources[3]; s.Kind != SourceUnstitch || s.Resource != "font/ascii" {
		t.Errorf("unstitch %+v", s)
	}
	if s := sources[4]; s.Kind != SourcePalettedPermutations || s.Separator != "_" || len(s.Textures) != 1 ||
		s.PaletteKey != "colormap/color_palettes/leather_armor_color_key" ||
		s.Permutations["overlay"] != "colormap/color_palettes/leather_armor_color" {
		t.Errorf("paletted permutations %+v", s)
	}
	if s := sources[5]; s.Kind != SourceFilter || s.PatternPath != nil {
		t.Errorf("empty filter %+v", s)
	}
}

func TestAnimationSizeIsSquareWithoutTopLevelFields(t *testing.T) {
	width := uint32(8)
	cases := []struct {
		animation Animation
		want      [2]uint32
	}{
		{Animation{}, [2]uint32{16, 16}},
		{Animation{Width: &width}, [2]uint32{8, 8}},
		{Animation{Height: &width}, [2]uint32{8, 8}},
	}
	for _, c := range cases {
		if w, h := c.animation.Size(16, 64); [2]uint32{w, h} != c.want {
			t.Errorf("%+v: %d x %d", c.animation, w, h)
		}
	}
}
