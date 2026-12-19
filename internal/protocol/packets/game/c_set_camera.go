package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetCamera struct {
	CameraID core.MinecraftEntityID
}

func (*ClientboundSetCamera) ID() int32 { return packetid.PlayClientboundSetCamera }

func (*ClientboundSetCamera) clientboundPacket() {}

func (p *ClientboundSetCamera) Read(r *buf.Reader) {
	p.CameraID = core.ReadMinecraftEntityIDVar(r)
}

func (p *ClientboundSetCamera) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.CameraID)
}
