package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerCombatEnter struct {
}

func (*ClientboundPlayerCombatEnter) ID() int32 { return packetid.PlayClientboundPlayerCombatEnter }

func (*ClientboundPlayerCombatEnter) clientboundPacket() {}

func (*ClientboundPlayerCombatEnter) Read(*buf.Reader) {}

func (*ClientboundPlayerCombatEnter) Write(*buf.Writer) {}
