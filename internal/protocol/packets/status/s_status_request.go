package status

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundStatusRequest struct {
}

func (*ServerboundStatusRequest) ID() int32 { return packetid.StatusServerboundStatusRequest }

func (*ServerboundStatusRequest) serverboundPacket() {}

func (*ServerboundStatusRequest) Read(*buf.Reader) {}

func (*ServerboundStatusRequest) Write(*buf.Writer) {}
