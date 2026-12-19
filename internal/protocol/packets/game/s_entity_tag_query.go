package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundEntityTagQuery struct {
	TransactionID uint32
	EntityID      core.MinecraftEntityID
}

func (*ServerboundEntityTagQuery) ID() int32 { return packetid.PlayServerboundEntityTagQuery }

func (*ServerboundEntityTagQuery) serverboundPacket() {}

func (p *ServerboundEntityTagQuery) Read(r *buf.Reader) {
	p.TransactionID = r.VarU32()
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
}

func (p *ServerboundEntityTagQuery) Write(w *buf.Writer) {
	w.VarU32(p.TransactionID)
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
}
