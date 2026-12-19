package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundDebugSample struct {
	Sample          []uint64
	DebugSampleType RemoteDebugSampleType
}

func (*ClientboundDebugSample) ID() int32 { return packetid.PlayClientboundDebugSample }

func (*ClientboundDebugSample) clientboundPacket() {}

func (p *ClientboundDebugSample) Read(r *buf.Reader) {
	p.Sample = buf.List(r, (*buf.Reader).U64)
	p.DebugSampleType = common.ReadEnum[RemoteDebugSampleType](r, 1)
}

func (p *ClientboundDebugSample) Write(w *buf.Writer) {
	buf.WriteList(w, p.Sample, (*buf.Writer).U64)
	w.VarU32(uint32(p.DebugSampleType))
}

type RemoteDebugSampleType int32

const (
	RemoteDebugSampleTypeTickTime RemoteDebugSampleType = iota
)
