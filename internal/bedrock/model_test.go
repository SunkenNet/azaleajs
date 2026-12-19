package bedrock

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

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
