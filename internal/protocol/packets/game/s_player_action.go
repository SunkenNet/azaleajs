package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundPlayerAction struct {
	Action    PlayerActionKind
	Pos       core.BlockPos
	Direction core.Direction
	Seq       uint32
}

func (*ServerboundPlayerAction) ID() int32 { return packetid.PlayServerboundPlayerAction }

func (*ServerboundPlayerAction) serverboundPacket() {}

func (p *ServerboundPlayerAction) Read(r *buf.Reader) {
	p.Action = common.ReadEnum[PlayerActionKind](r, 10)
	p.Pos = core.ReadBlockPos(r)
	p.Direction = core.ReadDirection(r)
	p.Seq = r.VarU32()
}

func (p *ServerboundPlayerAction) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Action))
	core.WriteBlockPos(w, p.Pos)
	core.WriteDirection(w, p.Direction)
	w.VarU32(p.Seq)
}

type PlayerActionKind int32

const (
	PlayerActionKindStartDestroyBlock PlayerActionKind = iota
	PlayerActionKindChangeDestroyDirection
	PlayerActionKindAbortDestroyBlock
	PlayerActionKindStopDestroyBlock
	PlayerActionKindDropAllItems
	PlayerActionKindDropItem
	PlayerActionKindReleaseUseItem
	PlayerActionKindCancelUseItem
	PlayerActionKindSwapItemWithOffhand
	PlayerActionKindStab
)
