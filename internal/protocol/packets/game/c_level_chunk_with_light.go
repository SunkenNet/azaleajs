package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundLevelChunkWithLight struct {
	X         int32
	Z         int32
	ChunkData ClientboundLevelChunkPacketData
	LightData ClientboundLightUpdatePacketData
}

func (*ClientboundLevelChunkWithLight) ID() int32 { return packetid.PlayClientboundLevelChunkWithLight }

func (*ClientboundLevelChunkWithLight) clientboundPacket() {}

func (p *ClientboundLevelChunkWithLight) Read(r *buf.Reader) {
	p.X = r.I32()
	p.Z = r.I32()
	p.ChunkData = ReadClientboundLevelChunkPacketData(r)
	p.LightData = ReadClientboundLightUpdatePacketData(r)
}

func (p *ClientboundLevelChunkWithLight) Write(w *buf.Writer) {
	w.I32(p.X)
	w.I32(p.Z)
	WriteClientboundLevelChunkPacketData(w, p.ChunkData)
	WriteClientboundLightUpdatePacketData(w, p.LightData)
}

type ClientboundLevelChunkPacketData struct {
	Heightmaps    []Heightmap
	Buffer        []uint8
	BlockEntities []BlockEntity
}

func ReadClientboundLevelChunkPacketData(r *buf.Reader) ClientboundLevelChunkPacketData {
	return ClientboundLevelChunkPacketData{
		Heightmaps:    buf.List(r, ReadHeightmap),
		Buffer:        buf.ByteList(r),
		BlockEntities: buf.List(r, ReadBlockEntity),
	}
}

func WriteClientboundLevelChunkPacketData(w *buf.Writer, v ClientboundLevelChunkPacketData) {
	buf.WriteList(w, v.Heightmaps, WriteHeightmap)
	w.ByteArray(v.Buffer)
	buf.WriteList(w, v.BlockEntities, WriteBlockEntity)
}

type BlockEntity struct {
	PackedXZ uint8
	Y        uint16
	Kind     registry.BlockEntityKind
	Tag      *nbt.Compound
}

func ReadBlockEntity(r *buf.Reader) BlockEntity {
	return BlockEntity{
		PackedXZ: r.U8(),
		Y:        r.U16(),
		Kind:     registry.Read[registry.BlockEntityKind](r),
		Tag:      nbt.ReadRoot(r),
	}
}

func WriteBlockEntity(w *buf.Writer, v BlockEntity) {
	w.U8(v.PackedXZ)
	w.U16(v.Y)
	registry.Write[registry.BlockEntityKind](w, v.Kind)
	nbt.WriteRoot(w, v.Tag)
}

type Heightmap struct {
	Kind core.HeightmapKind
	Data []uint64
}

func ReadHeightmap(r *buf.Reader) Heightmap {
	return Heightmap{
		Kind: core.ReadHeightmapKind(r),
		Data: buf.List(r, (*buf.Reader).U64),
	}
}

func WriteHeightmap(w *buf.Writer, v Heightmap) {
	core.WriteHeightmapKind(w, v.Kind)
	buf.WriteList(w, v.Data, (*buf.Writer).U64)
}
