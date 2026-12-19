package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundUpdateAdvancements struct {
	ShouldReset      bool
	Added            []PositionedAdvancement
	Removed          []core.Identifier
	Progress         []buf.Pair[core.Identifier, []buf.Pair[string, CriterionProgress]]
	ShowAdvancements bool
}

func (*ClientboundUpdateAdvancements) ID() int32 { return packetid.PlayClientboundUpdateAdvancements }

func (*ClientboundUpdateAdvancements) clientboundPacket() {}

func (p *ClientboundUpdateAdvancements) Read(r *buf.Reader) {
	p.ShouldReset = r.Bool()
	p.Added = buf.List(r, ReadPositionedAdvancement)
	p.Removed = buf.List(r, core.ReadIdentifier)
	p.Progress = buf.Map(r, core.ReadIdentifier, func(r *buf.Reader) []buf.Pair[string, CriterionProgress] {
		return buf.Map(r, (*buf.Reader).Text, ReadCriterionProgress)
	})
	p.ShowAdvancements = r.Bool()
}

func (p *ClientboundUpdateAdvancements) Write(w *buf.Writer) {
	w.Bool(p.ShouldReset)
	buf.WriteList(w, p.Added, WritePositionedAdvancement)
	buf.WriteList(w, p.Removed, core.WriteIdentifier)
	buf.WriteMap(w, p.Progress, core.WriteIdentifier, func(w *buf.Writer, v []buf.Pair[string, CriterionProgress]) {
		buf.WriteMap(w, v, (*buf.Writer).Text, WriteCriterionProgress)
	})
	w.Bool(p.ShowAdvancements)
}

type Advancement struct {
	ParentID            *core.Identifier
	Display             *DisplayInfo
	Requirements        [][]string
	SendsTelemetryEvent bool
}

func ReadAdvancement(r *buf.Reader) Advancement {
	return Advancement{
		ParentID:            buf.Option(r, core.ReadIdentifier),
		Display:             buf.Option(r, ReadDisplayInfo),
		Requirements:        buf.List(r, func(r *buf.Reader) []string { return buf.List(r, (*buf.Reader).Text) }),
		SendsTelemetryEvent: r.Bool(),
	}
}

func WriteAdvancement(w *buf.Writer, v Advancement) {
	buf.WriteOption(w, v.ParentID, core.WriteIdentifier)
	buf.WriteOption(w, v.Display, WriteDisplayInfo)
	buf.WriteList(w, v.Requirements, func(w *buf.Writer, v []string) { buf.WriteList(w, v, (*buf.Writer).Text) })
	w.Bool(v.SendsTelemetryEvent)
}

type DisplayInfo struct {
	Title       chat.FormattedText
	Description chat.FormattedText
	Icon        item.ItemStackTemplate
	Frame       FrameType
	ShowToast   bool
	Hidden      bool
	Background  *core.Identifier
}

type FrameType int32

const (
	FrameTypeTask FrameType = iota
	FrameTypeChallenge
	FrameTypeGoal
)

type CriterionProgress struct {
	Date *uint64
}

func ReadCriterionProgress(r *buf.Reader) CriterionProgress {
	return CriterionProgress{
		Date: buf.Option(r, (*buf.Reader).U64),
	}
}

func WriteCriterionProgress(w *buf.Writer, v CriterionProgress) {
	buf.WriteOption(w, v.Date, (*buf.Writer).U64)
}

type PositionedAdvancement struct {
	Advancement AdvancementHolder
	X           float32
	Y           float32
}

func ReadPositionedAdvancement(r *buf.Reader) PositionedAdvancement {
	return PositionedAdvancement{
		Advancement: ReadAdvancementHolder(r),
		X:           r.F32(),
		Y:           r.F32(),
	}
}

func WritePositionedAdvancement(w *buf.Writer, v PositionedAdvancement) {
	WriteAdvancementHolder(w, v.Advancement)
	w.F32(v.X)
	w.F32(v.Y)
}

type AdvancementHolder struct {
	ID    core.Identifier
	Value Advancement
}

func ReadAdvancementHolder(r *buf.Reader) AdvancementHolder {
	return AdvancementHolder{
		ID:    core.ReadIdentifier(r),
		Value: ReadAdvancement(r),
	}
}

func WriteAdvancementHolder(w *buf.Writer, v AdvancementHolder) {
	core.WriteIdentifier(w, v.ID)
	WriteAdvancement(w, v.Value)
}

// ReadDisplayInfo reads the display's text and icon, then an i32 of flags:
// 1 has a background, 2 shows a toast, 4 is hidden.
func ReadDisplayInfo(r *buf.Reader) DisplayInfo {
	d := DisplayInfo{
		Title:       chat.Read(r),
		Description: chat.Read(r),
		Icon:        item.ReadItemStackTemplate(r),
		Frame:       common.ReadEnum[FrameType](r, 3),
	}
	data := r.U32()
	d.ShowToast = data&0b10 != 0
	d.Hidden = data&0b100 != 0
	if data&0b1 != 0 {
		background := core.ReadIdentifier(r)
		d.Background = &background
	}
	return d
}

func WriteDisplayInfo(w *buf.Writer, d DisplayInfo) {
	chat.Write(w, d.Title)
	chat.Write(w, d.Description)
	item.WriteItemStackTemplate(w, d.Icon)
	w.VarU32(uint32(d.Frame))
	var data uint32
	if d.Background != nil {
		data |= 0b1
	}
	if d.ShowToast {
		data |= 0b10
	}
	if d.Hidden {
		data |= 0b100
	}
	w.U32(data)
	if d.Background != nil {
		core.WriteIdentifier(w, *d.Background)
	}
}
