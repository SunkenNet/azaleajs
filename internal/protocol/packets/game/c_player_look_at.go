package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPlayerLookAt struct {
	FromAnchor Anchor
	Pos        core.Vec3
	Entity     *AtEntity
}

func (*ClientboundPlayerLookAt) ID() int32 { return packetid.PlayClientboundPlayerLookAt }

func (*ClientboundPlayerLookAt) clientboundPacket() {}

func (p *ClientboundPlayerLookAt) Read(r *buf.Reader) {
	p.FromAnchor = ReadAnchor(r)
	p.Pos = core.ReadVec3(r)
	p.Entity = buf.Option(r, ReadAtEntity)
}

func (p *ClientboundPlayerLookAt) Write(w *buf.Writer) {
	WriteAnchor(w, p.FromAnchor)
	core.WriteVec3(w, p.Pos)
	buf.WriteOption(w, p.Entity, WriteAtEntity)
}

type Anchor int32

const (
	AnchorFeet Anchor = iota
	AnchorEyes
)

func ReadAnchor(r *buf.Reader) Anchor { return common.ReadEnum[Anchor](r, 2) }

func WriteAnchor(w *buf.Writer, v Anchor) { w.VarU32(uint32(v)) }

type AtEntity struct {
	Entity   uint32
	ToAnchor Anchor
}

func ReadAtEntity(r *buf.Reader) AtEntity {
	return AtEntity{
		Entity:   r.VarU32(),
		ToAnchor: ReadAnchor(r),
	}
}

func WriteAtEntity(w *buf.Writer, v AtEntity) {
	w.VarU32(v.Entity)
	WriteAnchor(w, v.ToAnchor)
}
