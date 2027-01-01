package bedrock

import (
	"image/color"
	"math"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

func defaultProperties(name string) (map[string]any, bool) {
	world.DefaultBlockRegistry.Finalize()
	return world.DefaultBlockRegistry.DefaultProperties(name)
}

var sideTiles = map[string][]byte{"up": lettered("U", 0x60c060), "down": lettered("D", 0xc0a060), "north": lettered("N", 0x6080e0),
	"south": lettered("S", 0xe06060), "west": lettered("W", 0xd0d050), "east": lettered("E", 0xb060d0)}

const sidesBlock = `"textures":{"up":"up","down":"down","north":"north","south":"south","west":"west","east":"east"}`

// Every side shows its own texture, upright and not mirrored: the mark at the
// texture's top left is at the top left of the side as one looks at it.
func TestSidesOfABlockShowTheirTextures(t *testing.T) {
	s, _ := joinedSession(t, terrainPack(sideTiles, `{"stone":{`+sidesBlock+`}}`, nil), nil)
	land(s, 2)
	put(t, s, 0, 4, 0, "minecraft:stone", nil)
	center := vec{.5, 4.5, .5}
	for _, c := range []struct {
		side string
		eye  vec
		// right is where the picture's right side points.
		right, up vec
		want      string
	}{
		{"north", vec{.5, 4.5, -2}, vec{-1, 0, 0}, vec{0, 1, 0}, "blue"},
		{"south", vec{.5, 4.5, 3}, vec{1, 0, 0}, vec{0, 1, 0}, "red"},
		{"west", vec{-2, 4.5, .5}, vec{0, 0, 1}, vec{0, 1, 0}, "yellow"},
		{"east", vec{3, 4.5, .5}, vec{0, 0, -1}, vec{0, 1, 0}, ""},
		{"up", vec{.5, 7, .499}, vec{1, 0, 0}, vec{0, 0, -1}, "green"},
	} {
		im, cam := renderAt(s, c.eye, center)
		out := c.eye.Sub(center).Normalize()
		at := func(u, v float32) [3]int {
			return sample(im, center.Add(out.Mul(.5)).Add(c.right.Mul(u)).Add(c.up.Mul(v)), cam)
		}
		if got := dominant(at(-.42, .42)); got != "white" {
			t.Errorf("%s: the mark of the top left is %s", c.side, got)
		}
		if got := dominant(at(.42, .42)); got == "white" {
			t.Errorf("%s is mirrored", c.side)
		}
		if got := dominant(at(.38, -.38)); c.want != "" && got != c.want {
			t.Errorf("%s has the texture of another side: %s", c.side, got)
		}
		picture(t, "side-"+c.side, im)
	}
}

// Blocks without a texture keep their one colour beside others that have one.
func TestUntexturedBlocksKeepTheirColour(t *testing.T) {
	plain, _ := joinedSession(t, nil, nil)
	packed, _ := joinedSession(t, terrainPack(sideTiles, `{"stone":{`+sidesBlock+`}}`, nil), nil)
	for _, s := range []*session{plain, packed} {
		land(s, 2)
		put(t, s, 0, 4, 0, "minecraft:dirt", nil)
	}
	a, _ := renderAt(plain, vec{.5, 4.5, -2}, vec{.5, 4.5, .5})
	b, _ := renderAt(packed, vec{.5, 4.5, -2}, vec{.5, 4.5, .5})
	if string(a.Pix) != string(b.Pix) {
		t.Fatal("dirt changed its look with a pack for stone")
	}
}

const chairGeometry = `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.chair","texture_width":16,"texture_height":16},
	"bones":[{"name":"seat","pivot":[0,0,0],"cubes":[
		{"origin":[-6,6,-6],"size":[12,2,12],"uv":{"up":{"uv":[0,0],"uv_size":[16,16],"material_instance":"cushion"},"down":{"uv":[0,0],"uv_size":[12,12]},"north":{"uv":[0,0],"uv_size":[12,2]},"south":{"uv":[0,0],"uv_size":[12,2]},"east":{"uv":[0,0],"uv_size":[12,2]},"west":{"uv":[0,0],"uv_size":[12,2]}}},
		{"origin":[-6,0,-6],"size":[2,6,2],"uv":[0,0]},{"origin":[4,0,-6],"size":[2,6,2],"uv":[0,0]},{"origin":[-6,0,4],"size":[2,6,2],"uv":[0,0]},{"origin":[4,0,4],"size":[2,6,2],"uv":[0,0]}]},
	{"name":"back","parent":"seat","pivot":[0,8,5],"cubes":[{"origin":[-6,8,4],"size":[12,12,2],"uv":[0,0]}]}]}]}`

func chairBlock() protocol.BlockEntry {
	turn := func(direction string, quarters int32) any {
		return map[string]any{"condition": "q.block_state('minecraft:cardinal_direction') == '" + direction + "'",
			"components": map[string]any{"minecraft:transformation": map[string]any{"RX": int32(0), "RY": quarters, "RZ": int32(0)}}}
	}
	return protocol.BlockEntry{Name: "test:chair", Properties: map[string]any{
		"components": map[string]any{
			"minecraft:geometry": map[string]any{"identifier": "geometry.test.chair"},
			"minecraft:material_instances": map[string]any{"mappings": map[string]any{}, "materials": map[string]any{
				"*":       map[string]any{"texture": "wood", "render_method": "opaque"},
				"cushion": map[string]any{"texture": "north", "render_method": "opaque"}}},
			"minecraft:collision_box": map[string]any{"enabled": uint8(1), "boxes": []any{map[string]any{"minX": float32(2), "minY": float32(0), "minZ": float32(2), "maxX": float32(14), "maxY": float32(8), "maxZ": float32(14)}}},
			"minecraft:selection_box": map[string]any{"enabled": uint8(1), "origin": []any{float32(-6), float32(0), float32(-6)}, "size": []any{float32(12), float32(16), float32(12)}},
		},
		"properties": []any{map[string]any{"name": "test:worn", "enum": []any{uint8(0), uint8(1)}}},
		"traits":     []any{map[string]any{"name": "minecraft:placement_direction", "enabled_states": map[string]any{"cardinal_direction": uint8(1)}}},
		"permutations": []any{turn("west", 1), turn("north", 2), turn("east", 3),
			map[string]any{"condition": "q.block_state('test:worn') == true", "components": map[string]any{
				"minecraft:geometry":      map[string]any{"identifier": "geometry.test.chair", "bone_visibility": map[string]any{"back": uint8(0)}},
				"minecraft:collision_box": map[string]any{"enabled": uint8(0)}}}},
	}}
}

func customBlocks(extra ...protocol.BlockEntry) func(*minecraft.GameData) {
	return func(d *minecraft.GameData) { d.CustomBlocks, d.UseBlockNetworkIDHashes = extra, true }
}

func TestCustomBlockGeometryTurnsWithItsState(t *testing.T) {
	tiles := map[string][]byte{"wood": grain(0xa9774a, 30)}
	for k, v := range sideTiles {
		tiles[k] = v
	}
	s, _ := joinedSession(t, terrainPack(tiles, `{}`, map[string][]byte{"models/blocks/chair.geo.json": []byte(chairGeometry)}), customBlocks(chairBlock()))
	land(s, 2)
	fillBlocks(t, s, [3]int{-8, 3, -8}, [3]int{8, 3, 8}, "minecraft:dirt", nil)
	for i, d := range []string{"south", "west", "north", "east"} {
		put(t, s, i*2-3, 4, 0, "test:chair", map[string]any{"minecraft:cardinal_direction": d})
	}
	put(t, s, 5, 4, 0, "test:chair", map[string]any{"test:worn": uint8(1)})
	im, _ := s.renderAtSize(vec{1, 7, -5}, vec{1, 4.4, .5}, 960, 540)
	picture(t, "blocks-custom-geometry", im)
	if len(s.problemList) > 0 {
		t.Fatal(s.problemList)
	}
	if c := sample(im, vec{1.5, 4.9, .2}, s.viewFor(960, 540, defaults)); c[0] < 90 || c[0] < c[2]+30 {
		t.Error("the chair is lit from around it", c)
	}
	// The back stands at +Z in the file, and turns about the block's middle.
	highest := func(x int) [3]float64 {
		var sum [3]float64
		n := 0.0
		m := s.model(s.block(x, 4, 0))
		for _, q := range m.quads {
			mid := q.corner.Add(q.u.Mul(.5)).Add(q.v.Mul(.5))
			if mid[1] > .8 {
				for k := range 3 {
					sum[k] += float64(mid[k])
				}
				n++
			}
		}
		if n == 0 {
			return sum
		}
		return [3]float64{math.Round(sum[0]/n*4) / 4, 0, math.Round(sum[2]/n*4) / 4}
	}
	want := map[int][3]float64{-3: {.5, 0, .75}, -1: {.75, 0, .5}, 1: {.5, 0, .25}, 3: {.25, 0, .5}}
	for x, at := range want {
		if got := highest(x); got != at {
			t.Errorf("the back of chair %d is at %v, want %v", x, got, at)
		}
	}
	if got := highest(5); got != [3]float64{} {
		t.Error("the hidden back is drawn", got)
	}
	// Boxes, by permutation.
	if b := s.model(s.block(-3, 4, 0)).collision; len(b) != 1 || b[0].Max[1] != .5 || b[0].Min[0] != .125 {
		t.Error("collision box", b)
	}
	if b := s.model(s.block(5, 4, 0)).collision; len(b) != 0 {
		t.Error("the worn chair has no collision", b)
	}
	if b := s.model(s.block(5, 4, 0)).selection; len(b) != 1 || b[0].Max[1] != 1 || b[0].Min[2] != .125 {
		t.Error("selection box", b)
	}
	s.pos = vec{-2.5, 4.5 + eyeHeight + .01, .5}
	if s.collides(s.pos) || !s.collides(s.pos.Sub(vec{0, .2, 0})) {
		t.Error("the player stands at the height of the seat")
	}
	hit := s.raycast(vec{-2.5, 6, .5}, vec{-2.5, 4, .5})
	if hit == nil || hit["name"] != "test:chair" || hit["face"] != "up" {
		t.Error("the crosshair finds the chair", hit)
	}
}

func TestRenderMethodsLightAndAnimation(t *testing.T) {
	tiles := map[string][]byte{"wood": grain(0xa9774a, 30),
		"grid": pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
			if x%4 == 0 || y%4 == 0 {
				return opaque(0xe0e0e0)
			}
			return color.NRGBA{}
		})),
		"tint": pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return color.NRGBA{80, 220, 120, 110} })),
		"lamp": grain(0xffe080, 20), "sign": stripes(16, opaque(0xd03030), opaque(0x30d030)), "leaf": grain(0x909090, 60)}
	block := func(name, texture, method string, more map[string]any) protocol.BlockEntry {
		c := map[string]any{"minecraft:material_instances": map[string]any{"materials": map[string]any{"*": map[string]any{"texture": texture, "render_method": method}}}}
		for k, v := range more {
			c[k] = v
		}
		return protocol.BlockEntry{Name: name, Properties: map[string]any{"components": c}}
	}
	files := terrainPack(tiles, `{}`, map[string][]byte{"textures/flipbook_textures.json": []byte(`[{"flipbook_texture":"textures/blocks/sign","atlas_tile":"sign","ticks_per_frame":10,"blend_frames":false}]`)})
	s, _ := joinedSession(t, files, customBlocks(
		block("test:grid", "grid", "alpha_test", nil), block("test:tint", "tint", "blend", map[string]any{"minecraft:light_dampening": map[string]any{"lightLevel": uint8(0)}}),
		block("test:lamp", "lamp", "opaque", map[string]any{"minecraft:light_emission": map[string]any{"emission": uint8(15)}}),
		block("test:sign", "sign", "opaque", nil),
		protocol.BlockEntry{Name: "test:leaf", Properties: map[string]any{"components": map[string]any{"minecraft:material_instances": map[string]any{
			"materials": map[string]any{"*": map[string]any{"texture": "leaf", "render_method": "opaque", "tint_method": "grass"}}}}}},
		block("test:half", "wood", "opaque", map[string]any{"minecraft:transformation": map[string]any{"SX": float32(.5), "SY": float32(.5), "SZ": float32(.5), "TY": float32(-.25)}}),
		protocol.BlockEntry{Name: "test:none", Properties: map[string]any{"components": map[string]any{"minecraft:map_color": map[string]any{"value": "#c040c0"}}}},
	))
	land(s, 2)
	fillBlocks(t, s, [3]int{-8, 3, -8}, [3]int{8, 3, 8}, "minecraft:white_concrete", nil)
	for i, name := range []string{"test:grid", "test:tint", "test:sign", "test:leaf", "test:half", "test:none", "test:lamp"} {
		put(t, s, i*2-6, 4, 0, name, nil)
	}
	fillBlocks(t, s, [3]int{-8, 4, 2}, [3]int{8, 6, 2}, "minecraft:red_concrete", nil)
	im, cam := s.renderAtSize(vec{.5, 5.2, -6}, vec{.5, 4.5, .5}, 960, 540)
	picture(t, "blocks-render-methods", im)
	if len(s.problemList) > 0 {
		t.Fatal(s.problemList)
	}
	front := func(x int, dx, dy float32) [3]int { return sample(im, vec{float32(x) + .5 + dx, 4.5 + dy, 0}, cam) }
	if c := front(-2, 0, 0); dominant(c) != "red" {
		t.Error("the first frame of the flipbook", c)
	}
	if c := front(0, 0, 0); c[1] < c[0]+15 || c[1] < c[2]+15 {
		t.Error("a grey texture with the grass tint is green", c)
	}
	if c := front(4, 0, .1); c[0] < 90 || c[2] < 90 || c[1] > c[0]-40 {
		t.Error("a block without a texture has its map colour", c)
	}
	behind := sample(im, vec{-3.5, 5.5, 2}, cam)
	tint := front(-4, 0, 0)
	if tint[1] <= behind[1]+20 || tint[0] <= 40 {
		t.Error("the wall shows through the tinted block", tint, behind)
	}
	s.tick += 10
	again, _ := s.renderAtSize(vec{.5, 5.2, -6}, vec{.5, 4.5, .5}, 960, 540)
	if c := sample(again, vec{-1.5, 4.5, 0}, cam); dominant(c) != "green" {
		t.Error("the second frame of the flipbook", c)
	}
	// The scaled block is half as large and stands on the floor.
	if m := s.model(s.block(2, 4, 0)); len(m.quads) != 6 {
		t.Error("the scaled block", len(m.quads))
	} else {
		lo, hi := vec{9, 9, 9}, vec{-9, -9, -9}
		for _, q := range m.quads {
			for _, p := range []vec{q.corner, q.corner.Add(q.u).Add(q.v)} {
				for k := range 3 {
					lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
				}
			}
		}
		if !near(lo, vec{.25, 0, .25}, 1e-4) || !near(hi, vec{.75, .5, .75}, 1e-4) {
			t.Error("the scaled block reaches from", lo, hi)
		}
	}
	// At night the lamp lights what is around it.
	s.setTime(18000)
	dark, _ := s.renderAtSize(vec{.5, 5.2, -6}, vec{.5, 4.5, .5}, 960, 540)
	picture(t, "blocks-night-lamp", dark)
	at := func(x float32) int { c := sample(dark, vec{x, 4, -1.5}, cam); return c[0] + c[1] + c[2] }
	if at(6.5) < 2*at(-6.5) {
		t.Error("the lamp lights the floor", at(6.5), at(-6.5))
	}
}

func TestBiomeColoursOfGrassAndWater(t *testing.T) {
	biomes := `{"biomes":{"plains":{"water_surface_color":"#3040ff"},"desert":{"water_surface_color":"#20c060"}}}`
	files := terrainPack(map[string][]byte{"top": grain(0xc0c0c0, 10), "wave": pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return color.NRGBA{220, 220, 220, 180} }))},
		`{"grass_block":{"textures":"top"},"water":{"textures":"wave"}}`, map[string][]byte{"biomes_client.json": []byte(biomes),
			"biomes/desert.client_biome.json": []byte(`{"format_version":"1.21.70","minecraft:client_biome":{"description":{"identifier":"minecraft:desert"},"components":{
				"minecraft:grass_appearance":{"color":"#c02020"},"minecraft:water_appearance":{"surface_color":"#20c060"}}}}`)})
	s, _ := joinedSession(t, files, nil)
	land(s, 2)
	fillBlocks(t, s, [3]int{-6, 3, -6}, [3]int{6, 3, 6}, "minecraft:grass_block", nil)
	look := func() [3]int {
		im, cam := renderAt(s, vec{.5, 7, -4}, vec{.5, 4, .5})
		return sample(im, vec{.5, 4, .5}, cam)
	}
	if c := look(); c[1] < c[0]+20 {
		t.Error("grass of plains is green", c)
	}
	for _, col := range s.columns {
		for i := range col.biome {
			col.biome[i] = 2
		}
	}
	if c := look(); c[0] < c[1]+60 {
		t.Error("grass of this desert is red", c)
	}
}
