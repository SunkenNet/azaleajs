package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundBlockDestruction struct {
	EntityID core.MinecraftEntityID
	Pos      core.BlockPos
	Progress uint8
}

func (*ClientboundBlockDestruction) ID() int32 { return packetid.PlayClientboundBlockDestruction }

func (*ClientboundBlockDestruction) clientboundPacket() {}

func (p *ClientboundBlockDestruction) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Pos = core.ReadBlockPos(r)
	p.Progress = r.U8()
}

func (p *ClientboundBlockDestruction) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	core.WriteBlockPos(w, p.Pos)
	w.U8(p.Progress)
}
