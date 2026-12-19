package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundPlayerCombatKill struct {
	PlayerID core.MinecraftEntityID
	Message  chat.FormattedText
}

func (*ClientboundPlayerCombatKill) ID() int32 { return packetid.PlayClientboundPlayerCombatKill }

func (*ClientboundPlayerCombatKill) clientboundPacket() {}

func (p *ClientboundPlayerCombatKill) Read(r *buf.Reader) {
	p.PlayerID = core.ReadMinecraftEntityIDVar(r)
	p.Message = chat.Read(r)
}

func (p *ClientboundPlayerCombatKill) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.PlayerID)
	chat.Write(w, p.Message)
}
