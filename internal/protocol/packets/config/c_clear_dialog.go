package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundClearDialog struct {
}

func (*ClientboundClearDialog) ID() int32 { return packetid.ConfigurationClientboundClearDialog }

func (*ClientboundClearDialog) clientboundPacket() {}

func (*ClientboundClearDialog) Read(*buf.Reader) {}

func (*ClientboundClearDialog) Write(*buf.Writer) {}
