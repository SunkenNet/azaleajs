package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundBundleDelimiter struct {
}

func (*ClientboundBundleDelimiter) ID() int32 { return packetid.PlayClientboundBundleDelimiter }

func (*ClientboundBundleDelimiter) clientboundPacket() {}

func (*ClientboundBundleDelimiter) Read(*buf.Reader) {}

func (*ClientboundBundleDelimiter) Write(*buf.Writer) {}
