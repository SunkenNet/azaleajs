package entitymodel

import (
	"testing"

	"azaleajs/internal/registry"
	"azaleajs/internal/world"

	"github.com/go-gl/mathgl/mgl32"
)

type solidRequest struct {
	width, height uint32
	rgba          []byte
}

type fakeTextures struct {
	files     map[string]uint32
	requested []string
	solids    map[string]solidRequest
	ids       map[string]uint32
}

func newFakeTextures(files map[string]uint32) *fakeTextures {
	return &fakeTextures{files: files, solids: map[string]solidRequest{}, ids: map[string]uint32{}}
}

func (f *fakeTextures) Texture(assetPath string) (uint32, bool) {
	f.requested = append(f.requested, assetPath)
	id, ok := f.files[assetPath]
	return id, ok
}

func (f *fakeTextures) Solid(key string, width, height uint32, rgba []byte) uint32 {
	if id, ok := f.ids[key]; ok {
		return id
	}
	f.solids[key] = solidRequest{width, height, append([]byte(nil), rgba...)}
	f.ids[key] = uint32(1000 + len(f.ids))
	return f.ids[key]
}

type scene struct {
	models   map[string]*Model
	buffer   VertexBuffer
	animator *Animator
	textures *fakeTextures
}

func newScene(files map[string]uint32) *scene {
	models := Builtin()
	return &scene{models: models, buffer: BuildVertexBuffer(models), animator: NewAnimator(), textures: newFakeTextures(files)}
}

func (s *scene) frame(instances []Instance, path [][3]float64, dt float32) Frame {
	return s.animator.Frame(s.models, s.buffer, instances, path, dt, s.textures)
}

func pig(handle world.Entity, x, y, z float64) Instance {
	return Instance{Handle: handle, Kind: registry.EntityKindPig, Pos: [3]float64{x, y, z}, Width: 0.9, Height: 0.9}
}

func translation(m mgl32.Mat4) mgl32.Vec3 { return m.Col(3).Vec3() }

func TestKindColor(t *testing.T) {
	if got := kindDebugName(registry.EntityKindZombieVillager); got != "ZombieVillager" {
		t.Errorf("debug name %q", got)
	}
	// FNV-1a("Pig") = 3444018991, hue 151 (sector 2); FNV-1a("ZombieVillager") = 125830817, hue 17 (sector 0)
	if got := kindColor(registry.EntityKindPig); got != [3]uint8{80, 229, 157} {
		t.Errorf("pig %v", got)
	}
	if got := kindColor(registry.EntityKindZombieVillager); got != [3]uint8{229, 122, 80} {
		t.Errorf("zombie villager %v", got)
	}
}

func TestPigIsAShadedBox(t *testing.T) {
	s := newScene(nil)
	frame := s.frame([]Instance{pig(1, 10, 64, 20)}, nil, 0.05)
	if len(frame.Transforms) != 1 || len(frame.Draws) != 1 {
		t.Fatalf("%d transforms, %d draws", len(frame.Transforms), len(frame.Draws))
	}
	solid, ok := s.textures.solids["azaleajs:solid/50e59d"]
	if !ok {
		t.Fatalf("solids %v", s.textures.solids)
	}
	want := []byte{40, 114, 78, 255, 80, 229, 157, 255, 64, 183, 125, 255, 64, 183, 125, 255, 48, 137, 94, 255, 48, 137, 94, 255}
	if solid.width != 6 || solid.height != 1 || string(solid.rgba) != string(want) {
		t.Errorf("solid %+v", solid)
	}
	draw := frame.Draws[0]
	if draw != (Draw{VertexOffset: s.buffer.Box.Offset, VertexCount: 36, TransformOffset: 0, Texture: s.textures.ids["azaleajs:solid/50e59d"]}) {
		t.Errorf("draw %+v", draw)
	}
	if got := apply(frame.Transforms[0], mgl32.Vec3{0.5, 1, 0}); !nearVec3(got, mgl32.Vec3{10.45, 64.9, 20}) {
		t.Errorf("box corner %v", got)
	}
}

func TestBoxYaw(t *testing.T) {
	s := newScene(nil)
	instance := pig(1, 0, 0, 0)
	instance.Yaw = 90
	frame := s.frame([]Instance{instance}, nil, 0.05)
	if got := apply(frame.Transforms[0], mgl32.Vec3{0.5, 0, 0}); !nearVec3(got, mgl32.Vec3{0, 0, 0.45}) {
		t.Errorf("rotated corner %v", got)
	}
}

func TestSmoothingFollowsAndJumps(t *testing.T) {
	s := newScene(nil)
	s.frame([]Instance{pig(1, 0, 64, 0)}, nil, 0.05)
	frame := s.frame([]Instance{pig(1, 5, 64, 0)}, nil, 0.05)
	smoothing := 1 - exp32(-1)
	if got := translation(frame.Transforms[0]); !nearVec3(got, mgl32.Vec3{5 * smoothing, 64, 0}) {
		t.Errorf("smoothed to %v", got)
	}
	frame = s.frame([]Instance{pig(1, 100, 64, 0)}, nil, 0.05)
	if got := translation(frame.Transforms[0]); got != (mgl32.Vec3{100, 64, 0}) {
		t.Errorf("did not jump: %v", got)
	}
}

func TestLimbSwingGrowsWithSpeed(t *testing.T) {
	s := newScene(nil)
	for i := range 20 {
		step := float64(i)
		s.frame([]Instance{
			pig(1, 0, 64, 0),
			pig(2, step*0.02, 64, 0),
			pig(3, step*0.2, 64, 0),
		}, nil, 0.05)
	}
	still, slow, fast := s.animator.states[1], s.animator.states[2], s.animator.states[3]
	if still.limbAmp != 0 || still.limbPos != 0 {
		t.Errorf("standing entity swings: %+v", *still)
	}
	if !(slow.limbAmp > 0 && fast.limbAmp > slow.limbAmp && fast.limbPos > slow.limbPos) {
		t.Errorf("slow %+v fast %+v", *slow, *fast)
	}
	if fast.limbAmp > 1 {
		t.Errorf("amplitude %v over 1", fast.limbAmp)
	}
}

func TestDisappearedEntitiesAreForgotten(t *testing.T) {
	s := newScene(nil)
	s.frame([]Instance{pig(1, 0, 64, 0), pig(2, 3, 64, 0)}, nil, 0.05)
	s.frame([]Instance{pig(2, 3, 64, 0)}, nil, 0.05)
	if _, ok := s.animator.states[1]; ok || len(s.animator.states) != 1 {
		t.Errorf("states %v", s.animator.states)
	}
	frame := s.frame([]Instance{pig(1, 50, 64, 0)}, nil, 0.05)
	if got := translation(frame.Transforms[0]); got != (mgl32.Vec3{50, 64, 0}) {
		t.Errorf("a returning entity starts where it is, not at %v", got)
	}
}

func TestHuskIsAScaledHumanoid(t *testing.T) {
	const huskTexture = 7
	s := newScene(map[string]uint32{"textures/entity/zombie/husk.png": huskTexture})
	husk := Instance{Handle: 1, Kind: registry.EntityKindHusk, Pos: [3]float64{10, 64, 20}, Width: 0.6, Height: 1.95}
	frame := s.frame([]Instance{husk}, nil, 0.05)

	zombie := s.models[ModelZombie]
	if len(frame.Draws) != 1 || len(frame.Transforms) != len(zombie.DefaultTransforms) {
		t.Fatalf("%d draws, %d transforms", len(frame.Draws), len(frame.Transforms))
	}
	if got := frame.Draws[0]; got != (Draw{VertexOffset: 432, VertexCount: 252, TransformOffset: 0, Texture: huskTexture}) {
		t.Errorf("draw %+v", got)
	}
	if len(s.textures.requested) != 1 || s.textures.requested[0] != "textures/entity/zombie/husk.png" {
		t.Errorf("requested %v", s.textures.requested)
	}
	if len(s.textures.solids) != 0 {
		t.Errorf("solids %v", s.textures.solids)
	}

	// model pixels are y-down and 16 to a block; the 1.0625 scale applies
	// to the 1.501 block shift too
	body := frame.Transforms[zombie.Root.Children["body"].ID]
	neck := apply(body, mgl32.Vec3{0, 0, 0})
	feet := apply(body, mgl32.Vec3{0, 24, 0})
	side := apply(body, mgl32.Vec3{4, 24, 0})
	if !nearVec3(neck, mgl32.Vec3{10, 64 + 1.501*1.0625, 20}) {
		t.Errorf("neck at %v", neck)
	}
	if !nearVec3(feet, mgl32.Vec3{10, 64 + 0.001*1.0625, 20}) {
		t.Errorf("feet at %v", feet)
	}
	if !nearVec3(side, mgl32.Vec3{10 + 0.25*1.0625, 64 + 0.001*1.0625, 20}) {
		t.Errorf("model +x at %v", side)
	}
}

func TestHumanoidYawAndPitch(t *testing.T) {
	s := newScene(map[string]uint32{"textures/entity/zombie/zombie.png": 3})
	zombie := Instance{Handle: 1, Kind: registry.EntityKindZombie, Pos: [3]float64{0, 0, 0}, Yaw: 90, Pitch: 30}
	frame := s.frame([]Instance{zombie}, nil, 0.05)
	model := s.models[ModelZombie]
	head := frame.Transforms[model.Root.Children["head"].ID]
	// yaw 90 faces -x; the face is at model -z
	face := apply(head, mgl32.Vec3{0, 0, -4}).Sub(apply(head, mgl32.Vec3{0, 0, 0}))
	if !(face[0] < -0.2 && face[1] < -0.1 && near(face[2], 0)) {
		t.Errorf("face direction %v", face)
	}
}

func TestMissingSkinFallsBackToABox(t *testing.T) {
	s := newScene(nil)
	frame := s.frame([]Instance{{Handle: 1, Kind: registry.EntityKindDrowned, Width: 0.6, Height: 1.95}}, nil, 0.05)
	if len(frame.Transforms) != 1 || frame.Draws[0].VertexOffset != s.buffer.Box.Offset {
		t.Fatalf("frame %+v", frame.Draws)
	}
	if s.textures.requested[0] != "textures/entity/zombie/drowned.png" {
		t.Errorf("requested %v", s.textures.requested)
	}
}

func TestHumanoidSkins(t *testing.T) {
	cases := map[registry.EntityKind]humanoidSkin{
		registry.EntityKindPlayer:  {ModelPlayer, "textures/entity/player/wide/steve.png", 0.9375},
		registry.EntityKindZombie:  {ModelZombie, "textures/entity/zombie/zombie.png", 1},
		registry.EntityKindHusk:    {ModelZombie, "textures/entity/zombie/husk.png", 1.0625},
		registry.EntityKindDrowned: {ModelZombie, "textures/entity/zombie/drowned.png", 1},
	}
	for kind, want := range cases {
		if got, ok := humanoidModel(kind); !ok || got != want {
			t.Errorf("%s: %+v", kind.Name(), got)
		}
	}
	if _, ok := humanoidModel(registry.EntityKindZombieVillager); ok {
		t.Error("zombie villager has no humanoid skin")
	}
}

func TestPathBoxes(t *testing.T) {
	s := newScene(nil)
	path := [][3]float64{{0, 64, 0}, {0, 64, 2}, {0, 64, 2}, {1, 65, 2}}
	frame := s.frame(nil, path, 0.05)
	// four markers and the two segments of non-zero length
	if len(frame.Transforms) != 6 || len(frame.Draws) != 6 {
		t.Fatalf("%d transforms, %d draws", len(frame.Transforms), len(frame.Draws))
	}
	if _, ok := s.textures.solids["azaleajs:solid/ffd600"]; !ok {
		t.Errorf("solids %v", s.textures.solids)
	}
	for i, draw := range frame.Draws {
		if draw.TransformOffset != uint32(i) || draw.VertexOffset != s.buffer.Box.Offset {
			t.Errorf("draw %d %+v", i, draw)
		}
	}
	marker := frame.Transforms[0]
	if got := apply(marker, mgl32.Vec3{0.5, 1, 0.5}); !nearVec3(got, mgl32.Vec3{0.1, 64.15, 0.1}) {
		t.Errorf("marker corner %v", got)
	}
	segment := frame.Transforms[1]
	if got := apply(segment, mgl32.Vec3{0, 1, 0}); !nearVec3(got, mgl32.Vec3{0, 64.05, 2}) {
		t.Errorf("segment end %v", got)
	}
	if got := apply(segment, mgl32.Vec3{0, 0, 0}); !nearVec3(got, mgl32.Vec3{0, 64.05, 0}) {
		t.Errorf("segment start %v", got)
	}
	diagonal := frame.Transforms[4]
	if got := apply(diagonal, mgl32.Vec3{0, 1, 0}); !nearVec3(got, mgl32.Vec3{1, 65.05, 2}) {
		t.Errorf("diagonal end %v", got)
	}
}

func TestMaxTransformsCapsBoxes(t *testing.T) {
	s := newScene(nil)
	instances := make([]Instance, 20000)
	for i := range instances {
		instances[i] = pig(world.Entity(i+1), float64(i), 64, 0)
	}
	path := make([][3]float64, 100)
	for i := range path {
		path[i] = [3]float64{float64(i), 64, 0}
	}
	frame := s.frame(instances, path, 0.05)
	if len(frame.Transforms) > MaxTransforms || len(frame.Draws) != len(frame.Transforms) {
		t.Fatalf("%d transforms, %d draws", len(frame.Transforms), len(frame.Draws))
	}
	boxes := 0
	for _, draw := range frame.Draws {
		if draw.Texture == s.textures.ids["azaleajs:solid/50e59d"] {
			boxes++
		}
	}
	if boxes != MaxTransforms-entityTransformReserve+1 {
		t.Errorf("%d boxes", boxes)
	}
	if len(frame.Transforms) != MaxTransforms-1 && len(frame.Transforms) != MaxTransforms {
		t.Errorf("path did not fill up to the cap: %d", len(frame.Transforms))
	}
	// the entity that found the buffer full was still advanced, the rest were not
	if len(s.animator.states) != boxes+1 {
		t.Errorf("%d states", len(s.animator.states))
	}
}

func TestMaxTransformsCapsHumanoids(t *testing.T) {
	s := newScene(map[string]uint32{"textures/entity/zombie/zombie.png": 3})
	instances := make([]Instance, 3000)
	for i := range instances {
		instances[i] = Instance{Handle: world.Entity(i + 1), Kind: registry.EntityKindZombie}
	}
	frame := s.frame(instances, nil, 0.05)
	if len(frame.Transforms) != 16360 || len(frame.Draws) != 2045 {
		t.Errorf("%d transforms, %d draws", len(frame.Transforms), len(frame.Draws))
	}
}

func TestEmptyFrame(t *testing.T) {
	s := newScene(nil)
	frame := s.frame(nil, nil, 0.05)
	if len(frame.Transforms) != 0 || len(frame.Draws) != 0 || len(s.textures.solids) != 0 {
		t.Errorf("frame %+v", frame)
	}
}
