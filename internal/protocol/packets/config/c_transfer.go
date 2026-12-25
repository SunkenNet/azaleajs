package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundTransfer struct {
	Host string
	Port uint32
	// Properties are key and value pairs for the next handshake.
	Properties [][2]string
}

func (*ClientboundTransfer) ID() int32 { return packetid.ConfigurationClientboundTransfer }

func (*ClientboundTransfer) clientboundPacket() {}

func (p *ClientboundTransfer) Read(r *buf.Reader) {
	p.Host = r.Text()
	p.Port = r.VarU32()
	p.Properties = buf.List(r, func(r *buf.Reader) [2]string { return [2]string{r.Text(), r.Text()} })
}

func (p *ClientboundTransfer) Write(w *buf.Writer) {
	w.Text(p.Host)
	w.VarU32(p.Port)
	buf.WriteList(w, p.Properties, func(w *buf.Writer, v [2]string) { w.Text(v[0]); w.Text(v[1]) })
}
