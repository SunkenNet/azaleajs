package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundClientCommand struct {
	Action ClientCommandAction
}

func (*ServerboundClientCommand) ID() int32 { return packetid.PlayServerboundClientCommand }

func (*ServerboundClientCommand) serverboundPacket() {}

func (p *ServerboundClientCommand) Read(r *buf.Reader) {
	p.Action = common.ReadEnum[ClientCommandAction](r, 3)
}

func (p *ServerboundClientCommand) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Action))
}

type ClientCommandAction int32

const (
	ClientCommandActionPerformRespawn ClientCommandAction = iota
	ClientCommandActionRequestStats
	ClientCommandActionRequestGameruleValues
)
