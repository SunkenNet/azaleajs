package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundConfigurationAcknowledged struct {
}

func (*ServerboundConfigurationAcknowledged) ID() int32 {
	return packetid.PlayServerboundConfigurationAcknowledged
}

func (*ServerboundConfigurationAcknowledged) serverboundPacket() {}

func (*ServerboundConfigurationAcknowledged) Read(*buf.Reader) {}

func (*ServerboundConfigurationAcknowledged) Write(*buf.Writer) {}
