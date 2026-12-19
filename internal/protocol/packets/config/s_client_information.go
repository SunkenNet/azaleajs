package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundClientInformation struct {
	Information common.ClientInformation
}

func (*ServerboundClientInformation) ID() int32 {
	return packetid.ConfigurationServerboundClientInformation
}

func (*ServerboundClientInformation) serverboundPacket() {}

func (p *ServerboundClientInformation) Read(r *buf.Reader) {
	p.Information = common.ReadClientInformation(r)
}

func (p *ServerboundClientInformation) Write(w *buf.Writer) {
	common.WriteClientInformation(w, p.Information)
}
