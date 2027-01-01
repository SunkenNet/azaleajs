package bedrock

import (
	"bytes"
	"image/color"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func signData(text string, extra map[string]any) map[string]any {
	m := map[string]any{"id": "Sign", "FrontText": map[string]any{"Text": text, "SignTextColor": int32(-0x1000000), "IgnoreLighting": uint8(0)},
		"BackText": map[string]any{"Text": "", "SignTextColor": int32(-0x1000000)}, "IsWaxed": uint8(0)}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestSignsFramesBannersAndHeads(t *testing.T) {
	star := pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
		if dx, dy := x-7, y-7; dx*dx+dy*dy < 30 && (x+y)%7 != 0 {
			return opaque(0xffd24a)
		}
		return color.NRGBA{}
	}))
	s, sent := joinedSession(t, map[string][]byte{"textures/item_texture.json": []byte(`{"texture_data":{"star":{"textures":"textures/items/star"}}}`), "textures/items/star.png": star},
		func(d *minecraft.GameData) {
			d.Items = []protocol.ItemEntry{{Name: "test:star", RuntimeID: 5000, ComponentBased: true, Data: map[string]any{"components": map[string]any{
				"item_properties": map[string]any{"minecraft:icon": map[string]any{"textures": map[string]any{"default": "star"}}}}}},
				{Name: "minecraft:filled_map", RuntimeID: 5001}, {Name: "minecraft:iron_sword", RuntimeID: 5002}}
		})
	land(s, 2)
	fillBlocks(t, s, [3]int{-8, 3, -8}, [3]int{8, 3, 8}, "minecraft:white_concrete", nil)
	fillBlocks(t, s, [3]int{-8, 4, 3}, [3]int{8, 8, 3}, "minecraft:blue_concrete", nil)
	tell := func(x, y, z int, data map[string]any) {
		pos := protocol.BlockPos{int32(x), int32(y), int32(z)}
		if err := s.receive(&packet.BlockActorData{Position: pos, NBTData: data}); err != nil {
			t.Fatal(err)
		}
	}
	// Signs: facing north (8 of 16), and turned.
	put(t, s, 4, 4, 0, "minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(8)})
	tell(4, 4, 0, signData("Hello\n§1blue §4red\nthird line\n§lbold", nil))
	put(t, s, 2, 4, 0, "minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(6)})
	tell(2, 4, 0, signData("turned", nil))
	put(t, s, 0, 5, 2, "minecraft:wall_sign", map[string]any{"facing_direction": int32(2)})
	tell(0, 5, 2, signData("on the wall", map[string]any{"FrontText": map[string]any{"Text": "on the wall", "SignTextColor": int32(-0x100), "IgnoreLighting": uint8(1)}}))
	put(t, s, 6, 5, 2, "minecraft:frame", map[string]any{"facing_direction": int32(2)})
	tell(6, 5, 2, map[string]any{"id": "ItemFrame", "Item": map[string]any{"Name": "test:star", "Count": uint8(1)}, "ItemRotation": float32(0)})
	put(t, s, 4, 5, 2, "minecraft:frame", map[string]any{"facing_direction": int32(2), "item_frame_map_bit": uint8(1)})
	tell(4, 5, 2, map[string]any{"id": "ItemFrame", "Item": map[string]any{"Name": "minecraft:filled_map", "Count": uint8(1), "tag": map[string]any{"map_uuid": int64(77)}}, "ItemRotation": float32(0)})
	put(t, s, -2, 4, 0, "minecraft:standing_banner", map[string]any{"ground_sign_direction": int32(8)})
	tell(-2, 4, 0, map[string]any{"id": "Banner", "Base": int32(1), "Patterns": []any{map[string]any{"Pattern": "cr", "Color": int32(15)}, map[string]any{"Pattern": "bo", "Color": int32(0)}}})
	put(t, s, -4, 4, 0, "minecraft:skeleton_skull", map[string]any{"facing_direction": int32(1)})
	tell(-4, 4, 0, map[string]any{"id": "Skull", "Rotation": float32(200)})
	put(t, s, -6, 5, 2, "minecraft:creeper_head", map[string]any{"facing_direction": int32(2)})
	tell(-6, 5, 2, map[string]any{"id": "Skull", "Rotation": float32(0)})

	_, _ = s.renderAtSize(vec{0, 6, -6}, vec{0, 5, .5}, 960, 540)
	// The frame asks for the map it shows.
	asked := false
	for _, pk := range *sent {
		if r, ok := pk.(*packet.MapInfoRequest); ok && r.MapID == 77 {
			asked = true
		}
	}
	if !asked {
		t.Error("nobody asked for the map in the frame", *sent)
	}
	pixels := make([]color.RGBA, 128*128)
	for i := range pixels {
		pixels[i] = color.RGBA{uint8(i % 128 * 2), uint8(i / 128 * 2), 60, 255}
	}
	if err := s.receive(&packet.ClientBoundMapItemData{MapID: 77, Pixels: protocol.Option(pixels), Width: protocol.Option(int32(128)), Height: protocol.Option(int32(128)),
		XOffset: protocol.Option(int32(0)), YOffset: protocol.Option(int32(0))}); err != nil {
		t.Fatal(err)
	}
	im, cam := s.renderAtSize(vec{0, 6, -6}, vec{0, 5, .5}, 960, 540)
	picture(t, "block-entities", im)
	if len(s.problemList) > 0 {
		t.Error(s.problemList)
	}
	// The map's red grows to its right, its green downwards.
	at := func(u, v float32) [3]int { return sample(im, vec{4.5 - u, 5.5 - v, 2.97}, cam) }
	if l, r := at(-.4, 0), at(.4, 0); r[0] < l[0]+60 {
		t.Error("the map is mirrored", l, r)
	}
	if u, d := at(0, -.4), at(0, .4); d[1] < u[1]+60 {
		t.Error("the map is upside down", u, d)
	}
	if c := sample(im, vec{-1.5, 5, .44}, cam); c[0] < 100 || c[1] < 100 {
		t.Error("the middle of the cross is white", c)
	}
	// What a script reads.
	got, err := s.call(request{Cmd: "blockEntity", X: 4, Y: 4, Z: 0})
	if err != nil || !strings.HasPrefix(got.(object)["sign"].(object)["front"].(string), "Hello\n") {
		t.Error(got, err)
	}
	list, _ := s.call(request{Cmd: "blockEntities", Kind: "itemframe"})
	if rows := list.([]object); len(rows) != 2 {
		t.Error("two frames", rows)
	}
	// Another block takes the data away, another state of the sign does not.
	put(t, s, 4, 4, 0, "minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(3)})
	if s.blockEntity(protocol.BlockPos{4, 4, 0}) == nil {
		t.Error("turning a sign forgot its text")
	}
	put(t, s, 4, 4, 0, "minecraft:dirt", nil)
	if s.blockEntity(protocol.BlockPos{4, 4, 0}) != nil {
		t.Error("dirt kept the text of the sign")
	}
}

func TestVanillaShapes(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	land(s, 2)
	fillBlocks(t, s, [3]int{-10, 3, -6}, [3]int{10, 3, 8}, "minecraft:grass_block", nil)
	x := 9
	row := 0
	add := func(name string, props map[string]any) {
		put(t, s, x, 4, row, name, props)
		if x -= 2; x < -9 {
			x, row = 9, row+3
		}
	}
	for dir := range int32(4) {
		add("minecraft:oak_stairs", map[string]any{"weirdo_direction": dir})
	}
	add("minecraft:stone_brick_stairs", map[string]any{"upside_down_bit": uint8(1)})
	add("minecraft:smooth_stone_slab", nil)
	add("minecraft:smooth_stone_slab", map[string]any{"minecraft:vertical_half": "top"})
	add("minecraft:oak_fence", nil)
	add("minecraft:cobblestone_wall", nil)
	add("minecraft:fence_gate", nil)
	add("minecraft:trapdoor", nil)
	add("minecraft:trapdoor", map[string]any{"open_bit": uint8(1)})
	add("minecraft:wooden_door", nil)
	add("minecraft:chest", nil)
	add("minecraft:bed", nil)
	add("minecraft:poppy", nil)
	add("minecraft:torch", nil)
	add("minecraft:lantern", nil)
	add("minecraft:snow_layer", map[string]any{"height": int32(3)})
	add("minecraft:red_carpet", nil)
	add("minecraft:lever", nil)
	add("minecraft:stone_button", nil)
	add("minecraft:hopper", nil)
	add("minecraft:cactus", nil)
	add("minecraft:glass_pane", nil)
	add("minecraft:iron_bars", nil)
	add("minecraft:ladder", nil)
	add("minecraft:enchanting_table", nil)
	add("minecraft:oak_leaves", nil)
	add("minecraft:glass", nil)
	im, _ := s.renderAtSize(vec{.5, 10, -7}, vec{.5, 3.5, 3}, 960, 540)
	picture(t, "blocks-vanilla-shapes", im)
	// The half step of stairs faces where its state says.
	for dir, want := range map[int32][3]float64{0: {.75, .75, .5}, 1: {.25, .75, .5}, 2: {.5, .75, .75}, 3: {.5, .75, .25}} {
		put(t, s, 0, 8, 0, "minecraft:oak_stairs", map[string]any{"weirdo_direction": dir})
		boxes := s.model(s.block(0, 8, 0)).collision
		found := false
		for _, b := range boxes {
			mid := [3]float64{(b.Min[0] + b.Max[0]) / 2, (b.Min[1] + b.Max[1]) / 2, (b.Min[2] + b.Max[2]) / 2}
			found = found || mid == want
		}
		if !found {
			t.Errorf("stairs %d: %v has no half at %v", dir, boxes, want)
		}
	}
}

func TestBlockEntitiesOfAChunk(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	var payload bytes.Buffer
	// One empty section of biomes for each of the overworld's sections, no borders.
	for range 24 {
		payload.WriteByte(1)
		protocol.WriteVarint32(&payload, 1)
	}
	payload.WriteByte(0)
	enc := nbt.NewEncoderWithEncoding(&payload, nbt.NetworkLittleEndian)
	for _, e := range []map[string]any{{"id": "Chest", "x": int32(17), "y": int32(70), "z": int32(3)}, {"id": "Sign", "x": int32(18), "y": int32(70), "z": int32(3), "Text": "old sign"}} {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.receive(&packet.LevelChunk{Position: protocol.ChunkPos{1, 0}, RawPayload: payload.Bytes()}); err != nil {
		t.Fatal(err)
	}
	if len(s.problemList) > 0 {
		t.Fatal(s.problemList)
	}
	if e := s.blockEntity(protocol.BlockPos{17, 70, 3}); nbtString(e["id"]) != "Chest" {
		t.Fatal("chest", e)
	}
	front, _, ok := signTexts(s.blockEntity(protocol.BlockPos{18, 70, 3}))
	if !ok || front.Text != "old sign" {
		t.Fatal(front, ok)
	}
	if got := s.biomeAt(20, 60, 4); got != 1 {
		t.Fatal("biome", got)
	}
}

func TestLayersAndSyncedUpdates(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	land(s, 1)
	water, _ := s.registered.network("minecraft:water", full("minecraft:water", nil), false)
	fence, _ := s.registered.network("minecraft:oak_fence", nil, false)
	stone, _ := s.registered.network("minecraft:stone", nil, false)
	s.receive(&packet.UpdateBlock{Position: protocol.BlockPos{1, 5, 1}, NewBlockRuntimeID: fence})
	s.receive(&packet.UpdateBlock{Position: protocol.BlockPos{1, 5, 1}, NewBlockRuntimeID: water, Layer: 1})
	if s.names[s.block(1, 5, 1)] != "oak_fence" || s.liquidAt(1, 5, 1) != "water" {
		t.Fatal("a waterlogged fence")
	}
	got := s.describeBlock(protocol.BlockPos{1, 5, 1})
	if got.(object)["liquid"] != "water" {
		t.Error("the description names the water", got)
	}
	s.receive(&packet.UpdateSubChunkBlocks{Blocks: []protocol.BlockChangeEntry{{BlockPos: protocol.BlockPos{2, 5, 1}, BlockRuntimeID: stone}},
		Extra: []protocol.BlockChangeEntry{{BlockPos: protocol.BlockPos{2, 5, 1}, BlockRuntimeID: water}}})
	if s.names[s.block(2, 5, 1)] != "stone" || s.names[s.at(2, 5, 1, 1)] != "water" {
		t.Error("changes of a section")
	}
	s.receive(&packet.AddActor{EntityUniqueID: 9, EntityRuntimeID: 9, EntityType: "minecraft:falling_block", Position: vec{3.5, 5, 1.5}})
	s.receive(&packet.UpdateBlockSynced{Position: protocol.BlockPos{3, 5, 1}, NewBlockRuntimeID: stone, EntityUniqueID: 9, TransitionType: packet.EntityToBlockTransition})
	if s.names[s.block(3, 5, 1)] != "stone" || !s.actors[9].landed {
		t.Error("the falling block became a block")
	}
}
