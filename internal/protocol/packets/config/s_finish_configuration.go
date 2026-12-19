package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundFinishConfiguration struct {
}

func (*ServerboundFinishConfiguration) ID() int32 {
	return packetid.ConfigurationServerboundFinishConfiguration
}

func (*ServerboundFinishConfiguration) serverboundPacket() {}

func (*ServerboundFinishConfiguration) Read(*buf.Reader) {}

func (*ServerboundFinishConfiguration) Write(*buf.Writer) {}
