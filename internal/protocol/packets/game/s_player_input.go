package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundPlayerInput struct {
	Forward  bool
	Backward bool
	Left     bool
	Right    bool
	Jump     bool
	Shift    bool
	Sprint   bool
}

func (*ServerboundPlayerInput) ID() int32 { return packetid.PlayServerboundPlayerInput }

func (*ServerboundPlayerInput) serverboundPacket() {}

func (p *ServerboundPlayerInput) Read(r *buf.Reader) {
	set := core.ReadFixedBitSet(r, 7)
	*p = ServerboundPlayerInput{
		Forward:  set.Index(0),
		Backward: set.Index(1),
		Left:     set.Index(2),
		Right:    set.Index(3),
		Jump:     set.Index(4),
		Shift:    set.Index(5),
		Sprint:   set.Index(6),
	}
}

func (p *ServerboundPlayerInput) Write(w *buf.Writer) {
	common.WriteFlags(w, p.Forward, p.Backward, p.Left, p.Right, p.Jump, p.Shift, p.Sprint)
}
