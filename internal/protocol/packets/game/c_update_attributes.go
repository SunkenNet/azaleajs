package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/registry"
)

type ClientboundUpdateAttributes struct {
	EntityID core.MinecraftEntityID
	Values   []AttributeSnapshot
}

func (*ClientboundUpdateAttributes) ID() int32 { return packetid.PlayClientboundUpdateAttributes }

func (*ClientboundUpdateAttributes) clientboundPacket() {}

func (p *ClientboundUpdateAttributes) Read(r *buf.Reader) {
	p.EntityID = core.ReadMinecraftEntityIDVar(r)
	p.Values = buf.List(r, ReadAttributeSnapshot)
}

func (p *ClientboundUpdateAttributes) Write(w *buf.Writer) {
	core.WriteMinecraftEntityIDVar(w, p.EntityID)
	buf.WriteList(w, p.Values, WriteAttributeSnapshot)
}

type AttributeSnapshot struct {
	Attribute registry.Attribute
	Base      float64
	Modifiers []item.AttributeModifier
}

func ReadAttributeSnapshot(r *buf.Reader) AttributeSnapshot {
	return AttributeSnapshot{
		Attribute: registry.Read[registry.Attribute](r),
		Base:      r.F64(),
		Modifiers: buf.List(r, item.ReadAttributeModifier),
	}
}

func WriteAttributeSnapshot(w *buf.Writer, v AttributeSnapshot) {
	registry.Write[registry.Attribute](w, v.Attribute)
	w.F64(v.Base)
	buf.WriteList(w, v.Modifiers, item.WriteAttributeModifier)
}
