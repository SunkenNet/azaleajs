package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundLoginAcknowledged struct {
}

func (*ServerboundLoginAcknowledged) ID() int32 { return packetid.LoginServerboundLoginAcknowledged }

func (*ServerboundLoginAcknowledged) serverboundPacket() {}

func (*ServerboundLoginAcknowledged) Read(*buf.Reader) {}

func (*ServerboundLoginAcknowledged) Write(*buf.Writer) {}
