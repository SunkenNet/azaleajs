package client

import (
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/protocol/packets/login"
)

// Event is something that happened to a client: azalea's Event enum plus
// the client events azaleajs's engine observes. It is one of the *Event
// types in this file.
type Event interface{ isEvent() }

// InitEvent is the first event, sent when the client starts.
type InitEvent struct{}

// LoginEvent is the login packet arriving: the client is in a world.
type LoginEvent struct{}

// SpawnEvent is the client's chunk loading for the first time since login.
type SpawnEvent struct{}

type ChatEvent struct{ Packet ChatPacket }

// TickEvent is a game tick while the client is in a world.
type TickEvent struct{}

// PacketEvent is a play-state packet as it arrived: ID and Payload always,
// Packet when it decoded.
type PacketEvent struct {
	ID      int32
	Payload []byte
	Packet  game.ClientboundPacket
}

type AddPlayerEvent struct{ Info PlayerInfo }

type UpdatePlayerEvent struct{ Info PlayerInfo }

type RemovePlayerEvent struct{ Info PlayerInfo }

// DeathEvent is the client dying: health set to 0 (Packet nil) or a
// player_combat_kill packet.
type DeathEvent struct {
	Packet *game.ClientboundPlayerCombatKill
}

type KeepAliveEvent struct{ ID uint64 }

// DisconnectEvent is the client leaving the server; Reason is nil when the
// connection ended without one or the client disconnected itself.
type DisconnectEvent struct{ Reason chat.FormattedText }

// ConnectionFailedEvent is the connection failing before login started.
type ConnectionFailedEvent struct{ Err error }

type ReceiveChunkEvent struct{ Pos core.ChunkPos }

// PacketReadErrorEvent is patch 0004's event: a packet that failed to
// decode and was skipped (Stream false), or a stream error that ended the
// connection (Stream true).
type PacketReadErrorEvent struct {
	State  packetid.State
	Stream bool
	ID     int32
	Err    error
}

// ReceiveHelloEvent is the server starting the key exchange.
type ReceiveHelloEvent struct {
	Packet  login.ClientboundKey
	Account *Account
}

// LoginPacketEvent is a login-state packet as handled.
type LoginPacketEvent struct{ Packet login.ClientboundPacket }

// StateEvent is the connection switching protocol state.
type StateEvent struct{ State packetid.State }

// ResourcePackEvent is the server pushing a resource pack, in the
// configuration or play state.
type ResourcePackEvent struct {
	UUID     core.UUID
	URL      string
	Hash     string
	Required bool
	Prompt   chat.FormattedText
}

// SentPacketEvent is a packet the client sent, in the state it was sent in.
// It is only produced when Options.EmitSent is set.
type SentPacketEvent struct {
	State  packetid.State
	Packet common.Packet
}

func (InitEvent) isEvent()             {}
func (LoginEvent) isEvent()            {}
func (SpawnEvent) isEvent()            {}
func (ChatEvent) isEvent()             {}
func (TickEvent) isEvent()             {}
func (PacketEvent) isEvent()           {}
func (AddPlayerEvent) isEvent()        {}
func (UpdatePlayerEvent) isEvent()     {}
func (RemovePlayerEvent) isEvent()     {}
func (DeathEvent) isEvent()            {}
func (KeepAliveEvent) isEvent()        {}
func (DisconnectEvent) isEvent()       {}
func (ConnectionFailedEvent) isEvent() {}
func (ReceiveChunkEvent) isEvent()     {}
func (PacketReadErrorEvent) isEvent()  {}
func (ReceiveHelloEvent) isEvent()     {}
func (LoginPacketEvent) isEvent()      {}
func (StateEvent) isEvent()            {}
func (ResourcePackEvent) isEvent()     {}
func (SentPacketEvent) isEvent()       {}
