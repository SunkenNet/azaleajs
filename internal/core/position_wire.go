package core

import (
	"fmt"
	"slices"

	"azaleajs/internal/buf"
)

// The packed BlockPos layout: x in the top 26 bits, z in the next 26 and y in
// the low 12, each two's complement.
const (
	packedXLength = 26
	packedZLength = 26
	packedYLength = 64 - packedXLength - packedZLength
	packedXMask   = 1<<packedXLength - 1
	packedYMask   = 1<<packedYLength - 1
	packedZMask   = 1<<packedZLength - 1
	packedZOffset = packedYLength
	packedXOffset = packedYLength + packedZLength
)

// PackBlockPos is BlockPos.asLong.
func PackBlockPos(p BlockPos) int64 {
	var v uint64
	v |= uint64(int64(p.X)) & packedXMask << packedXOffset
	v |= uint64(int64(p.Y)) & packedYMask
	v |= uint64(int64(p.Z)) & packedZMask << packedZOffset
	return int64(v)
}

// UnpackBlockPos is BlockPos.of(long).
func UnpackBlockPos(v int64) BlockPos {
	return BlockPos{
		X: int32(v << (64 - packedXOffset - packedXLength) >> (64 - packedXLength)),
		Y: int32(v << (64 - packedYLength) >> (64 - packedYLength)),
		Z: int32(v << (64 - packedZOffset - packedZLength) >> (64 - packedZLength)),
	}
}

func ReadBlockPos(r *buf.Reader) BlockPos { return UnpackBlockPos(r.I64()) }

func WriteBlockPos(w *buf.Writer, p BlockPos) { w.I64(PackBlockPos(p)) }

// PackChunkSectionPos is SectionPos.asLong: x in the top 22 bits, z in the
// next 22 and y in the low 20.
func PackChunkSectionPos(p ChunkSectionPos) int64 {
	return int64(p.X&0x3fffff)<<42 | int64(p.Y&0xfffff) | int64(p.Z&0x3fffff)<<20
}

func UnpackChunkSectionPos(v int64) ChunkSectionPos {
	return ChunkSectionPos{X: int32(v >> 42), Y: int32(v << 44 >> 44), Z: int32(v << 22 >> 42)}
}

func ReadChunkSectionPos(r *buf.Reader) ChunkSectionPos {
	return UnpackChunkSectionPos(r.I64())
}

func WriteChunkSectionPos(w *buf.Writer, p ChunkSectionPos) { w.I64(PackChunkSectionPos(p)) }

func ReadChunkPos(r *buf.Reader) ChunkPos { return UnpackChunkPos(r.U64()) }

func WriteChunkPos(w *buf.Writer, p ChunkPos) { w.U64(p.Pack()) }

func ReadVec3(r *buf.Reader) Vec3 { return Vec3{r.F64(), r.F64(), r.F64()} }

func WriteVec3(w *buf.Writer, v Vec3) {
	w.F64(v.X)
	w.F64(v.Y)
	w.F64(v.Z)
}

func ReadVec3f32(r *buf.Reader) Vec3f32 { return Vec3f32{r.F32(), r.F32(), r.F32()} }

func WriteVec3f32(w *buf.Writer, v Vec3f32) {
	w.F32(v.X)
	w.F32(v.Y)
	w.F32(v.Z)
}

func ReadVec3i(r *buf.Reader) Vec3i { return Vec3i{r.VarInt(), r.VarInt(), r.VarInt()} }

func WriteVec3i(w *buf.Writer, v Vec3i) {
	w.VarInt(v.X)
	w.VarInt(v.Y)
	w.VarInt(v.Z)
}

func ReadGlobalPos(r *buf.Reader) GlobalPos {
	return GlobalPos{Dimension: ReadIdentifier(r), Pos: ReadBlockPos(r)}
}

func WriteGlobalPos(w *buf.Writer, p GlobalPos) {
	WriteIdentifier(w, p.Dimension)
	WriteBlockPos(w, p.Pos)
}

// readEnum is azalea's AzBuf derive for a fieldless enum: a VarInt
// discriminant, and the first variant for one it does not know.
func readEnum[T ~int32](r *buf.Reader, count int32) T {
	id := r.VarInt()
	if id < 0 || id >= count {
		return 0
	}
	return T(id)
}

func writeEnum[T ~int32](w *buf.Writer, v T) { w.VarInt(int32(v)) }

// enumName is names[v], or typ(v) for a value without a name.
func enumName[T ~int32 | ~uint8](names []string, typ string, v T) string {
	if int(v) < 0 || int(v) >= len(names) {
		return fmt.Sprintf("%s(%d)", typ, v)
	}
	return names[v]
}

func parseEnum[T ~int32](names []string, name string) (T, bool) {
	i := slices.Index(names, name)
	return T(max(i, 0)), i >= 0
}
