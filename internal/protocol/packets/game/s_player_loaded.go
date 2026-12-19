package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPlayerLoaded struct {
}

func (*ServerboundPlayerLoaded) ID() int32 { return packetid.PlayServerboundPlayerLoaded }

func (*ServerboundPlayerLoaded) serverboundPacket() {}

func (*ServerboundPlayerLoaded) Read(*buf.Reader) {}

func (*ServerboundPlayerLoaded) Write(*buf.Writer) {}
