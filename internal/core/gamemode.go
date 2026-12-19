package core

import "azaleajs/internal/buf"

type GameMode uint8

const (
	Survival GameMode = iota
	Creative
	Adventure
	Spectator
)

var gameModeNames = [4]string{"survival", "creative", "adventure", "spectator"}

func (m GameMode) ID() uint8 { return uint8(m) }

// Name is the internal name, such as "survival".
func (m GameMode) Name() string {
	return enumName(gameModeNames[:], "GameMode", m)
}

func (m GameMode) String() string { return m.Name() }

// ShortNameKey is the translation key of the short name, like "Survival".
func (m GameMode) ShortNameKey() string { return "selectWorld.gameMode." + m.Name() }

// LongNameKey is the translation key of the long name, like "Survival Mode".
func (m GameMode) LongNameKey() string { return "gameMode." + m.Name() }

// IsBlockPlacingRestricted reports whether the mode cannot interact with
// blocks: adventure and spectator.
func (m GameMode) IsBlockPlacingRestricted() bool { return m == Adventure || m == Spectator }

func GameModeFromID(id uint8) (GameMode, bool) {
	if id > uint8(Spectator) {
		return 0, false
	}
	return GameMode(id), true
}

// ReadGameMode reads a VarInt and, as azalea does, takes an unknown id as
// survival.
func ReadGameMode(r *buf.Reader) GameMode {
	id := r.VarU32()
	if id > 255 {
		return Survival
	}
	m, ok := GameModeFromID(uint8(id))
	if !ok {
		return Survival
	}
	return m
}

// WriteGameMode writes a single byte, which is the same as the VarInt for
// every game mode.
func WriteGameMode(w *buf.Writer, m GameMode) { w.U8(m.ID()) }

// OptionalGameMode is a game mode or none, a byte of -1 on the wire.
type OptionalGameMode struct {
	Mode  GameMode
	Valid bool
}

func SomeGameMode(m GameMode) OptionalGameMode { return OptionalGameMode{Mode: m, Valid: true} }

func (m OptionalGameMode) ID() int8 {
	if !m.Valid {
		return -1
	}
	return int8(m.Mode)
}

func OptionalGameModeFromID(id int8) (OptionalGameMode, bool) {
	if id == -1 {
		return OptionalGameMode{}, true
	}
	m, ok := GameModeFromID(uint8(id))
	return OptionalGameMode{Mode: m, Valid: ok}, ok
}

func ReadOptionalGameMode(r *buf.Reader) OptionalGameMode {
	id := r.I8()
	m, ok := OptionalGameModeFromID(id)
	if !ok {
		r.Failf("unexpected enum variant %d", id)
	}
	return m
}

func WriteOptionalGameMode(w *buf.Writer, m OptionalGameMode) { w.I8(m.ID()) }
