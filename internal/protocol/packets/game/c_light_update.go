package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundLightUpdate struct {
	X         int32
	Z         int32
	LightData ClientboundLightUpdatePacketData
}

func (*ClientboundLightUpdate) ID() int32 { return packetid.PlayClientboundLightUpdate }

func (*ClientboundLightUpdate) clientboundPacket() {}

func (p *ClientboundLightUpdate) Read(r *buf.Reader) {
	p.X = r.VarInt()
	p.Z = r.VarInt()
	p.LightData = ReadClientboundLightUpdatePacketData(r)
}

func (p *ClientboundLightUpdate) Write(w *buf.Writer) {
	w.VarInt(p.X)
	w.VarInt(p.Z)
	WriteClientboundLightUpdatePacketData(w, p.LightData)
}

type ClientboundLightUpdatePacketData struct {
	SkyYMask        common.BitSet
	BlockYMask      common.BitSet
	EmptySkyYMask   common.BitSet
	EmptyBlockYMask common.BitSet
	SkyUpdates      [][]uint8
	BlockUpdates    [][]uint8
}

func ReadClientboundLightUpdatePacketData(r *buf.Reader) ClientboundLightUpdatePacketData {
	return ClientboundLightUpdatePacketData{
		SkyYMask:        common.ReadBitSet(r),
		BlockYMask:      common.ReadBitSet(r),
		EmptySkyYMask:   common.ReadBitSet(r),
		EmptyBlockYMask: common.ReadBitSet(r),
		SkyUpdates:      buf.List(r, buf.ByteList),
		BlockUpdates:    buf.List(r, buf.ByteList),
	}
}

func WriteClientboundLightUpdatePacketData(w *buf.Writer, v ClientboundLightUpdatePacketData) {
	common.WriteBitSet(w, v.SkyYMask)
	common.WriteBitSet(w, v.BlockYMask)
	common.WriteBitSet(w, v.EmptySkyYMask)
	common.WriteBitSet(w, v.EmptyBlockYMask)
	buf.WriteList(w, v.SkyUpdates, (*buf.Writer).ByteArray)
	buf.WriteList(w, v.BlockUpdates, (*buf.Writer).ByteArray)
}
