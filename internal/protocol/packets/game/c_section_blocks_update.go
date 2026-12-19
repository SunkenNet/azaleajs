package game

import (
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSectionBlocksUpdate struct {
	SectionPos core.ChunkSectionPos
	States     []BlockStateWithPosition
}

func (*ClientboundSectionBlocksUpdate) ID() int32 { return packetid.PlayClientboundSectionBlocksUpdate }

func (*ClientboundSectionBlocksUpdate) clientboundPacket() {}

func (p *ClientboundSectionBlocksUpdate) Read(r *buf.Reader) {
	p.SectionPos = core.ReadChunkSectionPos(r)
	p.States = buf.List(r, ReadBlockStateWithPosition)
}

func (p *ClientboundSectionBlocksUpdate) Write(w *buf.Writer) {
	core.WriteChunkSectionPos(w, p.SectionPos)
	buf.WriteList(w, p.States, WriteBlockStateWithPosition)
}

type BlockStateWithPosition struct {
	Pos   core.ChunkSectionBlockPos
	State block.State
}

// ReadBlockStateWithPosition reads a VarLong packing the state above the
// position's x, z and y nibbles.
func ReadBlockStateWithPosition(r *buf.Reader) BlockStateWithPosition {
	data := r.VarU64()
	if r.Err() != nil {
		return BlockStateWithPosition{}
	}
	id := uint32(data >> 12)
	state := block.State(id)
	if !state.Valid() {
		r.Failf("unexpected enum variant %d", int32(id))
		return BlockStateWithPosition{}
	}
	return BlockStateWithPosition{
		Pos:   core.ChunkSectionBlockPos{X: uint8(data >> 8 & 15), Y: uint8(data & 15), Z: uint8(data >> 4 & 15)},
		State: state,
	}
}

func WriteBlockStateWithPosition(w *buf.Writer, v BlockStateWithPosition) {
	w.VarU64(uint64(v.State)<<12 | uint64(v.Pos.X)<<8 | uint64(v.Pos.Z)<<4 | uint64(v.Pos.Y))
}
