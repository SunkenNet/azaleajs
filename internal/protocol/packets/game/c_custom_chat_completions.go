package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundCustomChatCompletions struct {
	Action  CustomChatCompletionsAction
	Entries []string
}

func (*ClientboundCustomChatCompletions) ID() int32 {
	return packetid.PlayClientboundCustomChatCompletions
}

func (*ClientboundCustomChatCompletions) clientboundPacket() {}

func (p *ClientboundCustomChatCompletions) Read(r *buf.Reader) {
	p.Action = common.ReadEnum[CustomChatCompletionsAction](r, 3)
	p.Entries = buf.List(r, (*buf.Reader).Text)
}

func (p *ClientboundCustomChatCompletions) Write(w *buf.Writer) {
	w.VarU32(uint32(p.Action))
	buf.WriteList(w, p.Entries, (*buf.Writer).Text)
}

type CustomChatCompletionsAction int32

const (
	CustomChatCompletionsActionAdd CustomChatCompletionsAction = iota
	CustomChatCompletionsActionRemove
	CustomChatCompletionsActionSet
)
