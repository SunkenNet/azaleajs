package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundLowDiskSpaceWarning struct {
}

func (*ClientboundLowDiskSpaceWarning) ID() int32 { return packetid.PlayClientboundLowDiskSpaceWarning }

func (*ClientboundLowDiskSpaceWarning) clientboundPacket() {}

func (*ClientboundLowDiskSpaceWarning) Read(*buf.Reader) {}

func (*ClientboundLowDiskSpaceWarning) Write(*buf.Writer) {}
