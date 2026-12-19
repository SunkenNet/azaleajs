package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundMapItemData struct {
	MapID       uint32
	Scale       uint8
	Locked      bool
	Decorations *[]MapDecoration
	ColorPatch  *MapPatch
}

func (*ClientboundMapItemData) ID() int32 { return packetid.PlayClientboundMapItemData }

func (*ClientboundMapItemData) clientboundPacket() {}

func (p *ClientboundMapItemData) Read(r *buf.Reader) {
	p.MapID = r.VarU32()
	p.Scale = r.U8()
	p.Locked = r.Bool()
	p.Decorations = buf.Option(r, func(r *buf.Reader) []MapDecoration { return buf.List(r, ReadMapDecoration) })
	p.ColorPatch = ReadOptionalMapPatch(r)
}

func (p *ClientboundMapItemData) Write(w *buf.Writer) {
	w.VarU32(p.MapID)
	w.U8(p.Scale)
	w.Bool(p.Locked)
	buf.WriteOption(w, p.Decorations, func(w *buf.Writer, v []MapDecoration) { buf.WriteList(w, v, WriteMapDecoration) })
	WriteOptionalMapPatch(w, p.ColorPatch)
}

type MapDecoration struct {
	DecorationType DecorationType
	X              int8
	Y              int8
	Rot            int8
	Name           chat.FormattedText
}

func ReadMapDecoration(r *buf.Reader) MapDecoration {
	return MapDecoration{
		DecorationType: common.ReadEnum[DecorationType](r, 27),
		X:              r.I8(),
		Y:              r.I8(),
		Rot:            r.I8(),
		Name:           common.ReadNilable(r, chat.Read),
	}
}

func WriteMapDecoration(w *buf.Writer, v MapDecoration) {
	w.VarU32(uint32(v.DecorationType))
	w.I8(v.X)
	w.I8(v.Y)
	w.I8(v.Rot)
	common.WriteNilable(w, v.Name, chat.Write)
}

type MapPatch struct {
	Width     uint8
	Height    uint8
	StartX    uint8
	StartY    uint8
	MapColors []byte
}

type DecorationType int32

const (
	DecorationTypePlayer DecorationType = iota
	DecorationTypeFrame
	DecorationTypeRedMarker
	DecorationTypeBlueMarker
	DecorationTypeTargetX
	DecorationTypeTargetPoint
	DecorationTypePlayerOffMap
	DecorationTypePlayerOffLimits
	DecorationTypeMansion
	DecorationTypeMonument
	DecorationTypeBannerWhite
	DecorationTypeBannerOrange
	DecorationTypeBannerMagenta
	DecorationTypeBannerLightBlue
	DecorationTypeBannerYellow
	DecorationTypeBannerLime
	DecorationTypeBannerPink
	DecorationTypeBannerGray
	DecorationTypeBannerLightGray
	DecorationTypeBannerCyan
	DecorationTypeBannerPurple
	DecorationTypeBannerBlue
	DecorationTypeBannerBrown
	DecorationTypeBannerGreen
	DecorationTypeBannerRed
	DecorationTypeBannerBlack
	DecorationTypeRedX
)

// ReadOptionalMapPatch reads a map patch, or nothing when its width byte is
// 0. The width is the patch's own first field.
func ReadOptionalMapPatch(r *buf.Reader) *MapPatch {
	width := r.U8()
	if r.Err() != nil || width == 0 {
		return nil
	}
	patch := MapPatch{Width: width, Height: r.U8(), StartX: r.U8(), StartY: r.U8(), MapColors: r.ByteArray()}
	return &patch
}

func WriteOptionalMapPatch(w *buf.Writer, patch *MapPatch) {
	if patch == nil {
		w.U8(0)
		return
	}
	w.U8(patch.Width)
	w.U8(patch.Height)
	w.U8(patch.StartX)
	w.U8(patch.StartY)
	w.ByteArray(patch.MapColors)
}
