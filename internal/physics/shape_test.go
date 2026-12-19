package physics

import (
	"slices"
	"testing"

	"azaleajs/internal/core"
)

func assertShapeSizes(t *testing.T, s *VoxelShape, sizes, coords [3]int) {
	t.Helper()
	for a := range 3 {
		axis := core.Axis(a)
		if got := int(s.Discrete().Size(axis)); got != sizes[a] {
			t.Errorf("size along %v = %d, want %d", axis, got, sizes[a])
		}
		if got := len(s.Coords(axis)); got != coords[a] {
			t.Errorf("%d coords along %v, want %d", got, axis, coords[a])
		}
	}
}

func TestBlockShape(t *testing.T) {
	assertShapeSizes(t, BlockShape, [3]int{1, 1, 1}, [3]int{2, 2, 2})
}

func TestBoxShape(t *testing.T) {
	assertShapeSizes(t, BoxShape(0, 0, 0, 1, 1, 1), [3]int{1, 1, 1}, [3]int{2, 2, 2})
}

func TestTopSlabShape(t *testing.T) {
	assertShapeSizes(t, BoxShape(0, 0.5, 0, 1, 1, 1), [3]int{1, 2, 1}, [3]int{2, 3, 2})
}

func TestJoinIsNotEmpty(t *testing.T) {
	if !MatchesAnywhere(BoxShape(0, 0, 0, 1, 1, 1), BoxShape(0, 0.5, 0, 1, 1, 1), OpAnd) {
		t.Fatal("shapes should intersect")
	}
}

func TestClipInFrontOfBlock(t *testing.T) {
	got, ok := BlockShape.Clip(core.Vec3{X: -0.3, Y: 0.5}, core.Vec3{X: 5.3, Y: 0.5}, core.BlockPos{})
	want := core.BlockHitResult{Location: core.Vec3{Y: 0.5}, Direction: core.West}
	if !ok || got != want {
		t.Fatalf("clip = %+v %v, want %+v", got, ok, want)
	}
}

func TestIndirectIndexMerger(t *testing.T) {
	m := newIndirectMerger([]float64{0, 1}, []float64{0, 0.5, 1}, true, true)
	if got := m.list(); !slices.Equal(got, []float64{0, 0.5, 1}) {
		t.Fatalf("merged coords = %v", got)
	}
}

func TestBoxShapeKinds(t *testing.T) {
	cases := []struct {
		shape *VoxelShape
		cube  bool
		boxes []core.AABB
	}{
		{BoxShape(0, 0, 0, 1, 0.5, 1), true, []core.AABB{{Max: core.Vec3{X: 1, Y: 0.5, Z: 1}}}},
		{BoxShape(0.125, 0, 0.125, 0.875, 0.75, 0.875), true, []core.AABB{{Min: core.Vec3{X: 0.125, Z: 0.125}, Max: core.Vec3{X: 0.875, Y: 0.75, Z: 0.875}}}},
		{BoxShape(0.1, 0, 0, 1, 1, 1), false, []core.AABB{{Min: core.Vec3{X: 0.1}, Max: core.Vec3{X: 1, Y: 1, Z: 1}}}},
		// azalea calls a box empty only when it is flat on all three axes, so
		// a flat box with whole-block faces is a full block.
		{BoxShape(0, 0, 0, 0, 1, 1), true, []core.AABB{{Max: core.Vec3{X: 1, Y: 1, Z: 1}}}},
		{BoxShape(0.5, 0.5, 0.5, 0.5, 0.5, 0.5), false, nil},
		{BoxShape(0, 0, 0, 1, 1.5, 1), false, []core.AABB{{Max: core.Vec3{X: 1, Y: 1.5, Z: 1}}}},
	}
	for i, c := range cases {
		if c.shape.IsCube() != c.cube {
			t.Errorf("case %d: cube = %v, want %v", i, c.shape.IsCube(), c.cube)
		}
		if got := c.shape.ToAABBs(); !slices.Equal(got, c.boxes) {
			t.Errorf("case %d: boxes = %v, want %v", i, got, c.boxes)
		}
	}
}

func TestShapeJoins(t *testing.T) {
	bottom := BoxShape(0, 0, 0, 1, 0.5, 1)
	top := BoxShape(0, 0.5, 0, 1, 1, 1)
	post := BoxShape(0.25, 0, 0.25, 0.75, 1, 0.75)

	or := Or(bottom, top)
	if got := or.ToAABBs(); !slices.Equal(got, []core.AABB{{Max: core.Vec3{X: 1, Y: 1, Z: 1}}}) {
		t.Errorf("bottom|top = %v", got)
	}
	if !or.IsCube() {
		t.Error("a join that leaves one whole-block box optimizes to a cube")
	}
	if JoinUnoptimized(bottom, top, OpOr).IsCube() {
		t.Error("unoptimized joins are array shapes in azalea")
	}
	if !Join(bottom, top, OpAnd).IsEmpty() {
		t.Error("bottom&top should be empty")
	}
	if MatchesAnywhere(bottom, top, OpAnd) {
		t.Error("bottom and top should not overlap")
	}
	if !MatchesAnywhere(bottom, post, OpAnd) {
		t.Error("bottom and post should overlap")
	}
	if !Join(post, BlockShape, OpOnlyFirst).IsEmpty() {
		t.Error("post minus block should be empty")
	}
	ring := Join(BlockShape, post, OpOnlyFirst)
	if ring.IsEmpty() || MatchesAnywhere(ring, post, OpAnd) {
		t.Errorf("block minus post = %v", ring.ToAABBs())
	}
	if got := Join(bottom, post, OpAnd).ToAABBs(); !slices.Equal(got, []core.AABB{{Min: core.Vec3{X: 0.25, Z: 0.25}, Max: core.Vec3{X: 0.75, Y: 0.5, Z: 0.75}}}) {
		t.Errorf("bottom&post = %v", got)
	}
	if got := Join(bottom, post, OpNotSame).Bounds(); got != (core.AABB{Max: core.Vec3{X: 1, Y: 1, Z: 1}}) {
		t.Errorf("bottom^post bounds = %v", got)
	}
	if !EmptyShape.IsEmpty() || BlockShape.IsEmpty() {
		t.Error("empty and block shapes")
	}
}

func TestShapeCollide(t *testing.T) {
	slab := BoxShape(0, 0, 0, 1, 0.5, 1)
	box := core.AABB{Min: core.Vec3{X: 0.2, Y: 1, Z: 0.2}, Max: core.Vec3{X: 0.8, Y: 2.8, Z: 0.8}}
	if got := slab.Collide(core.AxisY, box, -1); got != -0.5 {
		t.Errorf("falling onto a slab moves %v, want -0.5", got)
	}
	if got := slab.Collide(core.AxisY, box, 1); got != 1 {
		t.Errorf("rising from a slab moves %v, want 1", got)
	}
	beside := core.AABB{Min: core.Vec3{X: -1, Y: 0, Z: 0.2}, Max: core.Vec3{X: -0.4, Y: 1.8, Z: 0.8}}
	if got := slab.Collide(core.AxisX, beside, 1); got != 0.4 {
		t.Errorf("walking into a slab moves %v, want 0.4", got)
	}
	if got := CollideShapes(core.AxisX, beside, []*VoxelShape{slab, BlockShape.Move(core.Vec3{X: 0.5})}, 1); got != 0.4 {
		t.Errorf("walking into two shapes moves %v, want 0.4", got)
	}
}

func TestShapeFindIndex(t *testing.T) {
	slab := BoxShape(0, 0, 0, 1, 0.5, 1)
	for _, c := range []struct {
		coord float64
		want  int32
	}{{-0.5, -1}, {0, 0}, {0.49, 0}, {0.5, 1}, {0.99, 1}, {1, 2}, {3, 2}} {
		if got := slab.FindIndex(core.AxisY, c.coord); got != c.want {
			t.Errorf("cube find index %v = %d, want %d", c.coord, got, c.want)
		}
	}
	moved := slab.Move(core.Vec3{Y: 0.25})
	for _, c := range []struct {
		coord float64
		want  int32
	}{{0, -1}, {0.25, 0}, {0.5, 0}, {0.75, 1}, {1.25, 2}, {2, 2}} {
		if got := moved.FindIndex(core.AxisY, c.coord); got != c.want {
			t.Errorf("array find index %v = %d, want %d", c.coord, got, c.want)
		}
	}
}
