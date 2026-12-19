package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/registry"
)

type ServerboundTestInstanceBlockAction struct {
	Pos    core.BlockPos
	Action TestInstanceBlockAction
	Data   TestInstanceBlockEntityData
}

func (*ServerboundTestInstanceBlockAction) ID() int32 {
	return packetid.PlayServerboundTestInstanceBlockAction
}

func (*ServerboundTestInstanceBlockAction) serverboundPacket() {}

func (p *ServerboundTestInstanceBlockAction) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.Action = common.ReadEnum[TestInstanceBlockAction](r, 7)
	p.Data = ReadTestInstanceBlockEntityData(r)
}

func (p *ServerboundTestInstanceBlockAction) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.VarU32(uint32(p.Action))
	WriteTestInstanceBlockEntityData(w, p.Data)
}

type TestInstanceBlockAction int32

const (
	TestInstanceBlockActionInit TestInstanceBlockAction = iota
	TestInstanceBlockActionQuery
	TestInstanceBlockActionSet
	TestInstanceBlockActionReset
	TestInstanceBlockActionSave
	TestInstanceBlockActionExport
	TestInstanceBlockActionRun
)

type TestInstanceBlockEntityData struct {
	Test           *registry.TestInstanceKind
	Size           core.Vec3i
	Rotation       Rotation
	IgnoreEntities bool
	Status         TestInstanceBlockEntityStatus
	ErrorMessage   chat.FormattedText
}

func ReadTestInstanceBlockEntityData(r *buf.Reader) TestInstanceBlockEntityData {
	return TestInstanceBlockEntityData{
		Test:           buf.Option(r, registry.Read[registry.TestInstanceKind]),
		Size:           core.ReadVec3i(r),
		Rotation:       ReadRotation(r),
		IgnoreEntities: r.Bool(),
		Status:         common.ReadEnum[TestInstanceBlockEntityStatus](r, 3),
		ErrorMessage:   common.ReadNilable(r, chat.Read),
	}
}

func WriteTestInstanceBlockEntityData(w *buf.Writer, v TestInstanceBlockEntityData) {
	buf.WriteOption(w, v.Test, registry.Write[registry.TestInstanceKind])
	core.WriteVec3i(w, v.Size)
	WriteRotation(w, v.Rotation)
	w.Bool(v.IgnoreEntities)
	w.VarU32(uint32(v.Status))
	common.WriteNilable(w, v.ErrorMessage, chat.Write)
}

type TestInstanceBlockEntityStatus int32

const (
	TestInstanceBlockEntityStatusCleared TestInstanceBlockEntityStatus = iota
	TestInstanceBlockEntityStatusRunning
	TestInstanceBlockEntityStatusFinished
)
