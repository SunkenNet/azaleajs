package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundClientInformation struct {
	ClientInformation common.ClientInformation
}

func (*ServerboundClientInformation) ID() int32 { return packetid.PlayServerboundClientInformation }

func (*ServerboundClientInformation) serverboundPacket() {}

func (p *ServerboundClientInformation) Read(r *buf.Reader) {
	p.ClientInformation = common.ReadClientInformation(r)
}

func (p *ServerboundClientInformation) Write(w *buf.Writer) {
	common.WriteClientInformation(w, p.ClientInformation)
}
