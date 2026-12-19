package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundCustomClickAction struct {
	ActionID core.Identifier
	Payload  nbt.Tag
}

func (*ServerboundCustomClickAction) ID() int32 {
	return packetid.ConfigurationServerboundCustomClickAction
}

func (*ServerboundCustomClickAction) serverboundPacket() {}

func (p *ServerboundCustomClickAction) Read(r *buf.Reader) {
	p.ActionID = core.ReadIdentifier(r)
	p.Payload = common.ReadClickPayload(r)
}

func (p *ServerboundCustomClickAction) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.ActionID)
	common.WriteClickPayload(w, p.Payload)
}
