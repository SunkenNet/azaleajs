package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundFinishConfiguration struct {
}

func (*ClientboundFinishConfiguration) ID() int32 {
	return packetid.ConfigurationClientboundFinishConfiguration
}

func (*ClientboundFinishConfiguration) clientboundPacket() {}

func (*ClientboundFinishConfiguration) Read(*buf.Reader) {}

func (*ClientboundFinishConfiguration) Write(*buf.Writer) {}
