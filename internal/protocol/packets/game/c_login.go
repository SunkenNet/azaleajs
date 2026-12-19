package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundLogin struct {
	EntityID           core.MinecraftEntityID
	Hardcore           bool
	Levels             []core.Identifier
	MaxPlayers         int32
	ChunkRadius        uint32
	SimulationDistance uint32
	ReducedDebugInfo   bool
	ShowDeathScreen    bool
	DoLimitedCrafting  bool
	Common             common.CommonPlayerSpawnInfo
	OnlineMode         bool
	EnforcesSecureChat bool
}

func (*ClientboundLogin) ID() int32 { return packetid.PlayClientboundLogin }

func (*ClientboundLogin) clientboundPacket() {}

func (p *ClientboundLogin) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityID(r)
	p.Hardcore = r.Bool()
	p.Levels = buf.List(r, core.ReadIdentifier)
	p.MaxPlayers = r.VarInt()
	p.ChunkRadius = r.VarU32()
	p.SimulationDistance = r.VarU32()
	p.ReducedDebugInfo = r.Bool()
	p.ShowDeathScreen = r.Bool()
	p.DoLimitedCrafting = r.Bool()
	p.Common = common.ReadCommonPlayerSpawnInfo(r)
	p.OnlineMode = r.Bool()
	p.EnforcesSecureChat = r.Bool()
}

func (p *ClientboundLogin) Write(w *buf.Writer) {
	core.WriteMinecraftEntityID(w, p.EntityID)
	w.Bool(p.Hardcore)
	buf.WriteList(w, p.Levels, core.WriteIdentifier)
	w.VarInt(p.MaxPlayers)
	w.VarU32(p.ChunkRadius)
	w.VarU32(p.SimulationDistance)
	w.Bool(p.ReducedDebugInfo)
	w.Bool(p.ShowDeathScreen)
	w.Bool(p.DoLimitedCrafting)
	common.WriteCommonPlayerSpawnInfo(w, p.Common)
	w.Bool(p.OnlineMode)
	w.Bool(p.EnforcesSecureChat)
}
