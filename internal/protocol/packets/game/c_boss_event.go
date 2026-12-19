package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundBossEvent struct {
	UUID      core.UUID
	Operation BossEventOperation
}

func (*ClientboundBossEvent) ID() int32 { return packetid.PlayClientboundBossEvent }

func (*ClientboundBossEvent) clientboundPacket() {}

func (p *ClientboundBossEvent) Read(r *buf.Reader) {
	p.UUID = core.ReadUUID(r)
	p.Operation = ReadBossEventOperation(r)
}

func (p *ClientboundBossEvent) Write(w *buf.Writer) {
	core.WriteUUID(w, p.UUID)
	WriteBossEventOperation(w, p.Operation)
}

type BossEventOperation interface{ isBossEventOperation() }

type BossEventOperationAdd struct {
	Value BossEventAdd
}

type BossEventOperationRemove struct{}

type BossEventOperationUpdateProgress struct {
	Value float32
}

type BossEventOperationUpdateName struct {
	Value chat.FormattedText
}

type BossEventOperationUpdateStyle struct {
	Value BossBarStyle
}

type BossEventOperationUpdateProperties struct {
	Value BossBarProperties
}

func (BossEventOperationAdd) isBossEventOperation()              {}
func (BossEventOperationRemove) isBossEventOperation()           {}
func (BossEventOperationUpdateProgress) isBossEventOperation()   {}
func (BossEventOperationUpdateName) isBossEventOperation()       {}
func (BossEventOperationUpdateStyle) isBossEventOperation()      {}
func (BossEventOperationUpdateProperties) isBossEventOperation() {}

type BossEventAdd struct {
	Name       chat.FormattedText
	Progress   float32
	Style      BossBarStyle
	Properties BossBarProperties
}

func ReadBossEventAdd(r *buf.Reader) BossEventAdd {
	return BossEventAdd{
		Name:       chat.Read(r),
		Progress:   r.F32(),
		Style:      ReadBossBarStyle(r),
		Properties: ReadBossBarProperties(r),
	}
}

func WriteBossEventAdd(w *buf.Writer, v BossEventAdd) {
	chat.Write(w, v.Name)
	w.F32(v.Progress)
	WriteBossBarStyle(w, v.Style)
	WriteBossBarProperties(w, v.Properties)
}

type BossBarStyle struct {
	Color   BossBarColor
	Overlay BossBarOverlay
}

func ReadBossBarStyle(r *buf.Reader) BossBarStyle {
	return BossBarStyle{
		Color:   common.ReadEnum[BossBarColor](r, 7),
		Overlay: common.ReadEnum[BossBarOverlay](r, 5),
	}
}

func WriteBossBarStyle(w *buf.Writer, v BossBarStyle) {
	w.VarU32(uint32(v.Color))
	w.VarU32(uint32(v.Overlay))
}

type BossBarColor int32

const (
	BossBarColorPink BossBarColor = iota
	BossBarColorBlue
	BossBarColorRed
	BossBarColorGreen
	BossBarColorYellow
	BossBarColorPurple
	BossBarColorWhite
)

type BossBarOverlay int32

const (
	BossBarOverlayProgress BossBarOverlay = iota
	BossBarOverlayNotched6
	BossBarOverlayNotched10
	BossBarOverlayNotched12
	BossBarOverlayNotched20
)

type BossBarProperties struct {
	DarkenScreen   bool
	PlayMusic      bool
	CreateWorldFog bool
}

// ReadBossEventOperation fails on an unknown operation, as azalea's hand
// written reader does.
func ReadBossEventOperation(r *buf.Reader) BossEventOperation {
	id := r.VarU32()
	if r.Err() != nil {
		return nil
	}
	switch id {
	case 0:
		return BossEventOperationAdd{Value: ReadBossEventAdd(r)}
	case 1:
		return BossEventOperationRemove{}
	case 2:
		return BossEventOperationUpdateProgress{Value: r.F32()}
	case 3:
		return BossEventOperationUpdateName{Value: chat.Read(r)}
	case 4:
		return BossEventOperationUpdateStyle{Value: ReadBossBarStyle(r)}
	case 5:
		return BossEventOperationUpdateProperties{Value: ReadBossBarProperties(r)}
	}
	r.Failf("unexpected enum variant %d", int32(id))
	return nil
}

func WriteBossEventOperation(w *buf.Writer, v BossEventOperation) {
	switch v := v.(type) {
	case BossEventOperationAdd:
		w.VarU32(0)
		WriteBossEventAdd(w, v.Value)
	case BossEventOperationRemove:
		w.VarU32(1)
	case BossEventOperationUpdateProgress:
		w.VarU32(2)
		w.F32(v.Value)
	case BossEventOperationUpdateName:
		w.VarU32(3)
		chat.Write(w, v.Value)
	case BossEventOperationUpdateStyle:
		w.VarU32(4)
		WriteBossBarStyle(w, v.Value)
	case BossEventOperationUpdateProperties:
		w.VarU32(5)
		WriteBossBarProperties(w, v.Value)
	default:
		w.Failf("unknown BossEventOperation variant %T", v)
	}
}

func ReadBossBarProperties(r *buf.Reader) BossBarProperties {
	set := core.ReadFixedBitSet(r, 3)
	return BossBarProperties{DarkenScreen: set.Index(0), PlayMusic: set.Index(1), CreateWorldFog: set.Index(2)}
}

func WriteBossBarProperties(w *buf.Writer, v BossBarProperties) {
	common.WriteFlags(w, v.DarkenScreen, v.PlayMusic, v.CreateWorldFog)
}
