package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundChatSessionUpdate struct {
	ChatSession RemoteChatSessionData
}

func (*ServerboundChatSessionUpdate) ID() int32 { return packetid.PlayServerboundChatSessionUpdate }

func (*ServerboundChatSessionUpdate) serverboundPacket() {}

func (p *ServerboundChatSessionUpdate) Read(r *buf.Reader) {
	p.ChatSession = ReadRemoteChatSessionData(r)
}

func (p *ServerboundChatSessionUpdate) Write(w *buf.Writer) {
	WriteRemoteChatSessionData(w, p.ChatSession)
}

type RemoteChatSessionData struct {
	SessionID        core.UUID
	ProfilePublicKey ProfilePublicKeyData
}

func ReadRemoteChatSessionData(r *buf.Reader) RemoteChatSessionData {
	return RemoteChatSessionData{
		SessionID:        core.ReadUUID(r),
		ProfilePublicKey: ReadProfilePublicKeyData(r),
	}
}

func WriteRemoteChatSessionData(w *buf.Writer, v RemoteChatSessionData) {
	core.WriteUUID(w, v.SessionID)
	WriteProfilePublicKeyData(w, v.ProfilePublicKey)
}

type ProfilePublicKeyData struct {
	ExpiresAt    uint64
	Key          []byte
	KeySignature []byte
}

func ReadProfilePublicKeyData(r *buf.Reader) ProfilePublicKeyData {
	return ProfilePublicKeyData{
		ExpiresAt:    r.U64(),
		Key:          r.ByteArray(),
		KeySignature: r.ByteArray(),
	}
}

func WriteProfilePublicKeyData(w *buf.Writer, v ProfilePublicKeyData) {
	w.U64(v.ExpiresAt)
	w.ByteArray(v.Key)
	w.ByteArray(v.KeySignature)
}
