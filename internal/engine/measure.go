package engine

import (
	"math"
	"sync/atomic"
	"time"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
)

const PingEveryTicks uint64 = 100

var pingEvery atomic.Uint64

func init() {
	pingEvery.Store(PingEveryTicks)
}

func SetPingEverySeconds(seconds float64) {
	var ticks uint64
	if seconds > 0 {
		ticks = max(floatToU64(math.Round(seconds*20)), 1)
	}
	pingEvery.Store(ticks)
}

func PingEvery() uint64 {
	return pingEvery.Load()
}

func PingsOn(tick uint64, index uint32) bool {
	every := pingEvery.Load()
	return every > 0 && (tick+uint64(index))%every == 0
}

const (
	TickTime      = 50 * time.Millisecond
	TickDebtLimit = 500 * time.Millisecond
)

// Mirrors azalea's schedule loop clock: `last_tick` moves on a tick at a time, and jumps to now once it is more than
// ten ticks behind; the jump's ticks are the ones given up.
type TickDebt struct {
	due     time.Time
	running bool
}

func (d *TickDebt) Tick(now time.Time) uint64 {
	if !d.running {
		d.running = true
		d.due = now
		return 0
	}
	d.due = d.due.Add(TickTime)
	late := max(now.Sub(d.due), 0)
	if late > TickDebtLimit {
		d.due = now
		return uint64(late / TickTime)
	}
	return 0
}

func PingTime(s *Stats) uint64 {
	return uint64(time.Since(s.started).Nanoseconds())
}

type Measure struct {
	stats *Stats
	tick  uint64
	debt  TickDebt
}

func NewMeasure(s *Stats) *Measure {
	return &Measure{stats: s}
}

func (m *Measure) Tick(inGame int) uint64 {
	return m.tickAt(inGame, time.Now())
}

// A sprinting engine gives up no ticks (they are not on the clock), so the debt starts afresh once the clock is back.
func (m *Measure) tickAt(inGame int, now time.Time) uint64 {
	m.tick++
	if m.stats.Sprinting.Load() {
		m.debt = TickDebt{}
		return m.tick
	}
	if givenUp := m.debt.Tick(now) * uint64(max(inGame, 0)); givenUp > 0 {
		m.stats.TicksGivenUp.Add(givenUp)
	}
	return m.tick
}

func (s *Stats) RecordUpdateTime(d time.Duration) {
	micros := uint64(max(d, 0).Microseconds())
	s.UpdateTime.RecordMicros(micros)
	storeMax(&UpdateMaxUs, micros)
}

func (s *Stats) RecordTickTime(d time.Duration) {
	micros := uint64(max(d, 0).Microseconds())
	s.TickTime.RecordMicros(micros)
	storeMax(&TickMaxUs, micros)
}

func (s *Stats) CountPathFound(partial, empty bool, nodes uint64, searchTime time.Duration) {
	switch {
	case !partial:
		s.PathsFound.Add(1)
	case !empty:
		s.PathsPartial.Add(1)
	default:
		s.PathsNone.Add(1)
	}
	s.PathNodes.Add(nodes)
	s.PathTimes.Record(uint64(max(searchTime, 0).Milliseconds()))
	s.PlanNs.Add(uint64(max(searchTime, 0).Nanoseconds()))
}

func (s *Stats) CountPathRequests(stops, gotos int, searching bool) {
	stops, gotos = max(stops, 0), max(gotos, 0)
	s.PathRequests.Add(uint64(gotos))
	if searching {
		s.PathCancels.Add(uint64(stops + gotos))
	}
}

func IsPositionPacket(p game.ServerboundPacket) bool {
	switch p.(type) {
	case *game.ServerboundMovePlayerPos, *game.ServerboundMovePlayerPosRot, *game.ServerboundMovePlayerRot,
		*game.ServerboundMovePlayerStatusOnly:
		return true
	}
	return false
}

func IsBodyPacket(p game.ServerboundPacket) bool {
	switch p.(type) {
	case *game.ServerboundPlayerCommand, *game.ServerboundPlayerInput:
		return true
	}
	return IsPositionPacket(p)
}

func (s *Stats) CountSentPacket(p game.ServerboundPacket) {
	if IsPositionPacket(p) {
		s.PositionPackets.Add(1)
	}
	if IsBodyPacket(p) {
		s.Moves.Add(1)
	}
}

func StateName(state packetid.State) string {
	switch state {
	case packetid.Handshake:
		return "connecting"
	case packetid.Status:
		return "status"
	case packetid.Login:
		return "login"
	case packetid.Configuration:
		return "config"
	case packetid.Play:
		return "play"
	}
	return state.String()
}

func (s *Stats) CountReadError(bot string, stream bool, state packetid.State) {
	if !stream {
		s.DecodeSkipped.Add(1)
		return
	}
	s.RecordBadStream(bot, StateName(state))
}
