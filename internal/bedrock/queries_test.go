package bedrock

import (
	"math"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestQueriesOfPlayersAndTheirEquipment(t *testing.T) {
	s, _ := plainsSession(t, itemPack(), testItems)
	receive(t, s,
		&packet.SyncActorProperty{PropertyData: map[string]any{"type": "minecraft:player", "properties": []any{
			map[string]any{"name": "test:level", "type": int32(0)}, map[string]any{"name": "test:mood", "type": int32(3), "enum": []any{"calm", "angry"}}}}},
		&packet.SetActorData{EntityRuntimeID: ownID, EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: 4}, {Index: 1, Value: 1}}}},
		&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: stackItem(5000, 1)},
		&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 12, NewItem: stackItem(5001, 9)},
		&packet.InventorySlot{WindowID: protocol.WindowIDOffHand, Slot: 0, NewItem: stackItem(344, 1)},
		&packet.InventoryContent{WindowID: protocol.WindowIDArmour, Content: []protocol.ItemInstance{stackItem(340, 1), {}, {}, {}, {}}})
	s.receive(&packet.AddActor{EntityUniqueID: 20, EntityRuntimeID: 20, EntityType: "minecraft:horse", Position: vec{.5, 4, .5}, Yaw: 45})
	other := joinPlayer(t, s, 7, "Rider", vec{3, 4, 3}, 0, skinOf(markedSkin(0x604020), nil), flagsOf(protocol.EntityDataFlagBaby, protocol.EntityDataFlagSneaking))
	receive(t, s, &packet.SetActorLink{EntityLink: protocol.EntityLink{RiddenEntityUniqueID: 20, RiderEntityUniqueID: 7, Type: protocol.EntityLinkRider}},
		&packet.MobEquipment{EntityRuntimeID: 7, NewItem: stackItem(5001, 1)})
	stepTicks(s, 3)
	eval := func(a *actor, src string) value {
		m, err := parseMolang(src)
		if err != nil {
			t.Fatal(src, err)
		}
		h := &actorHost{m: a.animator, a: a.animator.view}
		return m.eval(h.scope())
	}
	own := s.self()
	for src, want := range map[string]float64{
		"q.property('test:level')": 4, "q.property('test:mood') == 'angry'": 1, "q.has_property('test:none')": 0,
		"q.is_item_name_any('slot.weapon.mainhand', 0, 'minecraft:stick', 'test:sword')": 1, "q.is_item_name_any('slot.weapon.mainhand', 'test:wand')": 0,
		"q.is_item_name_any('slot.weapon.offhand', 0, 'minecraft:stick')": 1, "q.is_item_name_any('slot.inventory', 3, 'test:wand')": 1,
		"q.is_item_name_any('slot.armor.head', 0, 'minecraft:iron_helmet')": 1, "q.is_item_equipped('main_hand')": 1, "q.is_item_equipped(1)": 1,
		"q.get_equipped_item_name('main_hand') == 'test:sword'": 1, "q.equipped_item_is_attachable('main_hand')": 1, "q.equipped_item_is_attachable('off_hand')": 0,
		"q.equipment_count": 1, "q.has_armor_slot(0)": 1, "q.armor_material_slot(0)": 2, "q.is_local_player": 1, "q.is_sneaking": 0,
	} {
		if got := eval(own, src); got.n != want {
			t.Errorf("own %s = %v, want %v", src, got.n, want)
		}
	}
	for src, want := range map[string]float64{
		"q.is_baby": 1, "q.is_sneaking": 1, "q.is_local_player": 0, "q.is_item_name_any('slot.weapon.mainhand', 0, 'test:wand')": 1, "q.is_riding": 0,
		"q.is_riding_any_entity_of_type('minecraft:horse')": 1, "q.ride_body_y_rotation": 45, "q.get_name == 'Rider'": 1, "q.is_name_any('Alex', 'Rider')": 1,
		"q.is_item_equipped('off_hand')": 0, "q.has_cape": 0, "q.time_of_day >= 0": 1,
	} {
		if got := eval(other, src); got.n != want {
			t.Errorf("other %s = %v, want %v", src, got.n, want)
		}
	}
	if problems := strings.Join(own.animator.info().Problems, ";"); problems != "" {
		t.Error(problems)
	}
	eval(own, "q.is_ghost")
	if problems := strings.Join(own.animator.info().Problems, ";"); !strings.Contains(problems, "query.is_ghost is not worked out here") {
		t.Error("a query that reads 0 says so:", problems)
	}
}

func TestMathOfTheCurrentFormat(t *testing.T) {
	for src, want := range map[string]float64{
		"math.inverse_lerp(10, 20, 15)": .5, "math.inverse_lerp(20, 10, 12.5)": .75, "math.ease_in_quad(0, 10, 0.5)": 2.5, "math.ease_out_quad(0, 10, 0.5)": 7.5,
		"math.ease_in_out_quad(0, 10, 0.25)": 1.25, "math.ease_in_cubic(0, 8, 0.5)": 1, "math.ease_in_sine(0, 1, 1)": 1, "math.ease_out_expo(2, 4, 1)": 4, "math.ease_in_circ(0, 1, 0.6)": .2,
		"math.ease_out_bounce(0, 1, 1)": 1, "math.ease_in_back(0, 1, 0.5)": -.0876975, "math.ease_out_elastic(0, 1, 1)": 1, "math.ease_in_out_sine(0, 1, 0.5)": .5,
		"math.copy_sign(3, -1)": -3, "math.sign(-4)": -1, "math.min_angle(270)": -90, "math.hermite_blend(0.5)": .5, "math.lerprotate(350, 10, 0.5)": 360, "math.trunc(-2.7)": -2,
	} {
		m, err := parseMolang(src)
		if err != nil {
			t.Error(src, err)
			continue
		}
		if got := m.number(&scope{host: fakeHost{}, variables: map[string]value{}}); math.Abs(got-want) > 1e-6 {
			t.Errorf("%s = %v, want %v", src, got, want)
		}
	}
}

// A worn attachable hangs on the head and turns with it.
func TestWornAttachablesFollowTheirBone(t *testing.T) {
	files := itemPack()
	files["attachables/hat.json"] = []byte(`{"format_version":"1.10.0","minecraft:attachable":{"description":{"identifier":"minecraft:iron_helmet","materials":{"default":"entity"},"textures":{"default":"textures/entity/sword"},
		"geometry":{"default":"geometry.test.hat"},"render_controllers":["controller.render.test.sword"]}}}`)
	files["models/entity/hat.geo.json"] = []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.test.hat","texture_width":16,"texture_height":16},
		"bones":[{"name":"head","pivot":[0,24,0],"cubes":[{"origin":[-5,32,-5],"size":[10,6,10],"uv":[0,0]}]}]}]}`)
	s, _ := plainsSession(t, files, testItems)
	p := joinPlayer(t, s, 7, "Hatter", vec{.5, 4, 4}, 180, skinOf(markedSkin(0x604020), nil), flagsOf())
	receive(t, s, &packet.MobArmourEquipment{EntityRuntimeID: 7, Helmet: stackItem(340, 1)})
	stepTicks(s, 2)
	w := p.items[slotHead]
	if w == nil || w.animator == nil {
		t.Fatal("the hat has a model", s.problemList)
	}
	top := func() (high, side float32) {
		s.drawnBody(p)
		for _, q := range w.posed.quads {
			for _, c := range q.corners {
				high = max(high, c[1]-4)
				side = max(side, c[0]-.5)
			}
		}
		return high, side
	}
	high, straight := top()
	if high < 2.1 || high > 2.35 {
		t.Error("the hat is on the head", high)
	}
	p.HeadYaw = 225
	stepTicks(s, 1)
	if _, turned := top(); turned < straight*1.3 {
		t.Error("it turns with the head", straight, turned)
	}
	s.freeCamera = lookAt(vec{.5, 6, .8}, vec{.5, 5.4, 4})
	picture(t, "attachable-worn", s.shot(960, 540))
}

func (s *session) drawnBody(a *actor) { s.person(a) }

func TestLitParticlesAreDarkAtNight(t *testing.T) {
	s, _ := plainsSession(t, map[string][]byte{"textures/particle/dot.png": dotTexture,
		"particles/a.json": effectFile("test:lit", `"minecraft:emitter_rate_instant":{"num_particles":1},`+forever+`,"minecraft:particle_appearance_lighting":{},"minecraft:particle_appearance_billboard":{"size":[1,1],"uv":{"uv":[0,0],"uv_size":[1,1]}}`),
		"particles/b.json": effectFile("test:bright", `"minecraft:emitter_rate_instant":{"num_particles":1},`+forever+`,"minecraft:particle_appearance_billboard":{"size":[1,1],"uv":{"uv":[0,0],"uv_size":[1,1]}}`)}, nil)
	s.setTime(18000)
	s.emit("test:lit", vec{2, 6, 5})
	s.emit("test:bright", vec{-2, 6, 5})
	im, cam := renderAt(s, vec{0, 6, 0}, vec{0, 6, 5})
	if lit, bright := sample(im, vec{2, 6, 5}, cam), sample(im, vec{-2, 6, 5}, cam); lit[0] > 130 || bright[0] < 250 {
		t.Error(lit, bright)
	}
}
