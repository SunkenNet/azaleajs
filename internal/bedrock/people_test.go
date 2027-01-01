package bedrock

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// markedSkin has another colour on each limb: the right arm is red, the left
// one blue, the face has eyes.
func markedSkin(hair uint32) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	fill := func(x0, y0, x1, y1 int, c uint32) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				im.SetNRGBA(x, y, opaque(c))
			}
		}
	}
	fill(0, 0, 32, 16, hair)
	fill(8, 9, 16, 16, 0xe0b080)
	fill(9, 11, 11, 13, 0x2040a0)
	fill(13, 11, 15, 13, 0x2040a0)
	fill(10, 14, 14, 15, 0x903030)
	fill(16, 16, 40, 32, 0x40a060)
	fill(20, 20, 28, 32, 0x50c070)
	fill(40, 16, 56, 32, 0xd03030)
	fill(32, 48, 48, 64, 0x3050d0)
	fill(0, 16, 16, 32, 0x505050)
	fill(16, 48, 32, 64, 0x707070)
	return im
}

func skinOf(im *image.NRGBA, more func(*protocol.Skin)) protocol.Skin {
	s := protocol.Skin{SkinID: "test", SkinResourcePatch: []byte(`{"geometry":{"default":"geometry.humanoid.custom"}}`), SkinImageWidth: uint32(im.Rect.Dx()), SkinImageHeight: uint32(im.Rect.Dy()), SkinData: im.Pix}
	if more != nil {
		more(&s)
	}
	return s
}

func capeOf() *image.NRGBA {
	return drawn(64, 32, func(x, y int) color.NRGBA {
		switch {
		case x >= 12 && x < 22 && y >= 1 && y < 17:
			return opaque(0x202060)
		case x >= 1 && x < 11 && y >= 1 && y < 17:
			if max(x-6, 5-x)+max(y-9, 8-y) < 4 {
				return opaque(0xffe060)
			}
			return opaque(0xa020a0)
		}
		return opaque(0x401040)
	})
}

// joinPlayer puts a player into the list and the world.
func joinPlayer(t testing.TB, s *session, id int64, name string, at vec, yaw float32, skin protocol.Skin, meta protocol.EntityMetadata) *actor {
	t.Helper()
	who := uuid.NewSHA1(uuid.Nil, []byte(name))
	for _, pk := range []packet.Packet{
		&packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionAdd, UUID: who, EntityUniqueID: id, Username: name, Skin: skin}}},
		&packet.AddPlayer{UUID: who, Username: name, EntityRuntimeID: uint64(id), Position: at, Yaw: yaw, HeadYaw: yaw, EntityMetadata: meta, AbilityData: protocol.AbilityData{EntityUniqueID: id}}} {
		if err := s.receive(pk); err != nil {
			t.Fatal(err)
		}
	}
	return s.actors[uint64(id)]
}

const swordAttachable = `{"format_version":"1.10.0","minecraft:attachable":{"description":{"identifier":"test:sword","item":{"test:sword":"1.0"},
	"materials":{"default":"entity_alphatest"},"textures":{"default":"textures/entity/sword"},"geometry":{"default":"geometry.test.sword"},
	"animations":{"third":"animation.test.sword.third","first":"animation.test.sword.first"},
	"scripts":{"pre_animation":["v.slot = c.item_slot == 'main_hand' ? 1.0 : 0.0; v.first = c.is_first_person;"],"animate":[{"third":"!c.is_first_person"},{"first":"c.is_first_person"}]},
	"render_controllers":["controller.render.test.sword"]}}}`

func itemPack() map[string][]byte {
	blade := drawn(16, 16, func(x, y int) color.NRGBA { return opaque([]uint32{0xc0e8ff, 0x90c0e0, 0x704020, 0xe0c040}[y/4]) })
	icon := func(c uint32) []byte {
		return pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
			if d := x + y; d >= 13 && d <= 17 && x > 1 && y > 1 {
				return opaque(c)
			}
			return color.NRGBA{}
		}))
	}
	return map[string][]byte{
		"attachables/sword.json":    []byte(swordAttachable),
		"textures/entity/sword.png": pngBytes(blade),
		"models/entity/sword.geo.json": []byte(`{"format_version":"1.16.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.sword","texture_width":16,"texture_height":16},
			"bones":[{"name":"blade","pivot":[0,0,0],"binding":"q.item_slot_to_bone_name(c.item_slot)","cubes":[{"origin":[-1,-3,-1],"size":[2,6,2],"uv":[0,8]},{"origin":[-3,3,-1],"size":[6,1,2],"uv":[0,12]},{"origin":[-1,4,-0.5],"size":[2,16,1],"uv":[0,0]}]}]}]}`),
		"animations/sword.json": []byte(`{"format_version":"1.8.0","animations":{
			"animation.test.sword.third":{"loop":true,"bones":{"blade":{"rotation":[90,0,0],"position":[0,24,0]}}},
			"animation.test.sword.first":{"loop":true,"bones":{"blade":{"rotation":[60,20,0],"position":[6,20,-6]}}}}}`),
		"render_controllers/sword.json": []byte(`{"format_version":"1.8.0","render_controllers":{"controller.render.test.sword":{"geometry":"Geometry.default","materials":[{"*":"Material.default"}],"textures":["Texture.default"]}}}`),
		"textures/item_texture.json":    []byte(`{"texture_data":{"wand":{"textures":"textures/items/wand"},"stick":{"textures":"textures/items/stick"}}}`),
		"textures/items/wand.png":       icon(0xff60c0), "textures/items/stick.png": icon(0x8a5a2a),
		"blocks.json":                   []byte(`{"stone":{"textures":"stone"}}`),
		"textures/terrain_texture.json": []byte(`{"texture_data":{"stone":{"textures":"textures/blocks/stone"}}}`),
		"textures/blocks/stone.png":     grain(0x909090, 50),
		"textures/painting/kebab.png":   pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return opaque(uint32(x*16)<<16 | uint32(y*16)<<8 | 0x40) })),
	}
}

func testItems(d *minecraft.GameData) {
	custom := func(name string, id int16, icon string, components map[string]any) protocol.ItemEntry {
		if components == nil {
			components = map[string]any{}
		}
		components["item_properties"] = map[string]any{"minecraft:icon": map[string]any{"textures": map[string]any{"default": icon}}}
		return protocol.ItemEntry{Name: name, RuntimeID: id, ComponentBased: true, Data: map[string]any{"components": components}}
	}
	d.Items = []protocol.ItemEntry{custom("test:sword", 5000, "wand", nil), custom("test:wand", 5001, "wand", nil),
		{Name: "minecraft:stone", RuntimeID: 1}, {Name: "minecraft:iron_helmet", RuntimeID: 340}, {Name: "minecraft:golden_chestplate", RuntimeID: 341},
		{Name: "minecraft:diamond_leggings", RuntimeID: 342}, {Name: "minecraft:leather_boots", RuntimeID: 343}, {Name: "minecraft:stick", RuntimeID: 344}, {Name: "minecraft:saddle", RuntimeID: 345}}
}

func stackItem(id int32, n uint16) protocol.ItemInstance {
	return protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: n}}
}

// blockItem is an item that places a block.
func blockItem(t testing.TB, s *session, id int32, n uint16, name string) protocol.ItemInstance {
	raw, ok := s.registered.network(name, full(name, nil), s.hashed)
	if !ok {
		t.Fatal(name)
	}
	item := stackItem(id, n)
	item.Stack.BlockRuntimeID = int32(raw)
	return item
}

func flagsOf(bits ...int) protocol.EntityMetadata {
	var f, g int64
	for _, b := range bits {
		if b < 64 {
			f |= 1 << b
		} else {
			g |= 1 << (b - 64)
		}
	}
	return protocol.EntityMetadata{protocol.EntityDataKeyFlags: f, protocol.EntityDataKeyFlagsTwo: g, protocol.EntityDataKeyWidth: float32(.6), protocol.EntityDataKeyHeight: float32(1.8)}
}

func TestPlayersWithSkinsCapesItemsAndPoses(t *testing.T) {
	s, _ := joinedSession(t, itemPack(), testItems)
	land(s, 2)
	fillBlocks(t, s, [3]int{-12, 3, -6}, [3]int{12, 3, 8}, "minecraft:white_concrete", nil)
	skin := skinOf(markedSkin(0x6a4020), nil)
	plain := joinPlayer(t, s, 1, "Standing", vec{8, 4, 0}, 180, skin, flagsOf())
	caped := joinPlayer(t, s, 2, "Caped", vec{6, 4, 0}, 0, skinOf(markedSkin(0xc0a040), func(k *protocol.Skin) {
		c := capeOf()
		k.CapeImageWidth, k.CapeImageHeight, k.CapeData = 64, 32, c.Pix
	}), flagsOf())
	joinPlayer(t, s, 3, "Sneaking", vec{4, 4, 0}, 180, skin, flagsOf(protocol.EntityDataFlagSneaking))
	armed := joinPlayer(t, s, 4, "Armed", vec{2, 4, 0}, 180, skin, flagsOf())
	s.receive(&packet.MobEquipment{EntityRuntimeID: 4, NewItem: stackItem(5000, 1)})
	s.receive(&packet.MobEquipment{EntityRuntimeID: 4, NewItem: blockItem(t, s, 1, 1, "minecraft:stone"), WindowID: protocol.WindowIDOffHand})
	worn := joinPlayer(t, s, 5, "Armoured", vec{0, 4, 0}, 180, skin, flagsOf())
	s.receive(&packet.MobArmourEquipment{EntityRuntimeID: 5, Helmet: stackItem(340, 1), Chestplate: stackItem(341, 1), Leggings: stackItem(342, 1), Boots: stackItem(343, 1)})
	s.receive(&packet.MobEquipment{EntityRuntimeID: 5, NewItem: stackItem(344, 1)})
	joinPlayer(t, s, 6, "Gliding", vec{-2, 5, 0}, 90, skin, flagsOf(protocol.EntityDataFlagGliding))
	rider := joinPlayer(t, s, 7, "Riding", vec{-5, 4, 0}, 180, skin, flagsOf())
	s.receive(&packet.SetActorData{EntityRuntimeID: 7, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeySeatOffset: vec{0, eyeHeight, 0}}})
	s.receive(&packet.AddActor{EntityUniqueID: 20, EntityRuntimeID: 20, EntityType: "test:cart", Position: vec{-5, 4, 0}, Yaw: 90, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(1), protocol.EntityDataKeyHeight: float32(.7)}})
	s.receive(&packet.SetActorLink{EntityLink: protocol.EntityLink{RiddenEntityUniqueID: 20, RiderEntityUniqueID: 7, Type: protocol.EntityLinkRider}})
	hidden := joinPlayer(t, s, 8, "Hidden", vec{-7, 4, 0}, 180, skin, flagsOf(protocol.EntityDataFlagInvisible))
	s.receive(&packet.MobEquipment{EntityRuntimeID: 8, NewItem: stackItem(5001, 1)})
	burning := joinPlayer(t, s, 9, "Burning", vec{-9, 4, 0}, 180, skin, flagsOf(protocol.EntityDataFlagOnFire))
	stepTicks(s, 4)
	if len(s.problemList) > 0 {
		t.Error(s.problemList)
	}
	im, cam := s.renderAtSize(vec{0, 6, -8}, vec{0, 4.9, 0}, 960, 540)
	picture(t, "players", im)
	if c := sample(im, vec{8.35, 5.05, -.12}, cam); dominant(c) != "red" {
		t.Error("looking at the camera, the right arm is on the picture's left", c)
	}
	if c := sample(im, vec{7.65, 5.05, -.12}, cam); dominant(c) != "blue" {
		t.Error("the left arm", c)
	}
	if c := sample(im, vec{6.15, 5.3, -.2}, cam); c[0] < 90 || c[2] < 90 {
		t.Error("the cape hangs on the back", c)
	}
	if w := armed.items[slotMainHand]; w == nil || w.animator == nil || w.animator.vars["slot"].n != 1 || w.animator.vars["first"].n != 0 {
		t.Error("the attachable knows its slot", w)
	}
	if at, _, ok := s.seat(rider); !ok || !near(at, vec{-5, 4, 0}, 1e-4) {
		t.Error("the seat", at)
	}
	shots := s.actorShots(im, sortedActorIDs(s.actors), s.maskOf(960, 540), cam)
	if n := shotOf(shots, hidden.ID).Pixels; n == 0 || n > 800 {
		t.Error("only the item of the hidden player shows", n)
	}
	for _, a := range []*actor{plain, caped, worn, burning} {
		if n := shotOf(shots, a.ID).Pixels; n < 1500 {
			t.Error(a.Name, "is hardly drawn", n)
		}
	}
	// What a script reads.
	view := s.viewActor(armed)
	if view.Equipment["main_hand"]["identifier"] != "test:sword" || view.Equipment["main_hand"]["attachable"] != true || view.Equipment["off_hand"]["identifier"] != "minecraft:stone" {
		t.Error(view.Equipment)
	}
	if view.NameTag == nil || view.NameTag.Text != "Armed" || !view.NameTag.Visible {
		t.Error("name tag", view.NameTag)
	}
	if v := s.viewActor(hidden); !v.Invisible || v.NameTag.Visible {
		t.Error("an invisible player has no name tag", v.NameTag)
	}
	if v := s.viewActor(rider); v.Riding != "20" || s.viewActor(s.actors[20]).Riders[0] != "7" {
		t.Error("riding", v.Riding)
	}
	s.receive(&packet.SetActorLink{EntityLink: protocol.EntityLink{RiddenEntityUniqueID: 20, RiderEntityUniqueID: 7, Type: protocol.EntityLinkRemove}})
	if s.actors[7].Riding != "" || len(s.actors[20].Riders) != 0 {
		t.Error("still riding")
	}
	// A new skin, with a geometry of its own.
	tower := `{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.tower","texture_width":64,"texture_height":64},
		"bones":[{"name":"body","pivot":[0,0,0],"cubes":[{"origin":[-4,0,-4],"size":[8,40,8],"uv":[0,0]}]}]}]}`
	s.receive(&packet.PlayerSkin{UUID: plain.uuid, Skin: skinOf(markedSkin(0xffffff), func(k *protocol.Skin) {
		k.SkinGeometry, k.SkinResourcePatch = []byte(tower), []byte(`{"geometry":{"default":"geometry.test.tower"}}`)
	})})
	stepTicks(s, 1)
	after, cam := s.renderAtSize(vec{0, 6, -8}, vec{0, 4.9, 0}, 960, 540)
	if sample(after, vec{8, 6.2, -.2}, cam) == sample(im, vec{8, 6.2, -.2}, cam) {
		t.Error("the new geometry is higher than a person")
	}
	if list := s.playersState(); len(list) != 9 {
		t.Error("the player list", len(list))
	}
}

func TestItemsPaintingsAndFirstPerson(t *testing.T) {
	s, _ := joinedSession(t, itemPack(), testItems)
	land(s, 2)
	fillBlocks(t, s, [3]int{-8, 3, -6}, [3]int{8, 3, 3}, "minecraft:white_concrete", nil)
	fillBlocks(t, s, [3]int{-8, 4, 3}, [3]int{8, 7, 3}, "minecraft:blue_concrete", nil)
	drop := func(id uint64, x float32, item protocol.ItemInstance) {
		s.receive(&packet.AddItemActor{EntityUniqueID: int64(id), EntityRuntimeID: id, Item: item, Position: vec{x, 4, 0}})
	}
	drop(1, 4, stackItem(5001, 1))
	drop(2, 2, blockItem(t, s, 1, 1, "minecraft:stone"))
	drop(3, 0, blockItem(t, s, 1, 20, "minecraft:stone"))
	drop(4, -2, stackItem(345, 1))
	s.receive(&packet.AddPainting{EntityUniqueID: 5, EntityRuntimeID: 5, Position: vec{4, 5.5, 3}, Direction: 2, Title: "Kebab"})
	s.receive(&packet.AddPainting{EntityUniqueID: 6, EntityRuntimeID: 6, Position: vec{0, 5.5, 3}, Direction: 2, Title: "Sea"})
	stepTicks(s, 12)
	im, cam := s.renderAtSize(vec{1, 5.6, -4}, vec{1, 4.8, 0}, 960, 540)
	picture(t, "items-and-paintings", im)
	shots := s.actorShots(im, sortedActorIDs(s.actors), s.maskOf(960, 540), cam)
	for id, name := range map[uint64]string{1: "flat item", 2: "block item", 3: "stack", 4: "item without an icon", 5: "painting", 6: "unknown picture"} {
		if n := shotOf(shots, id).Pixels; n < 60 {
			t.Errorf("the %s is hardly drawn: %d", name, n)
		}
	}
	if a, b := shotOf(shots, 2).Pixels, shotOf(shots, 3).Pixels; b <= a {
		t.Error("twenty blocks look like more than one", a, b)
	}
	// Its own canvas: red grows to the right of who looks at it.
	if l, r := sample(im, vec{4.4, 5.5, 2.94}, cam), sample(im, vec{3.6, 5.5, 2.94}, cam); r[0] < l[0]+60 {
		t.Error("the painting is mirrored", l, r)
	}
	s.receive(&packet.TakeItemActor{ItemEntityRuntimeID: 1, TakerEntityRuntimeID: ownID})
	before := s.actors[1].shown
	stepTicks(s, 2)
	if s.actors[1].shown.Sub(s.pos).Len() >= before.Sub(s.pos).Len() {
		t.Error("the item flies to who takes it")
	}
	// In the own hand.
	s.freeCamera, s.hideBody = nil, false
	s.pos, s.yaw = vec{.5, 4 + eyeHeight, -4}, 0
	empty := s.render(960, 540, defaults)
	for _, held := range []struct {
		name string
		item protocol.ItemInstance
	}{{"flat", stackItem(5001, 1)}, {"block", blockItem(t, s, 1, 1, "minecraft:stone")}, {"attachable", stackItem(5000, 1)}} {
		s.receive(&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: held.item})
		stepTicks(s, 1)
		im := s.render(960, 540, defaults)
		picture(t, "first-person-"+held.name, im)
		if string(im.Pix) == string(empty.Pix) {
			t.Error("nothing of it in the first person:", held.name)
		}
	}
	if w := s.own.items[slotMainHand]; w == nil || w.animator.vars["first"].n != 1 {
		t.Error("c.is_first_person")
	}
	if len(s.problemList) > 0 {
		t.Error(s.problemList)
	}
}

func TestAnimateEntityPlaysOnTop(t *testing.T) {
	files := map[string][]byte{
		"entity/arm.json": []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"test:arm","materials":{"default":"entity"},"textures":{"default":"textures/entity/arm"},
			"geometry":{"default":"geometry.test.arm"},"animations":{"idle":"animation.test.idle","wave":"animation.test.wave","main":"controller.animation.test.main"},"scripts":{"animate":["idle","main"]},"render_controllers":["controller.render.test.arm"]}}}`),
		"textures/entity/arm.png":     grain(0xff8040, 10),
		"models/entity/arm.geo.json":  []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.arm","texture_width":16,"texture_height":16},"bones":[{"name":"arm","pivot":[0,0,0],"cubes":[{"origin":[-1,0,-1],"size":[2,16,2],"uv":[0,0]}]},{"name":"tip","parent":"arm","pivot":[0,16,0]}]}]}`),
		"render_controllers/arm.json": []byte(`{"format_version":"1.8.0","render_controllers":{"controller.render.test.arm":{"geometry":"Geometry.default","materials":[{"*":"Material.default"}],"textures":["Texture.default"]}}}`),
		"animations/arm.json": []byte(`{"format_version":"1.8.0","animations":{
			"animation.test.idle":{"loop":true,"bones":{"tip":{"position":[1,0,0]}}},
			"animation.test.wave":{"animation_length":1.0,"bones":{"arm":{"rotation":{"0.0":[0,0,0],"1.0":[0,0,90]}}}},
			"animation.test.hold":{"loop":true,"bones":{"arm":{"rotation":[0,45,0]}}},
			"animation.test.late":{"loop":true,"start_delay":0.25,"loop_delay":0.5,"animation_length":0.5,"bones":{"arm":{"position":{"0.0":[0,0,0],"0.5":[0,10,0]}}}},
			"animation.test.reset":{"loop":true,"override_previous_animation":true,"bones":{"tip":{"position":[0,2,0]}}},
			"animation.test.half":{"loop":true,"blend_weight":"0.5","bones":{"tip":{"position":[0,0,8]}}}}}`),
		"animation_controllers/arm.json": []byte(`{"format_version":"1.10.0","animation_controllers":{"controller.animation.test.main":{"initial_state":"rest","states":{"rest":{},"alert":{"on_entry":["v.alert = 1;"]}}}}}`),
	}
	s, _ := joinedSession(t, files, nil)
	s.receive(&packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "test:arm", Position: vec{0, 4, 0}})
	a := s.actors[5]
	stepTicks(s, 2)
	play := func(p packet.AnimateEntity) {
		p.EntityRuntimeIDs = []uint64{5}
		if err := s.receive(&p); err != nil {
			t.Fatal(err)
		}
	}
	bone := func(name string) boneTransform { return bonePose(t, a, name) }
	play(packet.AnimateEntity{Animation: "animation.test.wave", Controller: "one", BlendOutTime: .2, NextState: "default"})
	stepTicks(s, 11)
	if r := math.Abs(bone("arm").rotation[2]); math.Abs(r-45) > 1e-6 || bone("tip").position[0] != -1 {
		t.Error("the wave plays beside the entity's own animation", r, bone("tip").position)
	}
	if p := s.viewActor(a).Played[0]; p.State != "playing" || p.Animation != "animation.test.wave" {
		t.Error("the state says so", p)
	}
	stepTicks(s, 12)
	if r := math.Abs(bone("arm").rotation[2]); r <= 0 || r >= 90 {
		t.Error("it blends out", r)
	}
	stepTicks(s, 5)
	if bone("arm").rotation[2] != 0 || a.Played[0].State != "ended" {
		t.Error("it is over", bone("arm").rotation, a.Played[0].State)
	}
	// A stop expression, and the entity's own name of an animation.
	play(packet.AnimateEntity{Animation: "animation.test.hold", Controller: "two", StopCondition: "q.anim_time > 0.5", StopConditionVersion: 16777216})
	stepTicks(s, 5)
	if bone("arm").rotation[1] == 0 {
		t.Error("the held turn")
	}
	stepTicks(s, 10)
	if bone("arm").rotation[1] != 0 {
		t.Error("the stop expression ends it")
	}
	play(packet.AnimateEntity{Animation: "wave", Controller: "main", NextState: "alert"})
	stepTicks(s, 25)
	if state(a, "main").State != "alert" || a.animator.vars["alert"].n != 1 {
		t.Error("the next state of the controller", state(a, "main"))
	}
	play(packet.AnimateEntity{Animation: "animation.test.late", Controller: "late"})
	stepTicks(s, 4)
	if p := bone("arm").position; p[1] != 0 {
		t.Error("before the start delay is over", p)
	}
	stepTicks(s, 7)
	if p := bone("arm").position; math.Abs(p[1]-5) > 1.01 {
		t.Error("after the start delay", p)
	}
	stepTicks(s, 8)
	if p := bone("arm").position; p[1] > 0 && p[1] < 9 {
		t.Error("the pause between two rounds", p)
	}
	play(packet.AnimateEntity{Animation: "animation.test.half", Controller: "late"})
	stepTicks(s, 2)
	if p := bone("tip").position; p[2] != 4 || p[0] != -1 {
		t.Error("blend_weight", p)
	}
	play(packet.AnimateEntity{Animation: "animation.test.reset", Controller: "late"})
	stepTicks(s, 2)
	if p := bone("tip").position; p[0] != 0 || p[1] != 2 {
		t.Error("override_previous_animation", p)
	}
	play(packet.AnimateEntity{Animation: "animation.test.nowhere"})
	if !strings.Contains(strings.Join(s.problemList, ";"), "animation.test.nowhere is in no pack") {
		t.Error(s.problemList)
	}
}

func TestEntityEventsEffectsAndOverrides(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	s.receive(&packet.SyncActorProperty{PropertyData: map[string]any{"type": "test:mob", "properties": []any{
		map[string]any{"name": "test:level", "type": int32(0)}, map[string]any{"name": "test:mood", "type": int32(3), "enum": []any{"calm", "angry"}}}}})
	s.receive(&packet.AddActor{EntityUniqueID: 5, EntityRuntimeID: 5, EntityType: "test:mob", Position: vec{0, 4, 0},
		EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: 3}, {Index: 1, Value: 1}}}})
	a := s.actors[5]
	if a.Properties["test:level"] != 3.0 || a.Properties["test:mood"] != "angry" {
		t.Fatal(a.Properties)
	}
	s.receive(&packet.PlayerUpdateEntityOverrides{EntityUniqueID: 5, PropertyIndex: 0, Type: packet.PlayerUpdateEntityOverridesTypeInt, IntValue: 9})
	if got := s.propertiesOf(a); got["test:level"] != 9.0 || a.Properties["test:level"] != 3.0 {
		t.Error("an override for this client alone", got)
	}
	s.receive(&packet.PlayerUpdateEntityOverrides{EntityUniqueID: 5, Type: packet.PlayerUpdateEntityOverridesTypeClearAll})
	if got := s.propertiesOf(a); got["test:level"] != 3.0 {
		t.Error("cleared", got)
	}
	s.receive(&packet.MobEffect{EntityRuntimeID: 5, Operation: packet.MobEffectAdd, EffectType: packet.EffectSpeed, Amplifier: 2, Duration: 40})
	stepTicks(s, 10)
	if v := s.viewActor(a); len(v.Effects) != 1 || v.Effects[0].Name != "speed" || v.Effects[0].Ticks != 30 {
		t.Error(v.Effects)
	}
	stepTicks(s, 31)
	if v := s.viewActor(a); len(v.Effects) != 0 {
		t.Error("the effect is over", v.Effects)
	}
	s.receive(&packet.ActorEvent{EntityRuntimeID: 5, EventType: packet.ActorEventHurt})
	s.receive(&packet.Animate{EntityRuntimeID: 5, ActionType: packet.AnimateActionSwingArm})
	s.receive(&packet.Emote{EntityRuntimeID: 5, EmoteID: "wave", EmoteLength: 40})
	v := s.viewActor(a)
	if len(v.Events) != 3 || v.Events[0].Event != "hurt" || v.Events[1].Event != "swing" || v.Emote != "wave" {
		t.Error(v.Events, v.Emote)
	}
	if a.hurtUntil <= s.tick {
		t.Error("it flashes red")
	}
}

// The packets that move an entity have its position higher than its feet by a
// known amount, the one that adds it has the feet.
func TestPositionsCountFromTheFeet(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	at := vec{1, 64, 1}
	p := joinPlayer(t, s, 7, "Walker", at, 0, skinOf(markedSkin(0x604020), nil), flagsOf())
	s.receive(&packet.AddActor{EntityUniqueID: 8, EntityRuntimeID: 8, EntityType: "minecraft:pig", Position: at})
	if p.Position != at {
		t.Error("added", p.Position)
	}
	up := vec{0, eyeHeight, 0}
	for name, pk := range map[string]packet.Packet{
		"MovePlayer":        &packet.MovePlayer{EntityRuntimeID: 7, Position: at.Add(up)},
		"MoveActorAbsolute": &packet.MoveActorAbsolute{EntityRuntimeID: 7, Position: at.Add(up)},
		"MoveActorDelta":    &packet.MoveActorDelta{EntityRuntimeID: 7, PositionY: some(float32(64 + eyeHeight))},
	} {
		p.Position[1] = 0
		if s.receive(pk); !near(p.Position, at, 1e-4) {
			t.Error(name, p.Position)
		}
	}
	if s.receive(&packet.MoveActorAbsolute{EntityRuntimeID: 8, Position: at}); s.actors[8].Position != at {
		t.Error("a pig has its feet there", s.actors[8].Position)
	}
}

// A player whom the server takes off the list right after adding it keeps the
// skin, and all skins together have a limit.
func TestSkinsOutliveTheList(t *testing.T) {
	s, _ := joinedSession(t, nil, nil)
	skin := markedSkin(0x123456)
	p := joinPlayer(t, s, 7, "Hidden", vec{1, 64, 1}, 0, skinOf(skin, nil), flagsOf())
	receive(t, s, &packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionRemove, UUID: p.uuid}}})
	if len(s.players) != 0 || s.skinBytes != 0 || s.looks(p).skin == nil || s.looks(p).skin.Pix[1] != skin.Pix[1] {
		t.Error("the skin is gone", len(s.players), s.skinBytes)
	}
	s.skinBytes = maxSkinBytes - 100
	late := joinPlayer(t, s, 9, "Late", vec{1, 64, 1}, 0, skinOf(skin, nil), flagsOf())
	if l := s.looks(late); l.skin != nil || l.problem == "" {
		t.Error("beyond the limit")
	}
}

// The body that a camera outside of the player sees wears the skin of the login,
// until the server gives the player another one.
func TestTheOwnBodyWearsItsSkin(t *testing.T) {
	s, _ := plainsSession(t, nil, nil)
	s.freeCamera = &cameraPose{Position: vec{.5, 5.2, 4}, Yaw: 180}
	colours := func() (dark, red, shown int) {
		s.hideBody = true
		without := s.render(320, 180, defaults)
		s.hideBody = false
		with := s.render(320, 180, defaults)
		for y := range 180 {
			for x := range 320 {
				c := with.RGBAAt(x, y)
				if c == without.RGBAAt(x, y) {
					continue
				}
				shown++
				dark += boolInt(c.R < 24 && c.G < 24 && c.B < 24)
				red += boolInt(c.R > 2*c.G && c.R > 2*c.B)
			}
		}
		return dark, red, shown
	}
	s.skin = loginSkin(plainLogin())
	stepTicks(s, 1)
	picture(t, "own-body", s.render(640, 360, defaults))
	if dark, red, shown := colours(); shown < 1000 || dark*10 > shown || red*2 > shown {
		t.Errorf("of %d pixels %d are black and %d red", shown, dark, red)
	}
	id := uuid.New()
	receive(t, s, &packet.PlayerList{Entries: []protocol.PlayerListEntry{{UUID: id, EntityUniqueID: s.data.EntityUniqueID, Username: "Tester", Skin: skinOf(s.skin, nil)}}})
	changed := drawn(64, 64, func(int, int) color.NRGBA { return color.NRGBA{220, 30, 30, 255} })
	receive(t, s, &packet.PlayerSkin{UUID: id, Skin: skinOf(changed, nil)})
	stepTicks(s, 1)
	if _, red, shown := colours(); red*10 < shown*8 {
		t.Errorf("of %d pixels %d are red after the change", shown, red)
	}
}
