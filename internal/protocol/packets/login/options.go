package login

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

// What a connection does from the client's answer on.
const (
	OptionEncryption  uint8 = 1
	OptionCompression uint8 = 2
)

type ClientboundApplyOptions struct{ Options uint8 }

func (*ClientboundApplyOptions) ID() int32             { return packetid.LoginClientboundApplyOptions }
func (*ClientboundApplyOptions) clientboundPacket()    {}
func (p *ClientboundApplyOptions) Read(r *buf.Reader)  { p.Options = r.U8() }
func (p *ClientboundApplyOptions) Write(w *buf.Writer) { w.U8(p.Options) }

type ServerboundOptionsApplied struct{}

func (*ServerboundOptionsApplied) ID() int32          { return packetid.LoginServerboundOptionsApplied }
func (*ServerboundOptionsApplied) serverboundPacket() {}
func (*ServerboundOptionsApplied) Read(*buf.Reader)   {}
func (*ServerboundOptionsApplied) Write(*buf.Writer)  {}
