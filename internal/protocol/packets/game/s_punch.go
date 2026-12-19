package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPunch struct {
}

func (*ServerboundPunch) ID() int32 { return packetid.PlayServerboundPunch }

func (*ServerboundPunch) serverboundPacket() {}

func (*ServerboundPunch) Read(*buf.Reader) {}

func (*ServerboundPunch) Write(*buf.Writer) {}
