package game

import (
	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
)

type ClientboundPlayerInfoUpdate struct {
	Actions ActionEnumSet
	Entries []PlayerInfoEntry
}

func (*ClientboundPlayerInfoUpdate) ID() int32 { return packetid.PlayClientboundPlayerInfoUpdate }

func (*ClientboundPlayerInfoUpdate) clientboundPacket() {}

type PlayerInfoEntry struct {
	Profile     auth.GameProfile
	ChatSession *RemoteChatSessionData
	GameMode    core.GameMode
	Listed      bool
	Latency     int32
	DisplayName chat.FormattedText
	ListOrder   int32
	UpdateHat   bool
}

type ActionEnumSet struct {
	AddPlayer         bool
	InitializeChat    bool
	UpdateGameMode    bool
	UpdateListed      bool
	UpdateLatency     bool
	UpdateDisplayName bool
	UpdateListOrder   bool
	UpdateHat         bool
}

// Read reads the action set, then for each entry its profile id and the
// parts the actions name, in the order of the set's bits.
func (p *ClientboundPlayerInfoUpdate) Read(r *buf.Reader) {
	p.Actions = ReadActionEnumSet(r)
	count := r.VarU32()
	if r.Err() != nil {
		return
	}
	p.Entries = make([]PlayerInfoEntry, 0, buf.Prealloc(int(min(count, 1<<20))))
	for range count {
		var e PlayerInfoEntry
		e.Profile.UUID = core.ReadUUID(r)
		if p.Actions.AddPlayer {
			e.Profile.Name = r.Text()
			e.Profile.Properties = auth.ReadGameProfileProperties(r)
		}
		if p.Actions.InitializeChat {
			e.ChatSession = buf.Option(r, ReadRemoteChatSessionData)
		}
		if p.Actions.UpdateGameMode {
			e.GameMode = core.ReadGameMode(r)
		}
		if p.Actions.UpdateListed {
			e.Listed = r.Bool()
		}
		if p.Actions.UpdateLatency {
			e.Latency = r.VarInt()
		}
		if p.Actions.UpdateDisplayName {
			e.DisplayName = common.ReadNilable(r, chat.Read)
		}
		if p.Actions.UpdateListOrder {
			e.ListOrder = r.VarInt()
		}
		if p.Actions.UpdateHat {
			e.UpdateHat = r.Bool()
		}
		if r.Err() != nil {
			p.Entries = nil
			return
		}
		p.Entries = append(p.Entries, e)
	}
}

// Write writes the list order and hat parts too, which azalea leaves out,
// so that the packet re-encodes as the server sent it.
func (p *ClientboundPlayerInfoUpdate) Write(w *buf.Writer) {
	WriteActionEnumSet(w, p.Actions)
	w.VarU32(uint32(len(p.Entries)))
	for _, e := range p.Entries {
		core.WriteUUID(w, e.Profile.UUID)
		if p.Actions.AddPlayer {
			w.Text(e.Profile.Name)
			auth.WriteGameProfileProperties(w, e.Profile.Properties)
		}
		if p.Actions.InitializeChat {
			buf.WriteOption(w, e.ChatSession, WriteRemoteChatSessionData)
		}
		if p.Actions.UpdateGameMode {
			core.WriteGameMode(w, e.GameMode)
		}
		if p.Actions.UpdateListed {
			w.Bool(e.Listed)
		}
		if p.Actions.UpdateLatency {
			w.VarInt(e.Latency)
		}
		if p.Actions.UpdateDisplayName {
			common.WriteNilable(w, e.DisplayName, chat.Write)
		}
		if p.Actions.UpdateListOrder {
			w.VarInt(e.ListOrder)
		}
		if p.Actions.UpdateHat {
			w.Bool(e.UpdateHat)
		}
	}
}

// ReadActionEnumSet reads one byte of action bits. azalea sizes the set for
// seven bits, but a byte holds the eighth (update_hat) as well.
func ReadActionEnumSet(r *buf.Reader) ActionEnumSet {
	b := r.U8()
	return ActionEnumSet{
		AddPlayer:         b&(1<<0) != 0,
		InitializeChat:    b&(1<<1) != 0,
		UpdateGameMode:    b&(1<<2) != 0,
		UpdateListed:      b&(1<<3) != 0,
		UpdateLatency:     b&(1<<4) != 0,
		UpdateDisplayName: b&(1<<5) != 0,
		UpdateListOrder:   b&(1<<6) != 0,
		UpdateHat:         b&(1<<7) != 0,
	}
}

func WriteActionEnumSet(w *buf.Writer, s ActionEnumSet) {
	var b uint8
	for i, on := range []bool{s.AddPlayer, s.InitializeChat, s.UpdateGameMode, s.UpdateListed, s.UpdateLatency, s.UpdateDisplayName, s.UpdateListOrder, s.UpdateHat} {
		if on {
			b |= 1 << i
		}
	}
	w.U8(b)
}
