package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundOpenScreen struct {
	ContainerID int32
	MenuType    registry.MenuKind
	Title       chat.FormattedText
}

func (*ClientboundOpenScreen) ID() int32 { return packetid.PlayClientboundOpenScreen }

func (*ClientboundOpenScreen) clientboundPacket() {}

func (p *ClientboundOpenScreen) Read(r *buf.Reader) {
	p.ContainerID = r.VarInt()
	p.MenuType = registry.Read[registry.MenuKind](r)
	p.Title = chat.Read(r)
}

func (p *ClientboundOpenScreen) Write(w *buf.Writer) {
	w.VarInt(p.ContainerID)
	registry.Write[registry.MenuKind](w, p.MenuType)
	chat.Write(w, p.Title)
}
