package mesh

import (
	"reflect"
	"testing"
	"time"

	"azaleajs/internal/core"
)

func TestVisibilitySnapshotIndexing(t *testing.T) {
	v := VisibilitySnapshot{Radius: 1, Height: 2, Data: make([]float32, 18), CX: 10, CZ: 20, MinY: -4}
	for _, c := range []struct {
		dx, dy, dz int32
		want       int
		ok         bool
	}{
		{-1, 0, -1, 0, true}, {0, 0, 0, 4, true}, {1, 1, 1, 17, true}, {1, 0, 0, 5, true}, {0, 0, 1, 7, true},
		{2, 0, 0, 0, false}, {0, 2, 0, 0, false}, {0, -1, 0, 0, false}, {0, 0, -2, 0, false},
	} {
		got, ok := v.Index(c.dx, c.dy, c.dz)
		if got != c.want || ok != c.ok {
			t.Errorf("Index(%d, %d, %d) = %d %v", c.dx, c.dy, c.dz, got, ok)
		}
	}
	v.Data[4] = 0.5
	if depth, ok := v.SectionDepth(core.ChunkSectionPos{X: 10, Y: -4, Z: 20}); !ok || depth != 0.5 {
		t.Errorf("depth %v %v", depth, ok)
	}
	if v.SectionIsVisible(core.ChunkSectionPos{X: 10, Y: -4, Z: 20}) {
		t.Error("SectionIsVisible divides MinY by 16 again")
	}
	if !v.SectionIsVisible(core.ChunkSectionPos{X: 10, Y: 0, Z: 20}) || !v.IsVisible(0, 0, 0) || v.IsVisible(1, 0, 0) {
		t.Error("visibility")
	}
}

func TestPrioritize(t *testing.T) {
	v := VisibilitySnapshot{Radius: 1, Height: 2, Data: make([]float32, 18), CX: 10, CZ: 20, MinY: -4}
	v.Data[0] = 0.9
	v.Data[4] = 0.5
	v.Data[13] = 0.9
	v.Data[17] = 0.2
	dirty := map[core.ChunkSectionPos]struct{}{
		{X: 9, Y: -4, Z: 19}: {}, {X: 10, Y: -4, Z: 20}: {}, {X: 10, Y: -3, Z: 20}: {}, {X: 11, Y: -4, Z: 20}: {},
		{X: 50, Y: 50, Z: 50}: {},
	}
	got := prioritize(&v, dirty)
	want := []job{
		{0.9, core.ChunkSectionPos{X: 9, Y: -4, Z: 19}},
		{0.9, core.ChunkSectionPos{X: 10, Y: -3, Z: 20}},
		{0.5, core.ChunkSectionPos{X: 10, Y: -4, Z: 20}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func pollN(t *testing.T, m *Mesher, n int) []MeshResult {
	t.Helper()
	var out []MeshResult
	deadline := time.Now().Add(5 * time.Second)
	for len(out) < n {
		if r, ok := m.Poll(); ok {
			out = append(out, r)
			continue
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d results", len(out), n)
		}
		time.Sleep(time.Millisecond)
	}
	return out
}

func fullSnapshot(radius, height int32) VisibilitySnapshot {
	side := radius*2 + 1
	data := make([]float32, side*side*height)
	for i := range data {
		data[i] = float32(int32(i)/(side*side) + 1)
	}
	return VisibilitySnapshot{Radius: radius, Height: height, Data: data, MinY: testMinY / 16}
}

func TestMesherMeshesVisibleDirtySectionsDeepestFirst(t *testing.T) {
	a := loadTestAssets(t)
	w := newTestWorld()
	setBlocks(t, w, stone, core.BlockPos{X: 5, Y: 5, Z: 5}, core.BlockPos{X: 5, Y: 20, Z: 5})
	m := NewMesher(a, w, 1)
	defer m.Close()
	if m.World() != w || m.Workers() != 1 {
		t.Fatal("mesher")
	}

	m.SubmitChunk(core.ChunkPos{})
	m.SubmitSection(core.ChunkSectionPos{X: 1, Y: 0, Z: 1})
	m.SubmitSection(core.ChunkSectionPos{X: 5, Y: 0, Z: 5})
	time.Sleep(20 * time.Millisecond)
	if _, ok := m.Poll(); ok {
		t.Fatal("meshed before any visibility snapshot")
	}

	m.UpdateVisibility(fullSnapshot(5, testHeight/16))
	results := pollN(t, m, 5)
	var order []core.ChunkSectionPos
	for _, r := range results {
		order = append(order, r.Blocks.Section)
	}
	want := []core.ChunkSectionPos{{Y: 3}, {Y: 2}, {Y: 1}, {}, {X: 1, Z: 1}}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order %v, want %v", order, want)
	}
	if quads(t, results[2].Blocks) != 6 || quads(t, results[3].Blocks) != 6 || quads(t, results[0].Blocks) != 0 {
		t.Error("meshes")
	}
	time.Sleep(20 * time.Millisecond)
	if _, ok := m.Poll(); ok {
		t.Error("meshed a section of an unloaded chunk")
	}
	if m.AverageMeshTimeMs() < 0 || m.totalMeshes.Load() != 5 {
		t.Errorf("stats %v %d", m.AverageMeshTimeMs(), m.totalMeshes.Load())
	}

	m.SubmitSection(core.ChunkSectionPos{})
	m.UpdateVisibility(fullSnapshot(0, testHeight/16))
	if r := pollN(t, m, 1)[0]; r.Blocks.Section != (core.ChunkSectionPos{}) {
		t.Errorf("remeshed %v", r.Blocks.Section)
	}
}

func TestMesherWorkerCount(t *testing.T) {
	m := NewMesher(loadTestAssets(t), newTestWorld(), 3)
	if m.Workers() != 3 {
		t.Fatal(m.Workers())
	}
	m.SetWorkers(1)
	if m.Workers() != 1 {
		t.Error(m.Workers())
	}
	m.SetWorkers(4)
	if m.Workers() != 4 {
		t.Error(m.Workers())
	}
	m.SubmitChunk(core.ChunkPos{})
	m.UpdateVisibility(fullSnapshot(1, testHeight/16))
	pollN(t, m, testHeight/16)
	m.Close()
	m.Close()
	m.SetWorkers(2)
	if m.Workers() != 0 {
		t.Error("workers after close")
	}
	defaulted := NewMesher(loadTestAssets(t), newTestWorld(), 0)
	defer defaulted.Close()
	if defaulted.Workers() < 1 {
		t.Error("default worker count")
	}
}

func TestAABBVisible(t *testing.T) {
	identity := [16]float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
	if !AABBVisible(identity, [3]float32{-0.5, -0.5, 0.1}, [3]float32{0.5, 0.5, 0.5}) {
		t.Error("box inside")
	}
	if !AABBVisible(identity, [3]float32{-5, -5, -5}, [3]float32{5, 5, 5}) {
		t.Error("box around the frustum")
	}
	if AABBVisible(identity, [3]float32{2, 0, 0.5}, [3]float32{3, 0.5, 0.6}) {
		t.Error("box right of the frustum")
	}
	if AABBVisible(identity, [3]float32{0, 0, 1.5}, [3]float32{0.5, 0.5, 2}) {
		t.Error("box beyond the near plane")
	}
	translated := identity
	translated[12] = 10
	if AABBVisible(translated, [3]float32{-0.5, -0.5, 0.1}, [3]float32{0.5, 0.5, 0.5}) {
		t.Error("translation column ignored")
	}

	perspective := [16]float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, -1, 0, 0, 1, 0}
	if !AABBVisible(perspective, [3]float32{-1, -1, -6}, [3]float32{1, 1, -4}) {
		t.Error("box in front of the camera")
	}
	if AABBVisible(perspective, [3]float32{-1, -1, 4}, [3]float32{1, 1, 6}) {
		t.Error("box behind the camera")
	}
}
