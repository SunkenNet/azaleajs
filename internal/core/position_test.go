package core

import (
	"bytes"
	"testing"

	"azaleajs/internal/buf"
)

func TestBlockPosToChunkPos(t *testing.T) {
	if got := (BlockPos{5, 78, -2}).ChunkPos(); got != (ChunkPos{0, -1}) {
		t.Fatalf("got %v", got)
	}
}

func TestBlockPosToChunkBlockPos(t *testing.T) {
	if got := (BlockPos{5, 78, -2}).ChunkBlockPos(); got != (ChunkBlockPos{5, 78, 14}) {
		t.Fatalf("got %v", got)
	}
}

func TestEntityPosToBlockPos(t *testing.T) {
	if got := (Vec3{31.5, 80.0, -16.1}).BlockPos(); got != (BlockPos{31, 80, -17}) {
		t.Fatalf("got %v", got)
	}
}

func TestEntityPosToChunkPos(t *testing.T) {
	if got := (Vec3{31.5, 80.0, -16.1}).ChunkPos(); got != (ChunkPos{1, -2}) {
		t.Fatalf("got %v", got)
	}
}

func TestReadBlockPosFrom(t *testing.T) {
	w := &buf.Writer{}
	w.U64(13743895338965)
	if got := ReadBlockPos(buf.NewReader(w.B)); got != (BlockPos{49, -43, -3}) {
		t.Fatalf("got %v", got)
	}
}

func TestIntoChunkSectionBlockPos(t *testing.T) {
	if got := (BlockPos{0, -60, 0}).ChunkSectionBlockPos(); got != (ChunkSectionBlockPos{0, 4, 0}) {
		t.Fatalf("got %v", got)
	}
}

func TestReadChunkPosFrom(t *testing.T) {
	w := &buf.Writer{}
	WriteChunkPos(w, ChunkPos{2, -1})
	if got := UnpackChunkPos(buf.NewReader(w.B).U64()); got != (ChunkPos{2, -1}) {
		t.Fatalf("got %v", got)
	}
	if !bytes.Equal(w.B, []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 2}) {
		t.Fatalf("chunk pos bytes % x: z belongs in the high half", w.B)
	}
}

// Each vector is BlockPos.asLong from vanilla: x in bits 38..63, z in 12..37,
// y in 0..11.
func TestBlockPosVanillaPacking(t *testing.T) {
	for _, v := range []struct {
		pos    BlockPos
		packed int64
	}{
		{BlockPos{0, 0, 0}, 0},
		{BlockPos{1, 0, 0}, 1 << 38},
		{BlockPos{0, 1, 0}, 1},
		{BlockPos{0, 0, 1}, 1 << 12},
		{BlockPos{1, 2, 3}, 274877919234},
		{BlockPos{-1, -1, -1}, -1},
		{BlockPos{-1, 0, 0}, -274877906944},
		{BlockPos{49, -43, -3}, 13743895338965},
		{BlockPos{33554431, 2047, 33554431}, 9223371899415820287},
		{BlockPos{-33554432, -2048, -33554432}, -9223371899415820288},
		{BlockPos{-30000000, -64, 29999999}, vanillaAsLong(-30000000, -64, 29999999)},
	} {
		if got := PackBlockPos(v.pos); got != v.packed {
			t.Errorf("pack %v = %d, want %d", v.pos, got, v.packed)
		}
		if got := UnpackBlockPos(v.packed); got != v.pos {
			t.Errorf("unpack %d = %v, want %v", v.packed, got, v.pos)
		}
		w := &buf.Writer{}
		WriteBlockPos(w, v.pos)
		r := buf.NewReader(w.B)
		if got := ReadBlockPos(r); got != v.pos || r.Done() != nil || len(w.B) != 8 {
			t.Errorf("wire round trip of %v gave %v", v.pos, got)
		}
	}
}

func TestBlockPosPackingWrapsOutOfRange(t *testing.T) {
	if got := UnpackBlockPos(PackBlockPos(BlockPos{1 << 25, 2048, 0})); got != (BlockPos{-1 << 25, -2048, 0}) {
		t.Fatalf("got %v", got)
	}
}

func TestChunkSectionPosPacking(t *testing.T) {
	for _, v := range []struct {
		pos    ChunkSectionPos
		packed int64
	}{
		{ChunkSectionPos{0, 0, 0}, 0},
		{ChunkSectionPos{1, 2, 3}, 4398049656834},
		{ChunkSectionPos{-1, -1, -1}, -1},
		{ChunkSectionPos{-1875000, -4, 1874999}, vanillaSectionAsLong(-1875000, -4, 1874999)},
	} {
		if got := PackChunkSectionPos(v.pos); got != v.packed {
			t.Errorf("pack %v = %d, want %d", v.pos, got, v.packed)
		}
		w := &buf.Writer{}
		WriteChunkSectionPos(w, v.pos)
		if got := ReadChunkSectionPos(buf.NewReader(w.B)); got != v.pos {
			t.Errorf("round trip of %v gave %v", v.pos, got)
		}
	}
}

func TestChunkSectionPosIsAMapKey(t *testing.T) {
	dirty := map[ChunkSectionPos]int{}
	dirty[(BlockPos{17, -3, 40}).ChunkSectionPos()]++
	dirty[(Vec3{31.9, -0.5, 47}).ChunkSectionPos()]++
	if len(dirty) != 1 || dirty[ChunkSectionPos{1, -1, 2}] != 2 {
		t.Fatalf("got %v", dirty)
	}
}

func TestPacks(t *testing.T) {
	if got := (ChunkSectionBlockPos{1, 2, 3}).Pack(); got != 2<<8|3<<4|1 {
		t.Errorf("section block pos pack %d", got)
	}
	if got := (ChunkBlockPos{1, -1, 2}).Pack(); got != 1<<40|2<<32|0xffffffff {
		t.Errorf("chunk block pos pack %x", got)
	}
	if got := (ChunkPos{-1, 1}).Pack(); got != 1<<32|0xffffffff {
		t.Errorf("chunk pos pack %x", got)
	}
}

func TestGlobalPosWire(t *testing.T) {
	p := GlobalPos{Dimension: NewIdentifier("minecraft:the_nether"), Pos: BlockPos{1, 2, 3}}
	w := &buf.Writer{}
	WriteGlobalPos(w, p)
	r := buf.NewReader(w.B)
	if got := ReadGlobalPos(r); got != p || r.Done() != nil {
		t.Fatalf("got %v", got)
	}
}

func TestVec3iIsVarInts(t *testing.T) {
	w := &buf.Writer{}
	WriteVec3i(w, Vec3i{1, -1, 300})
	if !bytes.Equal(w.B, []byte{1, 0xff, 0xff, 0xff, 0xff, 0x0f, 0xac, 0x02}) {
		t.Fatalf("% x", w.B)
	}
}

func TestPositionStrings(t *testing.T) {
	if s := (BlockPos{1, -2, 3}).String(); s != "1 -2 3" {
		t.Errorf("block pos %q", s)
	}
	if s := (Vec3{1, 0.5, -1e20}).String(); s != "1 0.5 -100000000000000000000" {
		t.Errorf("vec3 %q", s)
	}
	if p, err := ParseBlockPos("  1 -2\t3 "); err != nil || p != (BlockPos{1, -2, 3}) {
		t.Errorf("parse block pos %v %v", p, err)
	}
	if _, err := ParseBlockPos("1 2"); err == nil || err.Error() != "Expected three values" {
		t.Errorf("parse two values: %v", err)
	}
	if _, err := ParseBlockPos("1 y 2"); err == nil || err.Error() != "Invalid Y value" {
		t.Errorf("parse bad y: %v", err)
	}
	if v, err := ParseVec3("1.5 -2 3e2"); err != nil || v != (Vec3{1.5, -2, 300}) {
		t.Errorf("parse vec3 %v %v", v, err)
	}
}

func TestMinMaxKeepAzaleasQuirk(t *testing.T) {
	a, b := Vec3{1, 5, 5}, Vec3{2, 0, 9}
	if got := a.Min(b); got != (Vec3{1, 0, 1}) {
		t.Errorf("min %v", got)
	}
	if got := a.Max(b); got != (Vec3{2, 1, 9}) {
		t.Errorf("max %v", got)
	}
}

func TestDirections(t *testing.T) {
	for _, d := range AllDirections {
		if d.Opposite().Opposite() != d || d.Normal().Add(d.Opposite().Normal()) != (BlockPos{}) {
			t.Errorf("%v opposite", d)
		}
	}
	if got := (BlockPos{10, 10, 10}).Offset(North); got != (BlockPos{10, 10, 9}) {
		t.Errorf("offset north %v", got)
	}
	if Nearest(Vec3{0.1, -2, 0.5}) != Down || Nearest(Vec3{}) != North || Nearest(Vec3{3, 0, -1}) != East {
		t.Error("nearest")
	}
	w := &buf.Writer{}
	WriteDirection(w, East)
	w.VarInt(42)
	r := buf.NewReader(w.B)
	if ReadDirection(r) != East || ReadDirection(r) != Down {
		t.Error("an unknown direction id reads as the first variant")
	}
	if CardinalNorth.Right() != CardinalEast || CardinalNorth.Left() != CardinalWest || CardinalEast.Direction() != East {
		t.Error("cardinal")
	}
}

func TestAxisCycle(t *testing.T) {
	if AxisCycleBetween(AxisX, AxisY) != AxisCycleForward || AxisCycleBetween(AxisX, AxisZ) != AxisCycleBackward || AxisCycleBetween(AxisZ, AxisZ) != AxisCycleNone {
		t.Error("between")
	}
	if AxisCycleForward.Cycle(AxisZ) != AxisX || AxisCycleBackward.Cycle(AxisX) != AxisZ || AxisCycleForward.Inverse() != AxisCycleBackward {
		t.Error("cycle")
	}
	pos := Vec3i{1, 2, 3}
	if AxisCycleForward.CycleXYZ(pos, AxisX) != 3 || AxisCycleBackward.CycleXYZ(pos, AxisX) != 2 || AxisCycleNone.CycleXYZ(pos, AxisZ) != 3 {
		t.Error("cycle xyz")
	}
}

func TestCursor3D(t *testing.T) {
	counts := map[CursorIterationType]int{}
	n := 0
	for it := range Cursor3D(BlockPos{0, 0, 0}, BlockPos{2, 2, 2}) {
		counts[it.Type]++
		n++
	}
	if n != 27 || counts[CursorCorner] != 8 || counts[CursorEdge] != 12 || counts[CursorFace] != 6 || counts[CursorInside] != 1 {
		t.Fatalf("got %d positions, %v", n, counts)
	}
}

func vanillaAsLong(x, y, z int32) int64 {
	return (int64(x)&0x3ffffff)<<38 | int64(y)&0xfff | (int64(z)&0x3ffffff)<<12
}

func vanillaSectionAsLong(x, y, z int32) int64 {
	return (int64(x)&0x3fffff)<<42 | int64(y)&0xfffff | (int64(z)&0x3fffff)<<20
}
