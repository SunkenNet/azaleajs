package config

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSelectKnownPacks struct {
	KnownPacks []KnownPack
}

func (*ServerboundSelectKnownPacks) ID() int32 {
	return packetid.ConfigurationServerboundSelectKnownPacks
}

func (*ServerboundSelectKnownPacks) serverboundPacket() {}

func (p *ServerboundSelectKnownPacks) Read(r *buf.Reader) {
	p.KnownPacks = buf.List(r, ReadKnownPack)
}

func (p *ServerboundSelectKnownPacks) Write(w *buf.Writer) {
	buf.WriteList(w, p.KnownPacks, WriteKnownPack)
}

type KnownPack struct {
	Namespace string
	ID        string
	Version   string
}

func ReadKnownPack(r *buf.Reader) KnownPack {
	return KnownPack{
		Namespace: r.Text(),
		ID:        r.Text(),
		Version:   r.Text(),
	}
}

func WriteKnownPack(w *buf.Writer, v KnownPack) {
	w.Text(v.Namespace)
	w.Text(v.ID)
	w.Text(v.Version)
}
