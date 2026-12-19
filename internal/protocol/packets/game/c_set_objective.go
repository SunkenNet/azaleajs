package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundSetObjective struct {
	ObjectiveName string
	Method        ObjectiveMethod
}

func (*ClientboundSetObjective) ID() int32 { return packetid.PlayClientboundSetObjective }

func (*ClientboundSetObjective) clientboundPacket() {}

func (p *ClientboundSetObjective) Read(r *buf.Reader) {
	p.ObjectiveName = r.Text()
	p.Method = ReadObjectiveMethod(r)
}

func (p *ClientboundSetObjective) Write(w *buf.Writer) {
	w.Text(p.ObjectiveName)
	WriteObjectiveMethod(w, p.Method)
}

type ObjectiveMethodKind int32

const (
	ObjectiveMethodKindAdd ObjectiveMethodKind = iota
	ObjectiveMethodKindRemove
	ObjectiveMethodKindChange
)

type ObjectiveMethod interface{ isObjectiveMethod() }

type ObjectiveMethodAdd struct {
	DisplayName  chat.FormattedText
	RenderType   core.ObjectiveCriteria
	NumberFormat common.NumberFormat
}

type ObjectiveMethodRemove struct{}

type ObjectiveMethodChange struct {
	DisplayName  chat.FormattedText
	RenderType   core.ObjectiveCriteria
	NumberFormat common.NumberFormat
}

func (ObjectiveMethodAdd) isObjectiveMethod()    {}
func (ObjectiveMethodRemove) isObjectiveMethod() {}
func (ObjectiveMethodChange) isObjectiveMethod() {}

func ReadObjectiveMethod(r *buf.Reader) ObjectiveMethod {
	kind := common.ReadEnum[ObjectiveMethodKind](r, 3)
	if kind == ObjectiveMethodKindRemove {
		return ObjectiveMethodRemove{}
	}
	add := ObjectiveMethodAdd{
		DisplayName:  chat.Read(r),
		RenderType:   core.ReadObjectiveCriteria(r),
		NumberFormat: common.ReadNilable(r, common.ReadNumberFormat),
	}
	if kind == ObjectiveMethodKindChange {
		return ObjectiveMethodChange(add)
	}
	return add
}

func WriteObjectiveMethod(w *buf.Writer, v ObjectiveMethod) {
	switch v := v.(type) {
	case ObjectiveMethodAdd:
		writeObjective(w, ObjectiveMethodKindAdd, v)
	case ObjectiveMethodRemove:
		w.VarU32(uint32(ObjectiveMethodKindRemove))
	case ObjectiveMethodChange:
		writeObjective(w, ObjectiveMethodKindChange, ObjectiveMethodAdd(v))
	default:
		w.Failf("unknown ObjectiveMethod variant %T", v)
	}
}

func writeObjective(w *buf.Writer, kind ObjectiveMethodKind, v ObjectiveMethodAdd) {
	w.VarU32(uint32(kind))
	chat.Write(w, v.DisplayName)
	core.WriteObjectiveCriteria(w, v.RenderType)
	common.WriteNilable(w, v.NumberFormat, common.WriteNumberFormat)
}
