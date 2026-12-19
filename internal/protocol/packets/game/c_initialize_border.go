package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundInitializeBorder struct {
	NewCenterX         float64
	NewCenterZ         float64
	OldSize            float64
	NewSize            float64
	LerpTime           uint64
	NewAbsoluteMaxSize uint32
	WarningBlocks      uint32
	WarningTime        uint32
}

func (*ClientboundInitializeBorder) ID() int32 { return packetid.PlayClientboundInitializeBorder }

func (*ClientboundInitializeBorder) clientboundPacket() {}

func (p *ClientboundInitializeBorder) Read(r *buf.Reader) {
	p.NewCenterX = r.F64()
	p.NewCenterZ = r.F64()
	p.OldSize = r.F64()
	p.NewSize = r.F64()
	p.LerpTime = r.VarU64()
	p.NewAbsoluteMaxSize = r.VarU32()
	p.WarningBlocks = r.VarU32()
	p.WarningTime = r.VarU32()
}

func (p *ClientboundInitializeBorder) Write(w *buf.Writer) {
	w.F64(p.NewCenterX)
	w.F64(p.NewCenterZ)
	w.F64(p.OldSize)
	w.F64(p.NewSize)
	w.VarU64(p.LerpTime)
	w.VarU32(p.NewAbsoluteMaxSize)
	w.VarU32(p.WarningBlocks)
	w.VarU32(p.WarningTime)
}
