package bedrock

import "strings"

// The outlines of the game's own blocks that are not whole cubes, by name and
// state. What is not listed here is a cube.
type blockShape struct {
	draw, collision, selection []box
	cross                      bool
	climb                      bool
}

func px(x0, y0, z0, x1, y1, z1 float64) box {
	return box{[3]float64{x0 / 16, y0 / 16, z0 / 16}, [3]float64{x1 / 16, y1 / 16, z1 / 16}}
}

// turned turns a box that faces north to another horizontal direction.
func turned(b box, direction string) box {
	x0, z0, x1, z1 := b.Min[0], b.Min[2], b.Max[0], b.Max[2]
	switch direction {
	case "south":
		x0, z0, x1, z1 = 1-x1, 1-z1, 1-x0, 1-z0
	case "east":
		x0, z0, x1, z1 = 1-z1, x0, 1-z0, x1
	case "west":
		x0, z0, x1, z1 = z0, 1-x1, z1, 1-x0
	}
	return box{[3]float64{x0, b.Min[1], z0}, [3]float64{x1, b.Max[1], z1}}
}

var facingByNumber = [6]string{"down", "up", "north", "south", "west", "east"}

// facing reads the direction of a block from whichever property it has.
func facing(props map[string]any) string {
	for _, key := range []string{"minecraft:cardinal_direction", "minecraft:facing_direction", "minecraft:block_face"} {
		if d := nbtString(props[key]); d != "" {
			return d
		}
	}
	if v, ok := props["facing_direction"]; ok {
		return facingByNumber[max(0, min(5, nbtInt(v, 2)))]
	}
	if v, ok := props["direction"]; ok {
		return [4]string{"south", "west", "north", "east"}[nbtInt(v, 0)&3]
	}
	return "north"
}

var plants = map[string]bool{"dandelion": true, "poppy": true, "blue_orchid": true, "allium": true, "azure_bluet": true, "oxeye_daisy": true,
	"cornflower": true, "lily_of_the_valley": true, "wither_rose": true, "torchflower": true, "brown_mushroom": true, "red_mushroom": true,
	"crimson_fungus": true, "warped_fungus": true, "crimson_roots": true, "warped_roots": true, "nether_sprouts": true, "short_grass": true,
	"tall_grass": true, "fern": true, "large_fern": true, "sunflower": true, "lilac": true, "rose_bush": true, "peony": true, "deadbush": true,
	"wheat": true, "carrots": true, "potatoes": true, "beetroot": true, "melon_stem": true, "pumpkin_stem": true, "nether_wart": true,
	"sugar_cane": true, "reeds": true, "web": true, "kelp": true, "seagrass": true, "fire": true, "soul_fire": true, "cave_vines": true,
	"weeping_vines": true, "twisting_vines": true, "hanging_roots": true, "sweet_berry_bush": true, "pitcher_plant": true, "pitcher_crop": true,
	"torchflower_crop": true, "bush": true, "firefly_bush": true, "red_shrub": true, "open_eyeblossom": true, "closed_eyeblossom": true}

func isPlant(name string) bool {
	return plants[name] || strings.HasSuffix(name, "_sapling") || strings.HasSuffix(name, "_tulip") || strings.HasSuffix(name, "_propagule") ||
		strings.Contains(name, "_grass") && name != "grass_block" || strings.HasSuffix(name, "_coral_fan") || strings.HasSuffix(name, "_coral")
}

func vanillaShape(name string, props map[string]any) blockShape {
	same := func(boxes ...box) blockShape { return blockShape{draw: boxes, collision: boxes, selection: boxes} }
	open := func(boxes ...box) blockShape { return blockShape{draw: boxes, selection: boxes} }
	bit := func(key string) bool { return nbtBool(props[key], false) }
	dir := facing(props)
	has := func(suffix string) bool { return strings.HasSuffix(name, suffix) }
	switch {
	case name == "water" || name == "flowing_water" || name == "lava" || name == "flowing_lava":
		return blockShape{}
	case isPlant(name):
		return blockShape{cross: true, selection: []box{px(2, 0, 2, 14, 14, 14)}}
	case name == "light_block" || strings.HasPrefix(name, "light_block_") || name == "structure_void":
		return blockShape{}
	case name == "barrier":
		return blockShape{collision: []box{unitBox}, selection: []box{unitBox}}
	case has("_slab") && !has("double_slab"):
		if nbtString(props["minecraft:vertical_half"]) == "top" {
			return same(px(0, 8, 0, 16, 16, 16))
		}
		return same(px(0, 0, 0, 16, 8, 16))
	case has("_stairs"):
		return stairs(props)
	case has("_carpet") || name == "carpet":
		return same(px(0, 0, 0, 16, 1, 16))
	case name == "snow_layer":
		h := float64(nbtInt(props["height"], 0)&7) * 2
		s := open(px(0, 0, 0, 16, h+2, 16))
		if h > 0 {
			s.collision = []box{px(0, 0, 0, 16, h, 16)}
		}
		return s
	case name == "farmland" || name == "grass_path" || name == "dirt_path":
		return same(px(0, 0, 0, 16, 15, 16))
	case has("fence_gate"):
		gate := px(0, 0, 6, 16, 16, 10)
		if dir == "east" || dir == "west" {
			gate = px(6, 0, 0, 10, 16, 16)
		}
		if bit("open_bit") {
			return open(gate)
		}
		s := same(gate)
		gate.Max[1] = 1.5
		s.collision = []box{gate}
		return s
	case has("fence"):
		return connected(props, px(6, 0, 6, 10, 16, 10), px(7, 6, 0, 9, 15, 6))
	case has("_wall"):
		return connected(props, px(4, 0, 4, 12, 16, 12), px(5, 0, 0, 11, 14, 4))
	case has("glass_pane") || has("_bars") || name == "iron_bars":
		s := connected(props, px(7, 0, 7, 9, 16, 9), px(7, 0, 0, 9, 16, 7))
		s.collision = s.draw
		return s
	case has("trapdoor"):
		if bit("open_bit") {
			// The direction counts from the side it hangs on.
			side := [4]string{"west", "east", "north", "south"}[nbtInt(props["direction"], 0)&3]
			return same(turned(px(0, 0, 0, 16, 16, 3), side))
		}
		if bit("upside_down_bit") {
			return same(px(0, 13, 0, 16, 16, 16))
		}
		return same(px(0, 0, 0, 16, 3, 16))
	case has("_door") || name == "wooden_door" || name == "iron_door":
		if bit("open_bit") {
			turns := map[string]string{"north": "east", "east": "south", "south": "west", "west": "north"}
			if bit("door_hinge_bit") {
				turns = map[string]string{"north": "west", "west": "south", "south": "east", "east": "north"}
			}
			dir = turns[dir]
		}
		return same(turned(px(0, 0, 13, 16, 16, 16), dir))
	case has("torch"):
		return open(px(7, 0, 7, 9, 10, 9))
	case has("lantern") && name != "sea_lantern" && name != "jack_o_lantern":
		if bit("hanging") {
			return same(px(5, 1, 5, 11, 10, 11))
		}
		return same(px(5, 0, 5, 11, 9, 11))
	case name == "ladder":
		s := same(turned(px(0, 0, 13, 16, 16, 16), dir))
		s.climb = true
		return s
	case name == "vine" || name == "glow_lichen" || name == "sculk_vein":
		s := open(px(0, 0, 0, 16, 16, 1))
		s.climb = name == "vine"
		return s
	case has("rail") || name == "redstone_wire" || name == "tripwire" || name == "lily_pad" || name == "waterlily":
		return open(px(0, 0, 0, 16, 1, 16))
	case has("pressure_plate"):
		return open(px(1, 0, 1, 15, 1, 15))
	case has("button"):
		switch dir {
		case "down":
			return open(px(5, 14, 6, 11, 16, 10))
		case "up":
			return open(px(5, 0, 6, 11, 2, 10))
		}
		return open(turned(px(5, 6, 14, 11, 10, 16), dir))
	case name == "lever":
		return open(px(5, 0, 5, 11, 9, 11))
	case has("wall_sign") || has("wall_banner"):
		return open(turned(px(0, 4, 14, 16, 12, 16), dir))
	case has("hanging_sign"):
		return open(turned(px(1, 0, 7, 15, 10, 9), dir))
	case has("_sign") || has("standing_banner") || name == "standing_sign":
		return open(px(4, 0, 4, 12, 16, 12))
	case has("item_frame") || name == "frame" || name == "glow_frame":
		// Drawn with the item in it.
		flat := px(2, 2, 15, 14, 14, 16)
		switch dir {
		case "up":
			flat = px(2, 0, 2, 14, 1, 14)
		case "down":
			flat = px(2, 15, 2, 14, 16, 14)
		default:
			flat = turned(flat, dir)
		}
		return blockShape{selection: []box{flat}}
	case has("_head") || has("_skull") || name == "skull":
		// Drawn from the block's data, which says how it is turned.
		at := px(4, 0, 4, 12, 8, 12)
		if dir != "up" && dir != "down" {
			at = turned(px(4, 4, 8, 12, 12, 16), dir)
		}
		return blockShape{collision: []box{at}, selection: []box{at}}
	case name == "chest" || name == "trapped_chest" || name == "ender_chest" || has("copper_chest"):
		return same(px(1, 0, 1, 15, 14, 15))
	case name == "bed":
		return same(px(0, 0, 0, 16, 9, 16))
	case name == "cactus":
		return same(px(1, 0, 1, 15, 16, 15))
	case name == "cake":
		return same(px(1+2*float64(nbtInt(props["bite_counter"], 0)&7), 0, 1, 15, 8, 15))
	case name == "enchanting_table":
		return same(px(0, 0, 0, 16, 12, 16))
	case has("daylight_detector") || name == "daylight_detector_inverted":
		return same(px(0, 0, 0, 16, 6, 16))
	case name == "flower_pot" || strings.HasPrefix(name, "potted_"):
		return same(px(5, 0, 5, 11, 6, 11))
	case name == "end_portal_frame":
		return same(px(0, 0, 0, 16, 13, 16))
	case name == "portal":
		return open(px(0, 0, 6, 16, 16, 10))
	case name == "end_portal":
		return open(px(0, 12, 0, 16, 13, 16))
	case has("campfire"):
		return same(px(0, 0, 0, 16, 7, 16))
	case has("candle"):
		return same(px(7, 0, 7, 9, 6, 9))
	case has("repeater") || has("comparator"):
		return same(px(0, 0, 0, 16, 2, 16))
	case name == "brewing_stand":
		return same(px(1, 0, 1, 15, 2, 15), px(7, 2, 7, 9, 14, 9))
	case has("anvil"):
		return same(turned(px(2, 0, 0, 14, 16, 16), dir))
	case name == "hopper":
		return same(px(0, 10, 0, 16, 16, 16), px(4, 4, 4, 12, 10, 12))
	case name == "lectern":
		return same(px(0, 0, 0, 16, 2, 16), px(4, 2, 4, 12, 14, 12), px(0, 12, 0, 16, 16, 16))
	case name == "bell" || name == "grindstone":
		return same(px(4, 4, 4, 12, 16, 12))
	case name == "stonecutter_block" || name == "stonecutter":
		return same(px(0, 0, 0, 16, 9, 16))
	case name == "turtle_egg" || name == "sea_pickle" || name == "frog_spawn":
		return same(px(4, 0, 4, 12, 6, 12))
	case name == "chain" || has("_chain") || has("lightning_rod") || name == "end_rod":
		return same(px(6, 0, 6, 10, 16, 10))
	case name == "bamboo":
		return same(px(6, 0, 6, 10, 16, 10))
	case name == "scaffolding":
		return blockShape{draw: []box{unitBox}, selection: []box{unitBox}, climb: true}
	case name == "powder_snow":
		return blockShape{draw: []box{unitBox}, selection: []box{unitBox}}
	}
	return same(unitBox)
}

// connected adds an arm to a post for each side that the state names.
func connected(props map[string]any, post, arm box) blockShape {
	boxes := []box{post}
	for _, d := range []string{"north", "south", "west", "east"} {
		on := nbtBool(props["minecraft:connection_"+d], false)
		if kind := nbtString(props["wall_connection_type_"+d]); kind != "" && kind != "none" {
			on = true
		}
		if on {
			boxes = append(boxes, turned(arm, d))
		}
	}
	s := blockShape{draw: boxes, selection: boxes}
	for _, b := range boxes {
		b.Min[1], b.Max[1] = 0, 1.5
		s.collision = append(s.collision, b)
	}
	return s
}

// stairs are a slab and the half of another one, or a quarter more or less at
// a corner.
func stairs(props map[string]any) blockShape {
	dir := [4]string{"east", "west", "south", "north"}[nbtInt(props["weirdo_direction"], 0)&3]
	lower, upper := [2]float64{0, 8}, [2]float64{8, 16}
	if nbtBool(props["upside_down_bit"], false) {
		lower, upper = upper, lower
	}
	slab := px(0, lower[0], 0, 16, lower[1], 16)
	back := px(0, upper[0], 0, 16, upper[1], 8)
	left := px(0, upper[0], 8, 8, upper[1], 16)
	right := px(8, upper[0], 8, 16, upper[1], 16)
	boxes := []box{slab}
	switch nbtString(props["minecraft:corner"]) {
	case "inner_left":
		boxes = append(boxes, turned(back, dir), turned(left, dir))
	case "inner_right":
		boxes = append(boxes, turned(back, dir), turned(right, dir))
	case "outer_left":
		boxes = append(boxes, turned(px(0, upper[0], 0, 8, upper[1], 8), dir))
	case "outer_right":
		boxes = append(boxes, turned(px(8, upper[0], 0, 16, upper[1], 8), dir))
	default:
		boxes = append(boxes, turned(back, dir))
	}
	return blockShape{draw: boxes, collision: boxes, selection: boxes}
}

// vanillaLight is the light that the game's own blocks give.
func vanillaLight(name string, props map[string]any) uint8 {
	switch name {
	case "glowstone", "sea_lantern", "lit_pumpkin", "jack_o_lantern", "beacon", "shroomlight", "fire", "lantern", "campfire", "end_portal", "end_gateway",
		"lit_redstone_lamp", "ochre_froglight", "pearlescent_froglight", "verdant_froglight", "conduit", "copper_lantern":
		return 15
	case "torch", "end_rod", "cave_vines_body_with_berries", "cave_vines_head_with_berries":
		return 14
	case "lit_furnace", "lit_blast_furnace", "lit_smoker":
		return 13
	case "portal", "portal_block":
		return 11
	case "soul_torch", "soul_lantern", "soul_campfire", "soul_fire", "crying_obsidian":
		return 10
	case "lit_redstone_ore", "lit_deepslate_redstone_ore":
		return 9
	case "redstone_torch", "ender_chest", "enchanting_table", "glow_lichen":
		return 7
	case "magma", "magma_block":
		return 3
	case "brewing_stand", "brown_mushroom", "dragon_egg", "end_portal_frame":
		return 1
	case "light_block":
		return uint8(nbtInt(props["block_light_level"], 15) & 15)
	}
	if level, ok := strings.CutPrefix(name, "light_block_"); ok && len(level) <= 2 {
		n := 0
		for _, c := range level {
			n = n*10 + int(c-'0')
		}
		return uint8(max(0, min(15, n)))
	}
	if strings.HasSuffix(name, "candle") && nbtBool(props["lit"], false) {
		return uint8(3 * (1 + nbtInt(props["candles"], 0)&3))
	}
	return 0
}
