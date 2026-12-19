package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundRegistryData struct {
	RegistryID core.Identifier
	Entries    []RegistryDataEntry
}

func (*ClientboundRegistryData) ID() int32 { return packetid.ConfigurationClientboundRegistryData }

func (*ClientboundRegistryData) clientboundPacket() {}

func (p *ClientboundRegistryData) Read(r *buf.Reader) {
	p.RegistryID = core.ReadIdentifier(r)
	p.Entries = buf.List(r, ReadRegistryDataEntry)
}

func (p *ClientboundRegistryData) Write(w *buf.Writer) {
	core.WriteIdentifier(w, p.RegistryID)
	buf.WriteList(w, p.Entries, WriteRegistryDataEntry)
}

type RegistryDataEntry struct {
	Key   core.Identifier
	Value nbt.Tag
}

func ReadRegistryDataEntry(r *buf.Reader) RegistryDataEntry {
	return RegistryDataEntry{
		Key:   core.ReadIdentifier(r),
		Value: common.ReadNilable(r, nbt.ReadTag),
	}
}

func WriteRegistryDataEntry(w *buf.Writer, v RegistryDataEntry) {
	core.WriteIdentifier(w, v.Key)
	common.WriteNilable(w, v.Value, nbt.WriteTag)
}
