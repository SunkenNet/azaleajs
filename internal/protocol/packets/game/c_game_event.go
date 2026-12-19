package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundGameEvent struct {
	Event EventType
	Param float32
}

func (*ClientboundGameEvent) ID() int32 { return packetid.PlayClientboundGameEvent }

func (*ClientboundGameEvent) clientboundPacket() {}

func (p *ClientboundGameEvent) Read(r *buf.Reader) {
	p.Event = common.ReadEnum[EventType](r, 14)
	p.Param = r.F32()
}

func (p *ClientboundGameEvent) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Event))
	w.F32(p.Param)
}

type EventType int32

const (
	EventTypeNoRespawnBlockAvailable EventType = iota
	EventTypeStartRaining
	EventTypeStopRaining
	EventTypeChangeGameMode
	EventTypeWinGame
	EventTypeDemoEvent
	EventTypeArrowHitPlayer
	EventTypeRainLevelChange
	EventTypeThunderLevelChange
	EventTypePufferFishSting
	EventTypeGuardianElderEffect
	EventTypeImmediateRespawn
	EventTypeLimitedCrafting
	EventTypeWaitForLevelChunks
)
