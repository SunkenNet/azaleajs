package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChat struct {
	Message          string
	Timestamp        uint64
	Salt             uint64
	Signature        *crypto.MessageSignature
	LastSeenMessages LastSeenMessagesUpdate
}

func (*ServerboundChat) ID() int32 { return packetid.PlayServerboundChat }

func (*ServerboundChat) serverboundPacket() {}

func (p *ServerboundChat) Read(r *buf.Reader) {
	p.Message = r.LimitedText(256)
	p.Timestamp = r.U64()
	p.Salt = r.U64()
	p.Signature = buf.Option(r, crypto.ReadMessageSignature)
	p.LastSeenMessages = ReadLastSeenMessagesUpdate(r)
}

func (p *ServerboundChat) Write(w *buf.Writer) {
	w.LimitedText(p.Message, 256)
	w.U64(p.Timestamp)
	w.U64(p.Salt)
	buf.WriteOption(w, p.Signature, crypto.WriteMessageSignature)
	WriteLastSeenMessagesUpdate(w, p.LastSeenMessages)
}

type LastSeenMessagesUpdate struct {
	Offset       uint32
	Acknowledged core.FixedBitSet
	Checksum     uint8
}

func ReadLastSeenMessagesUpdate(r *buf.Reader) LastSeenMessagesUpdate {
	return LastSeenMessagesUpdate{
		Offset:       r.VarU32(),
		Acknowledged: core.ReadFixedBitSet(r, 20),
		Checksum:     r.U8(),
	}
}

func WriteLastSeenMessagesUpdate(w *buf.Writer, v LastSeenMessagesUpdate) {
	w.VarU32(v.Offset)
	core.WriteFixedBitSet(w, v.Acknowledged)
	w.U8(v.Checksum)
}
