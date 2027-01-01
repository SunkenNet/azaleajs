package bedrock

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// ownPlayer has a player entity in the manner of the game's: its root controller
// plays other animations in the first person, and its render controller then hides
// all but an empty arm.
func ownPlayer() map[string][]byte {
	files := gamePack()
	files["entity/player.entity.json"] = []byte(`{"format_version":"1.10.0","minecraft:client_entity":{"description":{"identifier":"minecraft:player","materials":{"default":"entity_alphatest"},
		"textures":{"default":"textures/entity/hog"},"geometry":{"default":"geometry.humanoid.custom"},"animations":{"root":"controller.animation.player.root","pose":"animation.player.pose","up":"animation.player.up"},
		"scripts":{"animate":["root"]},"render_controllers":[{"controller.render.player.first":"v.is_first_person"},{"controller.render.player.third":"!v.is_first_person"}],"enable_attachables":true}}}`)
	files["animation_controllers/player.json"] = []byte(`{"format_version":"1.10.0","animation_controllers":{"controller.animation.player.root":{"initial_state":"first","states":{
		"first":{"animations":["pose",{"up":"v.is_sneaking"}],"transitions":[{"third":"!v.is_first_person"}]},"third":{"transitions":[{"first":"v.is_first_person"}]}}}}}`)
	files["animations/player.json"] = []byte(`{"format_version":"1.8.0","animations":{
		"animation.player.pose":{"loop":true,"bones":{"body":{"rotation":["q.target_x_rotation",0,0]},
			"rightarm":{"position":[13.5,"-10 - 10 * (1 - v.player_arm_height)",12],"rotation":[95,-45,115]},
			"leftarm":{"position":[0,"-10 * (1 - c.player_offhand_arm_height)",0]},
			"rightitem":{"position":[0,"q.get_default_bone_pivot('rightarm',1) - q.get_default_bone_pivot('rightitem',1) - 7","-q.get_default_bone_pivot('rightitem',2)"]}}},
		"animation.player.up":{"loop":true,"bones":{"rightarm":{"position":[0,4,0]}}}}}`)
	files["render_controllers/player.json"] = []byte(`{"format_version":"1.8.0","render_controllers":{
		"controller.render.player.first":{"geometry":"geometry.default","materials":[{"*":"material.default"}],"textures":["texture.default"],"part_visibility":[{"*":false,"rightArm":"q.get_equipped_item_name(0, 1) == ''"}]},
		"controller.render.player.third":{"geometry":"geometry.default","materials":[{"*":"material.default"}],"textures":["texture.default"]}}}`)
	return files
}

// gameSession joins over a copy of a game's pack with these files.
func gameSession(t testing.TB, files map[string][]byte, setup func(*minecraft.GameData)) *session {
	t.Helper()
	s, _ := plainsSession(t, nil, setup)
	s.usePacks(loadAssetsOver(gameFiles(t, files), nil))
	stepTicks(s, 2)
	return s
}

func handItems(d *minecraft.GameData) {
	d.Items = []protocol.ItemEntry{{Name: "minecraft:compass", RuntimeID: 400}, {Name: "minecraft:bow", RuntimeID: 401}}
}

// armAt are the corners of the lit side of the arm in the picture.
func armAt(s *session) [4][2]float64 {
	m := s.arms(s.firstPerson())
	cam := handCamera(1920, 1111)
	var out [4][2]float64
	if len(m.quads) == 0 {
		return out
	}
	for k, c := range m.quads[faceWest].corners {
		x, y := cam.screen(cam.view(c))
		out[k] = [2]float64{math.Round(float64(x)), math.Round(float64(y))}
	}
	return out
}

// The arm stands where the game's own animations put it, whether there is a copy
// of its pack or not, and stays there while the player looks up and down.
func TestTheArmInTheFirstPerson(t *testing.T) {
	plain, _ := plainsSession(t, nil, nil)
	s := gameSession(t, ownPlayer(), handItems)
	if s.own.animator.entity == playerEntity {
		t.Fatal("the player of the pack is not used")
	}
	want := armAt(plain)
	if want == ([4][2]float64{}) {
		t.Fatal("no arm")
	}
	for _, pitch := range []float32{0, 60, -80} {
		s.pitch = pitch
		stepTicks(s, 1)
		if got := armAt(s); got != want {
			t.Errorf("looking %g down the arm is at %v, not %v", pitch, got, want)
		}
	}
	s.pitch = 0
	// Two cubes: the arm and its sleeve, and nothing of the body around it.
	if n := len(s.arms(s.firstPerson()).quads); n != 12 {
		t.Errorf("%d sides of the body show", n)
	}
	// What the animations add is seen.
	s.sneak = true
	stepTicks(s, 1)
	if got := armAt(s); got == want {
		t.Error("the animation for sneaking does not move the arm")
	}
	s.sneak = false
	// An item takes its place.
	s.receive(&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: stackItem(400, 1)})
	stepTicks(s, 1)
	if n := len(s.arms(s.firstPerson()).quads); n != 0 {
		t.Errorf("%d sides of the arm show beside an item", n)
	}
	// From outside the body is there.
	s.freeCamera = lookAt(vec{.5, 6, -4}, vec{.5, 5, .5})
	stepTicks(s, 1)
	if r := s.own.animator.pose; len(r) != 1 || r[0].renderer != "controller.render.player.third" {
		t.Errorf("seen from outside it is drawn by %v", r)
	}
}

// The corners of pixels of a flat item, measured in a picture of the game that is
// 1111 high: the same place for every item.
func TestAFlatItemInTheHand(t *testing.T) {
	files := ownPlayer()
	files["textures/item_texture.json"] = []byte(`{"texture_data":{"compass":{"textures":"textures/items/compass"}}}`)
	files["textures/items/compass.png"] = pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return opaque(0xff0000) }))
	s := gameSession(t, files, handItems)
	s.receive(&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: stackItem(400, 1)})
	stepTicks(s, 1)
	v := s.firstPerson()
	// The player in the picture had breathed in by a third of a unit.
	v.breath = 1. / 3
	held := s.heldModels(v)
	if len(held) != 1 {
		t.Fatalf("%d items are held", len(held))
	}
	cam := handCamera(1920, 1111)
	// The side that looks at the eyes, from its upper left corner.
	front := held[0].quads[0].corners
	at := func(u, v float32) [2]float64 {
		p := front[0].Add(front[1].Sub(front[0]).Mul(u / 16)).Add(front[3].Sub(front[0]).Mul(v / 16))
		x, y := cam.screen(cam.view(p))
		return [2]float64{float64(x), float64(y)}
	}
	for _, c := range []struct {
		u, v float32
		x, y float64
	}{{3, 9, 1487, 999}, {5, 9, 1551, 1007}, {8, 8, 1654, 958}, {9, 6, 1658, 838}, {10, 8, 1761, 963}, {2, 4, 1404, 787}, {5, 2, 1452, 685}} {
		if got := at(c.u, c.v); math.Hypot(got[0]-c.x, got[1]-c.y) > 5 {
			t.Errorf("pixel %g,%g is at %.0f, not at %g,%g", c.u, c.v, got, c.x, c.y)
		}
	}
	// A swing takes it away and brings it back.
	rest := at(8, 8)
	move := func(t float64) float64 {
		s.own.animator.vars["attack_time"] = num(t)
		front = s.heldModels(v)[0].quads[0].corners
		p := at(8, 8)
		return math.Hypot(p[0]-rest[0], p[1]-rest[1])
	}
	if a, b, c := move(.3), move(.999), move(0); a < 200 || b > 30 || c != 0 {
		t.Errorf("a swing moves it by %.0f, at its end by %.0f and after it by %.0f pixels", a, b, c)
	}
	// The other hand has the mirror image of the place.
	left, ok := s.itemBeforeEyes(s.own.items[slotMainHand].stack, &v, "leftitem")
	right, _ := s.itemBeforeEyes(s.own.items[slotMainHand].stack, &firstPerson{}, "rightitem")
	if !ok || math.Abs(float64(left.quads[0].corners[0].Add(left.quads[0].corners[2])[0]+right.quads[1].corners[0].Add(right.quads[1].corners[2])[0])) > .2 {
		t.Error("the left hand", left.quads[0].corners, right.quads[1].corners)
	}
}

// A texture mesh makes boxes of the pixels of a picture, as on a bow.
func TestTextureMeshes(t *testing.T) {
	a := emptyAssets()
	if err := a.parseGeometry([]byte(`{"format_version":"1.16.0","minecraft:geometry":[{"description":{"identifier":"geometry.bow","texture_width":16,"texture_height":16},
		"bones":[{"name":"rightItem","texture_meshes":[{"texture":"default","position":[2,1,-2],"local_pivot":[6,0,6],"rotation":[0,0,90]}]}]}]}`)); err != nil {
		t.Fatal(err)
	}
	im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 4; y < 8; y++ {
		for x := 6; x < 9; x++ {
			im.Set(x, y, color.NRGBA{200, 100, 0, 255})
		}
	}
	a.images["textures/bow"] = im
	g := a.geometries["geometry.bow"]
	m := &animator{entity: &clientEntity{id: "test", textures: map[string]string{"default": "textures/bow"}}, assets: a}
	p := posedModel{}
	m.standUp(&p, renderedModel{geometry: g, pose: identityPose(g)}, mgl64.Ident4(), []mgl64.Mat4{mgl64.Ident4()}, 0, im)
	// Two sides and four edges.
	if len(p.quads) != 6 {
		t.Fatalf("%d sides", len(p.quads))
	}
	lo, hi := vec{99, 99, 99}, vec{-99, -99, -99}
	for _, q := range p.quads[2:] {
		for _, c := range q.corners {
			for k := range 3 {
				lo[k], hi[k] = min(lo[k], c[k]), max(hi[k], c[k])
			}
		}
	}
	// The pixel at 6, 6 lies on the position. The turn about Z takes the columns
	// down, as it does with the cubes of a file, whose X is mirrored here.
	if want := (vec{-3, -2, -4}); !near(lo, want, 1e-4) {
		t.Errorf("it begins at %v, not %v", lo, want)
	}
	if size := hi.Sub(lo); !near(size, vec{1, 3, 4}, 1e-4) {
		t.Errorf("it is %v large", size)
	}
}

// An attachable whose bone has the name of the holder's takes its place by the
// pivots, as the bow does, and keeps the numbers of a bone with the same pivot.
func TestBonesNamedAfterTheHolders(t *testing.T) {
	h := holderOf(humanoid, identityPose(humanoid))
	for _, c := range []struct {
		pivot string
		want  mgl64.Vec3
	}{{"[0,0,0]", mgl64.Vec3{6, 15, 1}}, {"[-6,15,1]", mgl64.Vec3{0, 0, 0}}} {
		a := emptyAssets()
		if err := a.parseGeometry([]byte(`{"format_version":"1.16.0","minecraft:geometry":[{"description":{"identifier":"geometry.x"},"bones":[{"name":"rightitem","pivot":` + c.pivot + `}]}]}`)); err != nil {
			t.Fatal(err)
		}
		g := a.geometries["geometry.x"]
		m := g.attach(h, identityPose(g), &scope{host: fakeHost{}})[0]
		if got := m.Col(3).Vec3(); got.Sub(c.want).Len() > 1e-9 {
			t.Errorf("with the pivot %s it is moved by %v, not %v", c.pivot, got, c.want)
		}
	}
}
