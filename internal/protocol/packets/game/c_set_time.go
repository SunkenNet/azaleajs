package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry/data"
)

type ClientboundSetTime struct {
	GameTime     uint64
	ClockUpdates []buf.Pair[data.WorldClock, ClockState]
}

func (*ClientboundSetTime) ID() int32 { return packetid.PlayClientboundSetTime }

func (*ClientboundSetTime) clientboundPacket() {}

func (p *ClientboundSetTime) Read(r *buf.Reader) {
	p.GameTime = r.U64()
	p.ClockUpdates = buf.Map(r, data.Read[data.WorldClock], ReadClockState)
}

func (p *ClientboundSetTime) Write(w *buf.Writer) {
	w.U64(p.GameTime)
	buf.WriteMap(w, p.ClockUpdates, data.Write[data.WorldClock], WriteClockState)
}

type ClockState struct {
	TotalTicks  uint64
	PartialTick float32
	Rate        float32
}

func ReadClockState(r *buf.Reader) ClockState {
	return ClockState{
		TotalTicks:  r.VarU64(),
		PartialTick: r.F32(),
		Rate:        r.F32(),
	}
}

func WriteClockState(w *buf.Writer, v ClockState) {
	w.VarU64(v.TotalTicks)
	w.F32(v.PartialTick)
	w.F32(v.Rate)
}
