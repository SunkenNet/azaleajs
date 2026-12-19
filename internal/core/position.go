package core

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// Vec3 is an exact position, such as an entity's.
type Vec3 struct{ X, Y, Z float64 }

func (v Vec3) Add(o Vec3) Vec3                    { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) AddScalar(n float64) Vec3           { return Vec3{v.X + n, v.Y + n, v.Z + n} }
func (v Vec3) Sub(o Vec3) Vec3                    { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) Mul(n float64) Vec3                 { return Vec3{float64(v.X * n), float64(v.Y * n), float64(v.Z * n)} }
func (v Vec3) Div(n float64) Vec3                 { return Vec3{v.X / n, v.Y / n, v.Z / n} }
func (v Vec3) Rem(n float64) Vec3                 { return Vec3{math.Mod(v.X, n), math.Mod(v.Y, n), math.Mod(v.Z, n)} }
func (v Vec3) Up(n float64) Vec3                  { return Vec3{v.X, v.Y + n, v.Z} }
func (v Vec3) Down(n float64) Vec3                { return Vec3{v.X, v.Y - n, v.Z} }
func (v Vec3) North(n float64) Vec3               { return Vec3{v.X, v.Y, v.Z - n} }
func (v Vec3) South(n float64) Vec3               { return Vec3{v.X, v.Y, v.Z + n} }
func (v Vec3) East(n float64) Vec3                { return Vec3{v.X + n, v.Y, v.Z} }
func (v Vec3) West(n float64) Vec3                { return Vec3{v.X - n, v.Y, v.Z} }
func (v Vec3) WithX(x float64) Vec3               { return Vec3{x, v.Y, v.Z} }
func (v Vec3) WithY(y float64) Vec3               { return Vec3{v.X, y, v.Z} }
func (v Vec3) WithZ(z float64) Vec3               { return Vec3{v.X, v.Y, z} }
func (v Vec3) XZ() Vec3                           { return Vec3{v.X, 0, v.Z} }
func (v Vec3) Dot(o Vec3) float64                 { return float64(v.X*o.X) + float64(v.Y*o.Y) + float64(v.Z*o.Z) }
func (v Vec3) LengthSquared() float64             { return float64(v.X*v.X) + float64(v.Y*v.Y) + float64(v.Z*v.Z) }
func (v Vec3) Length() float64                    { return math.Sqrt(v.LengthSquared()) }
func (v Vec3) DistanceSquaredTo(o Vec3) float64   { return v.Sub(o).LengthSquared() }
func (v Vec3) DistanceTo(o Vec3) float64          { return v.Sub(o).Length() }
func (v Vec3) HorizontalDistanceSquared() float64 { return float64(v.X*v.X) + float64(v.Z*v.Z) }
func (v Vec3) HorizontalDistanceSquaredTo(o Vec3) float64 {
	return v.Sub(o).HorizontalDistanceSquared()
}
func (v Vec3) HorizontalDistance() float64 { return math.Sqrt(v.HorizontalDistanceSquared()) }
func (v Vec3) HorizontalDistanceTo(o Vec3) float64 {
	return math.Sqrt(v.HorizontalDistanceSquaredTo(o))
}

func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{float64(v.Y*o.Z) - float64(v.Z*o.Y), float64(v.Z*o.X) - float64(v.X*o.Z), float64(v.X*o.Y) - float64(v.Y*o.X)}
}

// Min and Max keep azalea's bug of comparing other's y and z with this x,
// because AABB.Intersect, MinMax and IntersectsVec3 go through them and the
// two builds have to agree.
func (v Vec3) Min(o Vec3) Vec3 {
	return Vec3{math.Min(v.X, o.X), math.Min(v.X, o.Y), math.Min(v.X, o.Z)}
}
func (v Vec3) Max(o Vec3) Vec3 {
	return Vec3{math.Max(v.X, o.X), math.Max(v.X, o.Y), math.Max(v.X, o.Z)}
}

func (v Vec3) XRot(radians float32) Vec3 {
	c, s := float64(Cos(radians)), float64(Sin(radians))
	return Vec3{v.X, float64(v.Y*c) + float64(v.Z*s), float64(v.Z*c) - float64(v.Y*s)}
}

func (v Vec3) YRot(radians float32) Vec3 {
	c, s := float64(Cos(radians)), float64(Sin(radians))
	return Vec3{float64(v.X*c) + float64(v.Z*s), v.Y, float64(v.Z*c) - float64(v.X*s)}
}

func (v Vec3) BlockPos() BlockPos {
	return BlockPos{floorInt32(v.X), floorInt32(v.Y), floorInt32(v.Z)}
}

func (v Vec3) BlockPosCeil() BlockPos {
	return BlockPos{saturateInt32(math.Ceil(v.X)), saturateInt32(math.Ceil(v.Y)), saturateInt32(math.Ceil(v.Z))}
}

func (v Vec3) ChunkPos() ChunkPos               { return v.BlockPos().ChunkPos() }
func (v Vec3) ChunkSectionPos() ChunkSectionPos { return v.BlockPos().ChunkSectionPos() }
func (v Vec3) ChunkBlockPos() ChunkBlockPos     { return v.BlockPos().ChunkBlockPos() }

func (v Vec3) CloserThan(o Vec3, distance float64) bool {
	return v.DistanceSquaredTo(o) < float64(distance*distance)
}

func (v Vec3) Normalize() Vec3 {
	length := math.Sqrt(float64(v.X*v.X) + float64(v.Y*v.Y) + float64(v.Z*v.Z))
	if length < 1e-5 {
		return Vec3{}
	}
	return Vec3{v.X / length, v.Y / length, v.Z / length}
}

func (v Vec3) Multiply(x, y, z float64) Vec3 {
	return Vec3{float64(v.X * x), float64(v.Y * y), float64(v.Z * z)}
}

func (v Vec3) Scale(amount float64) Vec3 { return v.Multiply(amount, amount, amount) }

func (v Vec3) WithDelta(d PositionDelta8) Vec3 { return v.Add(d.Vec3()) }

func (v Vec3) Vec3f32() Vec3f32 { return Vec3f32{float32(v.X), float32(v.Y), float32(v.Z)} }

// String is "x y z" with each number formatted as Rust's Display does.
func (v Vec3) String() string {
	return rustFloat(v.X) + " " + rustFloat(v.Y) + " " + rustFloat(v.Z)
}

func rustFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Vec3f32 is a lower precision Vec3, used in entity metadata.
type Vec3f32 struct{ X, Y, Z float32 }

func (v Vec3f32) Vec3() Vec3            { return Vec3{float64(v.X), float64(v.Y), float64(v.Z)} }
func (v Vec3f32) Add(o Vec3f32) Vec3f32 { return Vec3f32{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3f32) Sub(o Vec3f32) Vec3f32 { return Vec3f32{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3f32) Mul(n float32) Vec3f32 {
	return Vec3f32{float32(v.X * n), float32(v.Y * n), float32(v.Z * n)}
}
func (v Vec3f32) Dot(o Vec3f32) float32 {
	return float32(v.X*o.X) + float32(v.Y*o.Y) + float32(v.Z*o.Z)
}
func (v Vec3f32) LengthSquared() float32 {
	return float32(v.X*v.X) + float32(v.Y*v.Y) + float32(v.Z*v.Z)
}

// BlockPos is the position of a block.
type BlockPos struct{ X, Y, Z int32 }

func (p BlockPos) Add(o BlockPos) BlockPos            { return BlockPos{p.X + o.X, p.Y + o.Y, p.Z + o.Z} }
func (p BlockPos) AddScalar(n int32) BlockPos         { return BlockPos{p.X + n, p.Y + n, p.Z + n} }
func (p BlockPos) Sub(o BlockPos) BlockPos            { return BlockPos{p.X - o.X, p.Y - o.Y, p.Z - o.Z} }
func (p BlockPos) Mul(n int32) BlockPos               { return BlockPos{p.X * n, p.Y * n, p.Z * n} }
func (p BlockPos) Div(n int32) BlockPos               { return BlockPos{p.X / n, p.Y / n, p.Z / n} }
func (p BlockPos) Rem(n int32) BlockPos               { return BlockPos{p.X % n, p.Y % n, p.Z % n} }
func (p BlockPos) Up(n int32) BlockPos                { return BlockPos{p.X, p.Y + n, p.Z} }
func (p BlockPos) Down(n int32) BlockPos              { return BlockPos{p.X, p.Y - n, p.Z} }
func (p BlockPos) North(n int32) BlockPos             { return BlockPos{p.X, p.Y, p.Z - n} }
func (p BlockPos) South(n int32) BlockPos             { return BlockPos{p.X, p.Y, p.Z + n} }
func (p BlockPos) East(n int32) BlockPos              { return BlockPos{p.X + n, p.Y, p.Z} }
func (p BlockPos) West(n int32) BlockPos              { return BlockPos{p.X - n, p.Y, p.Z} }
func (p BlockPos) WithX(x int32) BlockPos             { return BlockPos{x, p.Y, p.Z} }
func (p BlockPos) WithY(y int32) BlockPos             { return BlockPos{p.X, y, p.Z} }
func (p BlockPos) WithZ(z int32) BlockPos             { return BlockPos{p.X, p.Y, z} }
func (p BlockPos) XZ() BlockPos                       { return BlockPos{p.X, 0, p.Z} }
func (p BlockPos) Dot(o BlockPos) int32               { return p.X*o.X + p.Y*o.Y + p.Z*o.Z }
func (p BlockPos) LengthSquared() int32               { return p.X*p.X + p.Y*p.Y + p.Z*p.Z }
func (p BlockPos) DistanceSquaredTo(o BlockPos) int32 { return p.Sub(o).LengthSquared() }
func (p BlockPos) HorizontalDistanceSquared() int32   { return p.X*p.X + p.Z*p.Z }
func (p BlockPos) HorizontalDistanceSquaredTo(o BlockPos) int32 {
	return p.Sub(o).HorizontalDistanceSquared()
}

func (p BlockPos) Cross(o BlockPos) BlockPos {
	return BlockPos{p.Y*o.Z - p.Z*o.Y, p.Z*o.X - p.X*o.Z, p.X*o.Y - p.Y*o.X}
}

// Min and Max keep azalea's bug; see Vec3.Min.
func (p BlockPos) Min(o BlockPos) BlockPos {
	return BlockPos{min(p.X, o.X), min(p.X, o.Y), min(p.X, o.Z)}
}
func (p BlockPos) Max(o BlockPos) BlockPos {
	return BlockPos{max(p.X, o.X), max(p.X, o.Y), max(p.X, o.Z)}
}

// Center is the middle of the block.
func (p BlockPos) Center() Vec3 {
	return Vec3{float64(p.X) + 0.5, float64(p.Y) + 0.5, float64(p.Z) + 0.5}
}

// CenterBottom is the middle of the block's bottom face.
func (p BlockPos) CenterBottom() Vec3 {
	return Vec3{float64(p.X) + 0.5, float64(p.Y), float64(p.Z) + 0.5}
}

// Vec3 is the block's minimum corner.
func (p BlockPos) Vec3() Vec3 { return Vec3{float64(p.X), float64(p.Y), float64(p.Z)} }

func (p BlockPos) LengthManhattan() uint32 {
	return uint32(abs32(p.X) + abs32(p.Y) + abs32(p.Z))
}

func (p BlockPos) Length() float64 { return math.Sqrt(float64(p.LengthSquared())) }

func (p BlockPos) DistanceTo(o BlockPos) float64 { return p.Sub(o).Length() }

func (p BlockPos) Offset(d Direction) BlockPos { return p.Add(d.Normal()) }

func (p BlockPos) ChunkPos() ChunkPos { return ChunkPos{p.X >> 4, p.Z >> 4} }

func (p BlockPos) ChunkSectionPos() ChunkSectionPos {
	return ChunkSectionPos{p.X >> 4, p.Y >> 4, p.Z >> 4}
}

func (p BlockPos) ChunkBlockPos() ChunkBlockPos {
	return ChunkBlockPos{uint8(p.X & 0xf), p.Y, uint8(p.Z & 0xf)}
}

func (p BlockPos) ChunkSectionBlockPos() ChunkSectionBlockPos {
	return ChunkSectionBlockPos{uint8(p.X & 0xf), uint8(p.Y & 0xf), uint8(p.Z & 0xf)}
}

func (p BlockPos) ChunkBiomePos() ChunkBiomePos { return p.ChunkBlockPos().ChunkBiomePos() }

// String is "x y z".
func (p BlockPos) String() string {
	return strconv.Itoa(int(p.X)) + " " + strconv.Itoa(int(p.Y)) + " " + strconv.Itoa(int(p.Z))
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// Vec3i is an integer vector, written as three VarInts.
type Vec3i struct{ X, Y, Z int32 }

func (v Vec3i) Add(o Vec3i) Vec3i { return Vec3i{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3i) Sub(o Vec3i) Vec3i { return Vec3i{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3i) Mul(n int32) Vec3i { return Vec3i{v.X * n, v.Y * n, v.Z * n} }

// ChunkPos is a chunk's position; its block coordinates are 16 times it.
type ChunkPos struct{ X, Z int32 }

func (p ChunkPos) Add(o ChunkPos) ChunkPos { return ChunkPos{p.X + o.X, p.Z + o.Z} }

// Block is the block at pos inside this chunk.
func (p ChunkPos) Block(pos ChunkBlockPos) BlockPos {
	return BlockPos{p.X*16 + int32(pos.X), pos.Y, p.Z*16 + int32(pos.Z)}
}

// Pack is the long vanilla stores a chunk position in: x in the low 32 bits,
// z in the high.
func (p ChunkPos) Pack() uint64 { return uint64(uint32(p.X)) | uint64(uint32(p.Z))<<32 }

func UnpackChunkPos(v uint64) ChunkPos { return ChunkPos{int32(uint32(v)), int32(uint32(v >> 32))} }

// String is "x z".
func (p ChunkPos) String() string { return strconv.Itoa(int(p.X)) + " " + strconv.Itoa(int(p.Z)) }

// ChunkSectionPos is a 16x16x16 section's position.
type ChunkSectionPos struct{ X, Y, Z int32 }

func (p ChunkSectionPos) Add(o ChunkSectionPos) ChunkSectionPos {
	return ChunkSectionPos{p.X + o.X, p.Y + o.Y, p.Z + o.Z}
}

func (p ChunkSectionPos) Sub(o ChunkSectionPos) ChunkSectionPos {
	return ChunkSectionPos{p.X - o.X, p.Y - o.Y, p.Z - o.Z}
}

func (p ChunkSectionPos) ChunkPos() ChunkPos { return ChunkPos{p.X, p.Z} }

// Block is the block at pos inside this section.
func (p ChunkSectionPos) Block(pos ChunkSectionBlockPos) BlockPos {
	return BlockPos{p.X*16 + int32(pos.X), p.Y*16 + int32(pos.Y), p.Z*16 + int32(pos.Z)}
}

// ChunkBlockPos is a block's position inside a chunk column.
type ChunkBlockPos struct {
	X uint8
	Y int32
	Z uint8
}

// Pack is the integer azalea hashes a ChunkBlockPos as.
func (p ChunkBlockPos) Pack() uint64 {
	return uint64(uint32(p.Y)) | uint64(p.Z)<<32 | uint64(p.X)<<40
}

func (p ChunkBlockPos) ChunkSectionBlockPos() ChunkSectionBlockPos {
	return ChunkSectionBlockPos{p.X, uint8(p.Y & 0xf), p.Z}
}

func (p ChunkBlockPos) ChunkBiomePos() ChunkBiomePos {
	return ChunkBiomePos{p.X >> 2, p.Y >> 2, p.Z >> 2}
}

// ChunkSectionBlockPos is a block's position inside a section, each
// coordinate in 0..15.
type ChunkSectionBlockPos struct{ X, Y, Z uint8 }

// Pack is the index azalea hashes a ChunkSectionBlockPos as: y, then z, then
// x, four bits each.
func (p ChunkSectionBlockPos) Pack() uint16 {
	return (uint16(p.Y)<<4|uint16(p.Z))<<4 | uint16(p.X)
}

func (p ChunkSectionBlockPos) Add(o ChunkSectionBlockPos) ChunkSectionBlockPos {
	return ChunkSectionBlockPos{p.X + o.X, p.Y + o.Y, p.Z + o.Z}
}

// ChunkSectionBiomePos is a biome's position inside a section, each
// coordinate in 0..3.
type ChunkSectionBiomePos struct{ X, Y, Z uint8 }

// ChunkBiomePos is a biome's position inside a chunk column; biomes are 4x4x4
// blocks.
type ChunkBiomePos struct {
	X uint8
	Y int32
	Z uint8
}

func (p ChunkBiomePos) ChunkSectionBiomePos() ChunkSectionBiomePos {
	return ChunkSectionBiomePos{p.X, uint8(p.Y & 0b11), p.Z}
}

// GlobalPos is a block position in a dimension.
type GlobalPos struct {
	Dimension Identifier
	Pos       BlockPos
}

// Vec2 is a 2D vector.
type Vec2 struct{ X, Y float32 }

func (v Vec2) Scale(amount float32) Vec2 { return Vec2{float32(v.X * amount), float32(v.Y * amount)} }
func (v Vec2) Dot(o Vec2) float32        { return float32(v.X*o.X) + float32(v.Y*o.Y) }
func (v Vec2) LengthSquared() float32    { return float32(v.X*v.X) + float32(v.Y*v.Y) }
func (v Vec2) Length() float32           { return float32(math.Sqrt(float64(v.LengthSquared()))) }

func (v Vec2) Normalized() Vec2 {
	length := float32(math.Sqrt(float64(float32(v.X*v.X) + float32(v.Y*v.Y))))
	if length < 1e-4 {
		return Vec2{}
	}
	return Vec2{v.X / length, v.Y / length}
}

var errThreeValues = errors.New("Expected three values")

// ParseBlockPos reads "x y z" as integers.
func ParseBlockPos(text string) (BlockPos, error) {
	v, err := parseThree(text, func(s string) (int32, error) {
		v, err := strconv.ParseInt(s, 10, 32)
		return int32(v), err
	})
	return BlockPos{v[0], v[1], v[2]}, err
}

// ParseVec3 reads "x y z" as floats.
func ParseVec3(text string) (Vec3, error) {
	v, err := parseThree(text, parseRustFloat)
	return Vec3{v[0], v[1], v[2]}, err
}

func parseThree[T any](text string, parse func(string) (T, error)) ([3]T, error) {
	var out [3]T
	parts := strings.Fields(text)
	if len(parts) != 3 {
		return out, errThreeValues
	}
	for i, part := range parts {
		v, err := parse(part)
		if err != nil {
			return [3]T{}, errors.New("Invalid " + "XYZ"[i:i+1] + " value")
		}
		out[i] = v
	}
	return out, nil
}

// parseRustFloat accepts what Rust's f64::from_str does: no hex, no
// underscores, and inf, infinity and nan in any case.
func parseRustFloat(s string) (float64, error) {
	body := strings.TrimLeft(s, "+-")
	switch strings.ToLower(body) {
	case "inf", "infinity", "nan":
		return strconv.ParseFloat(s, 64)
	}
	if strings.ContainsAny(body, "xX_pP") || strings.HasPrefix(s, "+-") || strings.HasPrefix(s, "-+") {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseFloat(s, 64)
}
