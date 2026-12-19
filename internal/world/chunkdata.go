package world

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/registry"
)

// maxChunkBuffer is vanilla's TWO_MEGABYTES limit on the sections buffer.
const maxChunkBuffer = 2 * 1024 * 1024

// ChunkData is the chunk part of a level chunk packet
// (ClientboundLevelChunkPacketData): heightmaps as a VarInt-counted map of
// VarInt kind to VarInt-counted longs, the sections as a VarInt-prefixed
// byte array, and the block entities as a VarInt-counted list.
type ChunkData struct {
	Heightmaps    []HeightmapData
	Buffer        []byte
	BlockEntities []BlockEntity
}

type HeightmapData struct {
	Kind core.HeightmapKind
	Data []uint64
}

// BlockEntity is one block entity in a chunk packet: its x and z in the chunk
// packed into a byte, its y as a short, its type and an optional NBT
// compound (a lone End tag when there is none).
type BlockEntity struct {
	Tag      *nbt.Compound
	Kind     registry.BlockEntityKind
	Y        int16
	PackedXZ uint8
}

func (b BlockEntity) X() uint8 { return b.PackedXZ >> 4 }

func (b BlockEntity) Z() uint8 { return b.PackedXZ & 15 }

func (b BlockEntity) Pos(chunk core.ChunkPos) core.BlockPos {
	return chunk.Block(core.ChunkBlockPos{X: b.X(), Y: int32(b.Y), Z: b.Z()})
}

func ReadChunkData(r *buf.Reader) ChunkData {
	var d ChunkData
	n := r.Length()
	for i := 0; i < n && r.Err() == nil; i++ {
		kind := core.ReadHeightmapKind(r)
		count := r.Length()
		if r.Err() != nil {
			break
		}
		if r.Len() < count*8 {
			r.Fail(&buf.EOFError{Attempted: count * 8, Available: r.Len()})
			break
		}
		longs := make([]uint64, count)
		for j := range longs {
			longs[j] = r.U64()
		}
		d.Heightmaps = append(d.Heightmaps, HeightmapData{Kind: kind, Data: longs})
	}
	size := r.LimitedLength(maxChunkBuffer)
	d.Buffer = append([]byte(nil), r.Bytes(size)...)
	d.BlockEntities = buf.List(r, readBlockEntity)
	if r.Err() != nil {
		return ChunkData{}
	}
	return d
}

func readBlockEntity(r *buf.Reader) BlockEntity {
	b := BlockEntity{PackedXZ: r.U8(), Y: r.I16(), Kind: registry.Read[registry.BlockEntityKind](r)}
	switch tag := nbt.ReadOptionalTag(r).(type) {
	case nil:
	case nbt.Compound:
		b.Tag = &tag
	default:
		r.Failf("block entity tag is %T, not a compound", tag)
	}
	return b
}

func WriteChunkData(w *buf.Writer, d ChunkData) {
	w.Length(len(d.Heightmaps))
	for _, h := range d.Heightmaps {
		core.WriteHeightmapKind(w, h.Kind)
		w.Length(len(h.Data))
		for _, v := range h.Data {
			w.U64(v)
		}
	}
	w.ByteArray(d.Buffer)
	buf.WriteList(w, d.BlockEntities, writeBlockEntity)
}

func writeBlockEntity(w *buf.Writer, b BlockEntity) {
	w.U8(b.PackedXZ)
	w.I16(b.Y)
	registry.Write(w, b.Kind)
	if b.Tag == nil {
		nbt.WriteOptionalTag(w, nil)
		return
	}
	nbt.WriteOptionalTag(w, *b.Tag)
}

func ReadChunkFromData(d ChunkData, dimensionHeight uint32, minY int32, biomes Strategy) (Chunk, error) {
	r := buf.NewReader(d.Buffer)
	chunk := ReadChunk(r, dimensionHeight, minY, d.Heightmaps, biomes)
	if err := r.Err(); err != nil {
		return Chunk{}, err
	}
	chunk.BlockEntities = append([]BlockEntity(nil), d.BlockEntities...)
	return chunk, nil
}
