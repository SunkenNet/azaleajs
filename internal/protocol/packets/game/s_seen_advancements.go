package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundSeenAdvancements struct {
	Action SeenAdvancementsAction
	Tab    *core.Identifier
}

func (*ServerboundSeenAdvancements) ID() int32 { return packetid.PlayServerboundSeenAdvancements }

func (*ServerboundSeenAdvancements) serverboundPacket() {}

type SeenAdvancementsAction int32

const (
	SeenAdvancementsActionOpenedTab SeenAdvancementsAction = iota
	SeenAdvancementsActionClosedScreen
)

// Read reads the tab only when the action opened one.
func (p *ServerboundSeenAdvancements) Read(r *buf.Reader) {
	p.Action = common.ReadEnum[SeenAdvancementsAction](r, 2)
	if p.Action == SeenAdvancementsActionOpenedTab {
		tab := core.ReadIdentifier(r)
		p.Tab = &tab
	}
}

func (p *ServerboundSeenAdvancements) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Action))
	if p.Tab != nil {
		core.WriteIdentifier(w, *p.Tab)
	}
}
