package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundCustomReportDetails struct {
	Details []buf.Pair[string, string]
}

func (*ClientboundCustomReportDetails) ID() int32 {
	return packetid.ConfigurationClientboundCustomReportDetails
}

func (*ClientboundCustomReportDetails) clientboundPacket() {}

func (p *ClientboundCustomReportDetails) Read(r *buf.Reader) {
	p.Details = buf.Map(r, (*buf.Reader).Text, (*buf.Reader).Text)
}

func (p *ClientboundCustomReportDetails) Write(w *buf.Writer) {
	buf.WriteMap(w, p.Details, (*buf.Writer).Text, (*buf.Writer).Text)
}
