package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetDefaultSpawnPosition struct {
	GlobalPos core.GlobalPos
	Yaw       float32
	Pitch     float32
}

func (*ClientboundSetDefaultSpawnPosition) ID() int32 {
	return packetid.PlayClientboundSetDefaultSpawnPosition
}

func (*ClientboundSetDefaultSpawnPosition) clientboundPacket() {}

func (p *ClientboundSetDefaultSpawnPosition) Read(r *buf.Reader) {
	p.GlobalPos = core.ReadGlobalPos(r)
	p.Yaw = r.F32()
	p.Pitch = r.F32()
}

func (p *ClientboundSetDefaultSpawnPosition) Write(w *buf.Writer) {
	core.WriteGlobalPos(w, p.GlobalPos)
	w.F32(p.Yaw)
	w.F32(p.Pitch)
}
