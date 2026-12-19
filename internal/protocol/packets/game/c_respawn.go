package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundRespawn struct {
	Common     common.CommonPlayerSpawnInfo
	DataToKeep uint8
}

func (*ClientboundRespawn) ID() int32 { return packetid.PlayClientboundRespawn }

func (*ClientboundRespawn) clientboundPacket() {}

func (p *ClientboundRespawn) Read(r *buf.Reader) {
	p.Common = common.ReadCommonPlayerSpawnInfo(r)
	p.DataToKeep = r.U8()
}

func (p *ClientboundRespawn) Write(w *buf.Writer) {
	common.WriteCommonPlayerSpawnInfo(w, p.Common)
	w.U8(p.DataToKeep)
}
