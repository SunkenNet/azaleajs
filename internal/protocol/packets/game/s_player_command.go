package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundPlayerCommand struct {
	EntityID core.MinecraftEntityID
	Action   PlayerCommandAction
	Data     uint32
}

func (*ServerboundPlayerCommand) ID() int32 { return packetid.PlayServerboundPlayerCommand }

func (*ServerboundPlayerCommand) serverboundPacket() {}

func (p *ServerboundPlayerCommand) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Action = common.ReadEnum[PlayerCommandAction](r, 7)
	p.Data = r.VarU32()
}

func (p *ServerboundPlayerCommand) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	w.VarU32(uint32(p.Action))
	w.VarU32(p.Data)
}

type PlayerCommandAction int32

const (
	PlayerCommandActionStopSleeping PlayerCommandAction = iota
	PlayerCommandActionStartSprinting
	PlayerCommandActionStopSprinting
	PlayerCommandActionStartRidingJump
	PlayerCommandActionStopRidingJump
	PlayerCommandActionOpenInventory
	PlayerCommandActionStartFallFlying
)
