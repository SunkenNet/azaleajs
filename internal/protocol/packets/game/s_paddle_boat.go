package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundPaddleBoat struct {
	Left  bool
	Right bool
}

func (*ServerboundPaddleBoat) ID() int32 { return packetid.PlayServerboundPaddleBoat }

func (*ServerboundPaddleBoat) serverboundPacket() {}

func (p *ServerboundPaddleBoat) Read(r *buf.Reader) {
	p.Left = r.Bool()
	p.Right = r.Bool()
}

func (p *ServerboundPaddleBoat) Write(w *buf.Writer) {
	w.Bool(p.Left)
	w.Bool(p.Right)
}
