package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ServerboundResourcePack struct {
	UUID   core.UUID
	Action ResourcePackAction
}

func (*ServerboundResourcePack) ID() int32 { return packetid.ConfigurationServerboundResourcePack }

func (*ServerboundResourcePack) serverboundPacket() {}

func (p *ServerboundResourcePack) Read(r *buf.Reader) {
	p.UUID = core.ReadUUID(r)
	p.Action = common.ReadEnum[ResourcePackAction](r, 7)
}

func (p *ServerboundResourcePack) Write(w *buf.Writer) {
	core.WriteUUID(w, p.UUID)
	w.VarU32(uint32(p.Action))
}

type ResourcePackAction int32

const (
	ResourcePackActionSuccessfullyLoaded ResourcePackAction = iota
	ResourcePackActionDeclined
	ResourcePackActionFailedDownload
	ResourcePackActionAccepted
	ResourcePackActionInvalidUrl
	ResourcePackActionFailedReload
	ResourcePackActionDiscarded
)
