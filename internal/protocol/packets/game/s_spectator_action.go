package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSpectatorAction struct {
	SpectateEntityID core.OptionalEntityID
}

func (*ServerboundSpectatorAction) ID() int32 { return packetid.PlayServerboundSpectatorAction }

func (*ServerboundSpectatorAction) serverboundPacket() {}

func (p *ServerboundSpectatorAction) Read(r *buf.Reader) {
	p.SpectateEntityID = core.ReadOptionalEntityID(r)
}

func (p *ServerboundSpectatorAction) Write(w *buf.Writer) {
	core.WriteOptionalEntityID(w, p.SpectateEntityID)
}
