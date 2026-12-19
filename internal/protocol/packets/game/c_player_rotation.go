package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerRotation struct {
	YRot      float32
	RelativeY bool
	XRot      float32
	RelativeX bool
}

func (*ClientboundPlayerRotation) ID() int32 { return packetid.PlayClientboundPlayerRotation }

func (*ClientboundPlayerRotation) clientboundPacket() {}

func (p *ClientboundPlayerRotation) Read(r *buf.Reader) {
	p.YRot = r.F32()
	p.RelativeY = r.Bool()
	p.XRot = r.F32()
	p.RelativeX = r.Bool()
}

func (p *ClientboundPlayerRotation) Write(w *buf.Writer) {
	w.F32(p.YRot)
	w.Bool(p.RelativeY)
	w.F32(p.XRot)
	w.Bool(p.RelativeX)
}
