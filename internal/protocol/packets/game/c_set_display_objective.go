package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundSetDisplayObjective struct {
	Slot          DisplaySlot
	ObjectiveName string
}

func (*ClientboundSetDisplayObjective) ID() int32 { return packetid.PlayClientboundSetDisplayObjective }

func (*ClientboundSetDisplayObjective) clientboundPacket() {}

func (p *ClientboundSetDisplayObjective) Read(r *buf.Reader) {
	p.Slot = common.ReadEnum[DisplaySlot](r, 19)
	p.ObjectiveName = r.Text()
}

func (p *ClientboundSetDisplayObjective) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Slot))
	w.Text(p.ObjectiveName)
}

type DisplaySlot int32

const (
	DisplaySlotList DisplaySlot = iota
	DisplaySlotSidebar
	DisplaySlotBelowName
	DisplaySlotTeamBlack
	DisplaySlotTeamDarkBlue
	DisplaySlotTeamDarkGreen
	DisplaySlotTeamDarkAqua
	DisplaySlotTeamDarkRed
	DisplaySlotTeamDarkPurple
	DisplaySlotTeamGold
	DisplaySlotTeamGray
	DisplaySlotTeamDarkGray
	DisplaySlotTeamBlue
	DisplaySlotTeamGreen
	DisplaySlotTeamAqua
	DisplaySlotTeamRed
	DisplaySlotTeamLightPurple
	DisplaySlotTeamYellow
	DisplaySlotTeamWhite
)
