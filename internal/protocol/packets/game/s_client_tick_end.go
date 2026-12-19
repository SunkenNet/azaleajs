package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundClientTickEnd struct {
}

func (*ServerboundClientTickEnd) ID() int32 { return packetid.PlayServerboundClientTickEnd }

func (*ServerboundClientTickEnd) serverboundPacket() {}

func (*ServerboundClientTickEnd) Read(*buf.Reader) {}

func (*ServerboundClientTickEnd) Write(*buf.Writer) {}
