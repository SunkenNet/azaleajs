package game

import (
	"azaleajs/internal/buf"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
)

type ServerboundSetGameRule struct {
	Entries []GameRuleEntry
}

func (*ServerboundSetGameRule) ID() int32 { return packetid.PlayServerboundSetGameRule }

func (*ServerboundSetGameRule) serverboundPacket() {}

func (p *ServerboundSetGameRule) Read(r *buf.Reader) {
	p.Entries = buf.List(r, ReadGameRuleEntry)
}

func (p *ServerboundSetGameRule) Write(w *buf.Writer) {
	buf.WriteList(w, p.Entries, WriteGameRuleEntry)
}

type GameRuleEntry struct {
	Key   core.Identifier
	Value string
}

func ReadGameRuleEntry(r *buf.Reader) GameRuleEntry {
	return GameRuleEntry{
		Key:   core.ReadIdentifier(r),
		Value: r.Text(),
	}
}

func WriteGameRuleEntry(w *buf.Writer, v GameRuleEntry) {
	core.WriteIdentifier(w, v.Key)
	w.Text(v.Value)
}
