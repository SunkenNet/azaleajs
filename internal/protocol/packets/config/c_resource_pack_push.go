package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundResourcePackPush struct {
	UUID     core.UUID
	URL      string
	Hash     string
	Required bool
	Prompt   chat.FormattedText
}

func (*ClientboundResourcePackPush) ID() int32 {
	return packetid.ConfigurationClientboundResourcePackPush
}

func (*ClientboundResourcePackPush) clientboundPacket() {}

func (p *ClientboundResourcePackPush) Read(r *buf.Reader) {
	p.UUID = core.ReadUUID(r)
	p.URL = r.Text()
	p.Hash = r.Text()
	p.Required = r.Bool()
	p.Prompt = common.ReadNilable(r, chat.Read)
}

func (p *ClientboundResourcePackPush) Write(w *buf.Writer) {
	core.WriteUUID(w, p.UUID)
	w.Text(p.URL)
	w.Text(p.Hash)
	w.Bool(p.Required)
	common.WriteNilable(w, p.Prompt, chat.Write)
}
