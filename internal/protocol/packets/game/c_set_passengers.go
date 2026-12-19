package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundSetPassengers struct {
	Vehicle    core.MinecraftEntityID
	Passengers []core.MinecraftEntityID
}

func (*ClientboundSetPassengers) ID() int32 { return packetid.PlayClientboundSetPassengers }

func (*ClientboundSetPassengers) clientboundPacket() {}

func (p *ClientboundSetPassengers) Read(r *buf.Reader) {
	p.Vehicle = core.ReadMinecraftEntityIDVar(r)
	p.Passengers = buf.List(r, core.ReadMinecraftEntityIDVar)
}

func (p *ClientboundSetPassengers) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.Vehicle)
	buf.WriteList(w, p.Passengers, core.WriteMinecraftEntityIDVar)
}
