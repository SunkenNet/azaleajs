package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/crypto"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChatCommandSigned struct {
	Command            string
	Timestamp          uint64
	Salt               uint64
	ArgumentSignatures []ArgumentSignature
	LastSeenMessages   LastSeenMessagesUpdate
}

func (*ServerboundChatCommandSigned) ID() int32 { return packetid.PlayServerboundChatCommandSigned }

func (*ServerboundChatCommandSigned) serverboundPacket() {}

func (p *ServerboundChatCommandSigned) Read(r *buf.Reader) {
	p.Command = r.Text()
	p.Timestamp = r.U64()
	p.Salt = r.U64()
	p.ArgumentSignatures = buf.List(r, ReadArgumentSignature)
	p.LastSeenMessages = ReadLastSeenMessagesUpdate(r)
}

func (p *ServerboundChatCommandSigned) Write(w *buf.Writer) {
	w.Text(p.Command)
	w.U64(p.Timestamp)
	w.U64(p.Salt)
	buf.WriteList(w, p.ArgumentSignatures, WriteArgumentSignature)
	WriteLastSeenMessagesUpdate(w, p.LastSeenMessages)
}

type ArgumentSignature struct {
	Name      string
	Signature crypto.MessageSignature
}

func ReadArgumentSignature(r *buf.Reader) ArgumentSignature {
	return ArgumentSignature{
		Name:      r.Text(),
		Signature: crypto.ReadMessageSignature(r),
	}
}

func WriteArgumentSignature(w *buf.Writer, v ArgumentSignature) {
	w.Text(v.Name)
	crypto.WriteMessageSignature(w, v.Signature)
}
