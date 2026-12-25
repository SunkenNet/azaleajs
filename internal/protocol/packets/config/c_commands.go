package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

// ClientboundCommands is the command tree before play, kept as its bytes.
type ClientboundCommands struct{ Data []byte }

func (*ClientboundCommands) ID() int32             { return packetid.ConfigurationClientboundCommands }
func (*ClientboundCommands) clientboundPacket()    {}
func (p *ClientboundCommands) Read(r *buf.Reader)  { p.Data = r.Rest() }
func (p *ClientboundCommands) Write(w *buf.Writer) { w.B = append(w.B, p.Data...) }
