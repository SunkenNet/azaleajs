package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundBlockEntityData struct {
	Pos             core.BlockPos
	BlockEntityType registry.BlockEntityKind
	Tag             *nbt.Compound
}

func (*ClientboundBlockEntityData) ID() int32 { return packetid.PlayClientboundBlockEntityData }

func (*ClientboundBlockEntityData) clientboundPacket() {}

func (p *ClientboundBlockEntityData) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.BlockEntityType = registry.Read[registry.BlockEntityKind](r)
	p.Tag = nbt.ReadRoot(r)
}

func (p *ClientboundBlockEntityData) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	registry.Write[registry.BlockEntityKind](w, p.BlockEntityType)
	nbt.WriteRoot(w, p.Tag)
}
