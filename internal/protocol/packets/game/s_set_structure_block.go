package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundSetStructureBlock struct {
	Pos        core.BlockPos
	UpdateType UpdateType
	Mode       StructureMode
	Name       string
	Offset     BytePosition
	Size       BytePosition
	Mirror     Mirror
	Rotation   Rotation
	Data       string
	Integrity  float32
	Seed       uint64
	Flags      Flags
}

func (*ServerboundSetStructureBlock) ID() int32 { return packetid.PlayServerboundSetStructureBlock }

func (*ServerboundSetStructureBlock) serverboundPacket() {}

func (p *ServerboundSetStructureBlock) Read(r *buf.Reader) {
	p.Pos = core.ReadBlockPos(r)
	p.UpdateType = common.ReadEnum[UpdateType](r, 4)
	p.Mode = common.ReadEnum[StructureMode](r, 4)
	p.Name = r.Text()
	p.Offset = ReadBytePosition(r)
	p.Size = ReadBytePosition(r)
	p.Mirror = common.ReadEnum[Mirror](r, 3)
	p.Rotation = ReadRotation(r)
	p.Data = r.Text()
	p.Integrity = r.F32()
	p.Seed = r.VarU64()
	p.Flags = ReadFlags(r)
}

func (p *ServerboundSetStructureBlock) Write(w *buf.Writer) {
	core.WriteBlockPos(w, p.Pos)
	w.VarU32(uint32(p.UpdateType))
	w.VarU32(uint32(p.Mode))
	w.Text(p.Name)
	WriteBytePosition(w, p.Offset)
	WriteBytePosition(w, p.Size)
	w.VarU32(uint32(p.Mirror))
	WriteRotation(w, p.Rotation)
	w.Text(p.Data)
	w.F32(p.Integrity)
	w.VarU64(p.Seed)
	WriteFlags(w, p.Flags)
}

type BytePosition struct {
	X uint8
	Y uint8
	Z uint8
}

func ReadBytePosition(r *buf.Reader) BytePosition {
	return BytePosition{
		X: r.U8(),
		Y: r.U8(),
		Z: r.U8(),
	}
}

func WriteBytePosition(w *buf.Writer, v BytePosition) {
	w.U8(v.X)
	w.U8(v.Y)
	w.U8(v.Z)
}

type UpdateType int32

const (
	UpdateTypeUpdateData UpdateType = iota
	UpdateTypeSaveArea
	UpdateTypeLoadArea
	UpdateTypeScanArea
)

type StructureMode int32

const (
	StructureModeSave StructureMode = iota
	StructureModeLoad
	StructureModeCorner
	StructureModeData
)

type Mirror int32

const (
	MirrorNone Mirror = iota
	MirrorLeftRight
	MirrorFrontBack
)

type Rotation int32

const (
	RotationNone Rotation = iota
	RotationClockwise90
	RotationClockwise180
	RotationCounterclockwise90
)

func ReadRotation(r *buf.Reader) Rotation { return common.ReadEnum[Rotation](r, 4) }

func WriteRotation(w *buf.Writer, v Rotation) { w.VarU32(uint32(v)) }

type Flags struct {
	IgnoreEntities  bool
	ShowAir         bool
	ShowBoundingBox bool
}

func ReadFlags(r *buf.Reader) Flags {
	set := core.ReadFixedBitSet(r, 3)
	return Flags{IgnoreEntities: set.Index(0), ShowAir: set.Index(1), ShowBoundingBox: set.Index(2)}
}

func WriteFlags(w *buf.Writer, v Flags) {
	common.WriteFlags(w, v.IgnoreEntities, v.ShowAir, v.ShowBoundingBox)
}
