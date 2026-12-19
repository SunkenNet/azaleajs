package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundResetChat struct {
}

func (*ClientboundResetChat) ID() int32 { return packetid.ConfigurationClientboundResetChat }

func (*ClientboundResetChat) clientboundPacket() {}

func (*ClientboundResetChat) Read(*buf.Reader) {}

func (*ClientboundResetChat) Write(*buf.Writer) {}
