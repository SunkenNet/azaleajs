package bedrock

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

func fixtureSession(t *testing.T, dirs ...string) *session {
	t.Helper()
	var paths []string
	for _, d := range dirs {
		paths = append(paths, filepath.Join("..", "..", "bedrock", "fixtures", d))
	}
	layers, err := layersFromDirs(paths)
	if err != nil {
		t.Fatal(err)
	}
	s := newReplaySession(layers)
	for _, p := range s.assets.problems {
		t.Error(p)
	}
	return s
}

func addFloor(s *session, block string, y int) {
	s.names = append(s.names, block)
	id := len(s.names) - 1
	s.palette[uint32(1000+id)] = uint16(id)
	for cx := int32(-1); cx <= 0; cx++ {
		for cz := int32(-1); cz <= 0; cz++ {
			s.columns[protocol.ChunkPos{cx, cz}] = new(column)
		}
	}
	for x := int32(-16); x < 16; x++ {
		for z := int32(-16); z < 16; z++ {
			s.update(protocol.BlockPos{x, int32(y), z}, uint32(1000+id))
		}
	}
}

func spawnActor(s *session, id uint64, kind string, pos vec, yaw float32) *actor {
	a := &actor{ID: id, unique: int64(id), Kind: kind, Position: pos, Yaw: yaw, Width: 1.25, Height: 1.5}
	s.actors[id] = a
	return a
}

func dump(t *testing.T, s *session, name string) {
	dir := os.Getenv("AZALEAJS_DEBUG_RENDER")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, s.render(640, 360, defaults))
}

func TestDebugProbe(t *testing.T) {
	s := fixtureSession(t, "probe")
	addFloor(s, "white_concrete", -1)
	spawnActor(s, 1, "azaleajs:probe", vec{.5, 0, .5}, 180)
	for range 20 {
		s.tick++
		s.animateActors()
	}
	a := s.actors[1]
	if a.posed == nil {
		t.Fatal(a.Model)
	}
	s.freeCamera = &cameraPose{Position: vec{.5, 1.55, -2.3}}
	s.freeCamera.Yaw, s.freeCamera.Pitch = 0, 0
	dump(t, s, "front")
	s.freeCamera = &cameraPose{Position: vec{3, 2.2, -1.2}, Yaw: 60, Pitch: 15}
	dump(t, s, "side")
	t.Log(a.Model.Controllers, a.Model.Textures, a.Model.Quads)
}

func TestDebugLantern(t *testing.T) {
	s := fixtureSession(t, "lantern")
	addFloor(s, "white_concrete", -1)
	a := spawnActor(s, 1, "labtest:lantern", vec{.5, 0, .5}, 180)
	a.Properties = map[string]any{"labtest:phase": 0.0}
	for range 10 {
		s.tick++
		s.animateActors()
	}
	s.freeCamera = &cameraPose{Position: vec{.5, 1.2, -1.6}}
	dump(t, s, "lantern-front")
	s.freeCamera = &cameraPose{Position: vec{2.5, 2.5, 2.5}, Yaw: 135, Pitch: 35}
	dump(t, s, "lantern-corner")
	a.Properties["labtest:phase"] = 1.0
	for range 30 {
		s.tick++
		s.animateActors()
	}
	s.freeCamera = &cameraPose{Position: vec{.5, 1.2, -1.6}}
	dump(t, s, "lantern-grown")
	t.Log(a.Model.Controllers, a.Model.Textures, a.Model.Variables, a.Model.Problems)
}

func TestFirstPersonArmOnlyWithAttachedCamera(t *testing.T) {
	s := &session{terrain: newTerrain(false), actors: map[uint64]*actor{}, pos: vec{.5, 1.62, .5}}
	attached := s.render(160, 90, defaults)
	s.freeCamera = &cameraPose{Position: s.pos, Yaw: s.yaw, Pitch: s.pitch}
	s.hideBody = true
	detached := s.render(160, 90, defaults)
	changed := 0
	for y := range 90 {
		for x := range 160 {
			if attached.RGBAAt(x, y) == detached.RGBAAt(x, y) {
				continue
			}
			changed++
			if x < 80 || y < 45 {
				t.Fatalf("arm drawn outside the lower right quarter at %d,%d", x, y)
			}
		}
	}
	if changed < 200 {
		t.Fatalf("arm covers %d pixels", changed)
	}
}

func TestOwnBodyOnlyWithDetachedCamera(t *testing.T) {
	s := &session{terrain: newTerrain(false), actors: map[uint64]*actor{}, pos: vec{.5, 1.62, .5}}
	s.freeCamera = &cameraPose{Position: vec{.5, 1.2, 3.5}, Yaw: 180}
	withBody := s.render(160, 90, defaults)
	s.hideBody = true
	without := s.render(160, 90, defaults)
	changed, minX, maxX := 0, 160, 0
	for y := range 90 {
		for x := range 160 {
			if withBody.RGBAAt(x, y) != without.RGBAAt(x, y) {
				changed++
				minX, maxX = min(minX, x), max(maxX, x)
			}
		}
	}
	if changed < 300 || minX < 50 || maxX > 110 {
		t.Fatalf("body covers %d pixels between x %d and %d", changed, minX, maxX)
	}
}

// Geometries of the first format build on others, whichever file has them: a bone
// has of the base's what it does not say, and its cubes come to the base's unless
// it resets them.
func TestGeometriesThatBuildOnOthers(t *testing.T) {
	a := emptyAssets()
	for _, file := range []string{
		`{"geometry.helmet:geometry.armour":{"bones":[{"name":"arm","reset":true},{"name":"plume","pivot":[0,30,0],"cubes":[{"origin":[0,30,0],"size":[1,2,1],"uv":[0,0]}]}]},
		  "geometry.wool:geometry.body":{"bones":[{"name":"Head","cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[0,32],"inflate":0.5}]}]},
		  "geometry.armour:geometry.body":{"bones":[{"name":"head","inflate":1},{"name":"arm","inflate":0.5},{"name":"hat","neverRender":false}]}}`,
		`{"geometry.body":{"texturewidth":64,"textureheight":32,"bones":[{"name":"head","pivot":[0,24,0],"cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[0,0]}]},
			{"name":"arm","pivot":[-5,22,0],"cubes":[{"origin":[-8,12,-2],"size":[4,12,4],"uv":[40,16]}]},{"name":"hat","parent":"head","neverRender":true,"cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[32,0]}]}]},
		  "geometry.ring:geometry.chain":{"bones":[{"name":"a"}]},"geometry.chain:geometry.ring":{"bones":[{"name":"b"}]},"geometry.orphan:geometry.nowhere":{"bones":[{"name":"alone"}]}}`,
	} {
		if err := a.parseGeometry([]byte(file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.buildBased(); err != nil {
		t.Fatal(err)
	}
	cubes := func(id, name string) []cube {
		g := a.geometries[id]
		if g == nil {
			t.Fatal("no", id)
		}
		if i, ok := g.index[name]; ok {
			return g.bones[i].cubes
		}
		return nil
	}
	helmet := a.geometries["geometry.helmet"]
	if helmet.texH != 32 || helmet.bones[helmet.index["arm"]].pivot != (mgl64.Vec3{5, 22, 0}) || helmet.bones[helmet.index["hat"]].parent != "head" {
		t.Error("the helmet has not what its bases say")
	}
	if c := cubes("geometry.helmet", "head"); len(c) != 1 || c[0].from != (mgl64.Vec3{-5, 23, -5}) {
		t.Error("the helmet's head", c)
	}
	if len(cubes("geometry.helmet", "arm")) != 0 || len(cubes("geometry.helmet", "hat")) != 1 || len(cubes("geometry.helmet", "plume")) != 1 || len(cubes("geometry.body", "hat")) != 0 {
		t.Error("the helmet's other bones")
	}
	if c := cubes("geometry.wool", "head"); len(c) != 2 || c[0].from != (mgl64.Vec3{-4, 24, -4}) || c[1].from != (mgl64.Vec3{-4.5, 23.5, -4.5}) {
		t.Error("wool lies over the head", c)
	}
	if a.geometries["geometry.orphan"] == nil || a.geometries["geometry.ring"] == nil {
		t.Error("a base that is missing, or a ring of them")
	}
}

// A server cannot fill the memory with models on a large base.
func TestManyGeometriesOnALargeBase(t *testing.T) {
	var file strings.Builder
	file.WriteString(`{"geometry.base":{"bones":[{"name":"b","cubes":[{"origin":[0,0,0],"size":[1,1,1],"uv":[0,0]}`)
	for range 20000 {
		file.WriteString(`,{"origin":[0,0,0],"size":[1,1,1],"uv":[0,0]}`)
	}
	file.WriteString("]}]}")
	for i := range 5000 {
		fmt.Fprintf(&file, `,"geometry.g%d:geometry.base":{"bones":[]}`, i)
	}
	file.WriteString("}")
	a := emptyAssets()
	if err := a.parseGeometry([]byte(file.String())); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := a.buildBased(); err == nil || len(a.geometries) > 200 {
		t.Errorf("%d geometries of 20000 cubes: %v", len(a.geometries), err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Error("it took", took)
	}
}

func TestPatternsOfBones(t *testing.T) {
	for _, c := range []struct {
		glob, name string
		want       bool
	}{{"*", "", true}, {"*", "arm", true}, {"arm", "arm", true}, {"arm", "arms", false}, {"arm*", "arm", true}, {"arm*", "armour", true}, {"arm*", "leg", false},
		{"*saddle*", "leftsaddlebag", true}, {"*saddle*", "sad", false}, {"*bag", "leftbag", true}, {"*bag", "bags", false}, {"a*b*c", "aXbYc", true}, {"a*b*c", "acb", false}, {"", "x", false}, {"ab*ba", "aba", false}} {
		if got := globMatch(c.glob, c.name); got != c.want {
			t.Errorf("%q and %q: %v", c.glob, c.name, got)
		}
	}
	// Later patterns win, also those of one entry.
	a := emptyAssets()
	if err := a.parseRenderers([]byte(`{"render_controllers":{"controller.render.x":{"geometry":"geometry.default","textures":[],"materials":[],"part_visibility":[{"*":false,"Arm":true,"arm_*":false,"arm_left":true}]}}}`)); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, p := range a.renderers["controller.render.x"].visibility {
		got = append(got, p.glob)
	}
	if strings.Join(got, " ") != "* arm arm_* arm_left" {
		t.Error("the patterns come as", got)
	}
}
