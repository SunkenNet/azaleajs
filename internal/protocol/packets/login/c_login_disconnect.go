package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/protocol/packetid"
)

type ClientboundLoginDisconnect struct {
	Reason chat.FormattedText
}

func (*ClientboundLoginDisconnect) ID() int32 { return packetid.LoginClientboundLoginDisconnect }

func (*ClientboundLoginDisconnect) clientboundPacket() {}

// Read parses the reason, which login still sends as JSON text.
func (p *ClientboundLoginDisconnect) Read(r *buf.Reader) {
	text := r.Text()
	if r.Err() != nil {
		return
	}
	reason, err := chat.ParseJSON([]byte(text))
	if err != nil {
		r.Failf("Failed to deserialize disconnect JSON %q: %v", text, err)
		return
	}
	p.Reason = reason
}

func (p *ClientboundLoginDisconnect) Write(w *buf.Writer) {
	text, err := chat.MarshalJSON(p.Reason)
	if err != nil {
		w.Fail(err)
		return
	}
	w.Text(string(text))
}
