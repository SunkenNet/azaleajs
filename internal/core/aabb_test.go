package core

import "testing"

var unitBox = AABB{Vec3{0, 0, 0}, Vec3{1, 1, 1}}

func TestAABBClipIterable(t *testing.T) {
	if _, ok := ClipBoxes([]AABB{unitBox}, Vec3{-1, -1, -1}, Vec3{1, 1, 1}, BlockPos{}); !ok {
		t.Fatal("the diagonal must hit the box")
	}
}

func TestAABBClip(t *testing.T) {
	for _, c := range []struct {
		name     string
		from, to Vec3
		hit      bool
		at       Vec3
		face     Direction
	}{
		{"+x", Vec3{-1, 0.5, 0.5}, Vec3{1, 0.5, 0.5}, true, Vec3{0, 0.5, 0.5}, West},
		{"-x", Vec3{2, 0.5, 0.5}, Vec3{0, 0.5, 0.5}, true, Vec3{1, 0.5, 0.5}, East},
		{"+y", Vec3{0.5, -1, 0.5}, Vec3{0.5, 3, 0.5}, true, Vec3{0.5, 0, 0.5}, Down},
		{"-y", Vec3{0.5, 2, 0.5}, Vec3{0.5, 0, 0.5}, true, Vec3{0.5, 1, 0.5}, Up},
		{"+z", Vec3{0.5, 0.5, -2}, Vec3{0.5, 0.5, 2}, true, Vec3{0.5, 0.5, 0}, North},
		{"-z", Vec3{0.5, 0.5, 2}, Vec3{0.5, 0.5, -2}, true, Vec3{0.5, 0.5, 1}, South},
		{"too short", Vec3{-1, 0.5, 0.5}, Vec3{-0.5, 0.5, 0.5}, false, Vec3{}, 0},
		{"beside", Vec3{-1, 2, 0.5}, Vec3{2, 2, 0.5}, false, Vec3{}, 0},
		{"from inside", Vec3{0.5, 0.5, 0.5}, Vec3{0.6, 0.5, 0.5}, false, Vec3{}, 0},
		{"standing still", Vec3{-1, 0.5, 0.5}, Vec3{-1, 0.5, 0.5}, false, Vec3{}, 0},
		{"grazing the edge within epsilon", Vec3{-1, 1 + 5e-8, 0.5}, Vec3{1, 1 + 5e-8, 0.5}, true, Vec3{0, 1 + 5e-8, 0.5}, West},
		{"diagonal enters the nearer face", Vec3{-1, 0.25, -0.5}, Vec3{1, 0.25, 1.5}, true, Vec3{0, 0.25, 0.5}, West},
	} {
		at, ok := unitBox.Clip(c.from, c.to)
		if ok != c.hit || ok && at != c.at {
			t.Errorf("%s: clip = %v %v, want %v %v", c.name, at, ok, c.at, c.hit)
		}
		hit, ok := ClipBoxes([]AABB{unitBox}, c.from, c.to, BlockPos{})
		if ok != c.hit || ok && (hit.Direction != c.face || hit.Location != c.at || hit.Miss) {
			t.Errorf("%s: clip boxes = %+v %v, want %v %v", c.name, hit, ok, c.at, c.face)
		}
	}
}

func TestClipBoxesTakesTheNearestBoxAndOffsetsByPos(t *testing.T) {
	slab := AABB{Vec3{0, 0, 0}, Vec3{1, 0.5, 1}}
	top := AABB{Vec3{0, 0.5, 0.25}, Vec3{1, 1, 0.75}}
	hit, ok := ClipBoxes([]AABB{top, slab}, Vec3{10.5, 18, 30.5}, Vec3{10.5, 2, 30.5}, BlockPos{10, 9, 30})
	if !ok || hit.Direction != Up || hit.Location != (Vec3{10.5, 10, 30.5}) || hit.BlockPos != (BlockPos{10, 9, 30}) {
		t.Fatalf("got %+v %v", hit, ok)
	}
	hit, ok = ClipBoxes([]AABB{top, slab}, Vec3{10.5, 18, 30.1}, Vec3{10.5, 2, 30.1}, BlockPos{10, 9, 30})
	if !ok || hit.Location != (Vec3{10.5, 9.5, 30.1}) {
		t.Fatalf("past the narrow top the ray lands on the slab: %+v %v", hit, ok)
	}
}

func TestAABBShapes(t *testing.T) {
	b := AABB{Vec3{0, 0, 0}, Vec3{2, 4, 6}}
	if got := b.ExpandTowards(Vec3{-1, 2, 0}); got != (AABB{Vec3{-1, 0, 0}, Vec3{2, 6, 6}}) {
		t.Errorf("expand %v", got)
	}
	if got := b.Contract(Vec3{-1, 2, 0}); got != (AABB{Vec3{1, 0, 0}, Vec3{2, 2, 6}}) {
		t.Errorf("contract %v", got)
	}
	if got := b.InflateAll(1); got != (AABB{Vec3{-1, -1, -1}, Vec3{3, 5, 7}}) {
		t.Errorf("inflate %v", got)
	}
	if b.Size() != 4 || b.SizeAlong(AxisZ) != 6 || b.Center() != (Vec3{1, 2, 3}) {
		t.Error("size")
	}
	if !b.Intersects(unitBox) || b.Intersects(unitBox.Move(Vec3{2, 0, 0})) {
		t.Error("intersects: touching faces do not intersect")
	}
	if !b.Contains(Vec3{0, 0, 0}) || b.Contains(Vec3{2, 1, 1}) {
		t.Error("contains is half open")
	}
	if !unitBox.CollidedAlongVector(Vec3{3, 0, 0}, []AABB{unitBox.Move(Vec3{2, 0, 0})}) {
		t.Error("moving through a box collides")
	}
	if got := AABBOfSize(Vec3{0, 1, 0}, 0.6, 1.8, 0.6); got.Min.Y != 0.09999999999999998 || got.Max.X != 0.3 {
		t.Errorf("of size %v", got)
	}
}

func TestBetweenClosed(t *testing.T) {
	got := BetweenClosed(BlockPos{0, 0, 0}, BlockPos{1, 1, 0})
	want := []BlockPos{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}, {1, 1, 0}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
}
