package pathfinder

import "azaleajs/internal/core"

// RelBlockPos is a block position relative to a search's origin in x and z
// (±32k) and absolute in y. It packs into 64 bits as azalea's does.
type RelBlockPos struct {
	X int16
	Y int32
	Z int16
}

// OriginRelBlockPos is the origin itself: zero in x and z, origin's y.
func OriginRelBlockPos(origin core.BlockPos) RelBlockPos { return RelBlockPos{Y: origin.Y} }

// RelBlockPosFromOrigin is pos relative to origin.
func RelBlockPosFromOrigin(origin, pos core.BlockPos) RelBlockPos {
	return RelBlockPos{X: int16(pos.X - origin.X), Y: pos.Y, Z: int16(pos.Z - origin.Z)}
}

func (p RelBlockPos) Apply(origin core.BlockPos) core.BlockPos {
	return core.BlockPos{X: origin.X + int32(p.X), Y: p.Y, Z: origin.Z + int32(p.Z)}
}

func (p RelBlockPos) Up(n int32) RelBlockPos   { return RelBlockPos{p.X, p.Y + n, p.Z} }
func (p RelBlockPos) Down(n int32) RelBlockPos { return RelBlockPos{p.X, p.Y - n, p.Z} }
func (p RelBlockPos) North(n int16) RelBlockPos {
	return RelBlockPos{p.X, p.Y, p.Z - n}
}
func (p RelBlockPos) South(n int16) RelBlockPos { return RelBlockPos{p.X, p.Y, p.Z + n} }
func (p RelBlockPos) East(n int16) RelBlockPos  { return RelBlockPos{p.X + n, p.Y, p.Z} }
func (p RelBlockPos) West(n int16) RelBlockPos  { return RelBlockPos{p.X - n, p.Y, p.Z} }

func (p RelBlockPos) Add(o RelBlockPos) RelBlockPos {
	return RelBlockPos{p.X + o.X, p.Y + o.Y, p.Z + o.Z}
}

func (p RelBlockPos) Mul(n int16) RelBlockPos {
	return RelBlockPos{p.X * n, p.Y * int32(n), p.Z * n}
}

// Pack is azalea's as_u64: y in the low 32 bits, then x, then z.
func (p RelBlockPos) Pack() uint64 {
	return uint64(uint32(p.Y)) | uint64(uint16(p.X))<<32 | uint64(uint16(p.Z))<<48
}

// SmallChunkSectionPos is a chunk section position in 64 bits.
type SmallChunkSectionPos struct {
	X int16
	Y int32
	Z int16
}

func SmallChunkSectionPosOf(pos core.BlockPos) SmallChunkSectionPos {
	return SmallChunkSectionPos{X: int16(pos.X >> 4), Y: pos.Y >> 4, Z: int16(pos.Z >> 4)}
}

func (p SmallChunkSectionPos) Pack() uint64 {
	return uint64(uint32(p.Y)) | uint64(uint16(p.X))<<32 | uint64(uint16(p.Z))<<48
}

// cardinal is azalea's CardinalDirection in its iteration order: north,
// south, west, east.
type cardinal struct{ x, z int16 }

var cardinals = [4]cardinal{{0, -1}, {0, 1}, {-1, 0}, {1, 0}}

// cardinalRight is CardinalDirection::right by index into cardinals.
var cardinalRight = [4]int{3, 2, 0, 1}
