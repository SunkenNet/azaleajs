package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundStartConfiguration struct {
}

func (*ClientboundStartConfiguration) ID() int32 { return packetid.PlayClientboundStartConfiguration }

func (*ClientboundStartConfiguration) clientboundPacket() {}

func (*ClientboundStartConfiguration) Read(*buf.Reader) {}

func (*ClientboundStartConfiguration) Write(*buf.Writer) {}
