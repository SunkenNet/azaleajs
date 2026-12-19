package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundAcceptCodeOfConduct struct {
}

func (*ServerboundAcceptCodeOfConduct) ID() int32 {
	return packetid.ConfigurationServerboundAcceptCodeOfConduct
}

func (*ServerboundAcceptCodeOfConduct) serverboundPacket() {}

func (*ServerboundAcceptCodeOfConduct) Read(*buf.Reader) {}

func (*ServerboundAcceptCodeOfConduct) Write(*buf.Writer) {}
