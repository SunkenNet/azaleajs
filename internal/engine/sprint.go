package engine

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/core"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
)

// The lockstep protocol (a server's `ticksync` plugin): a bot in the game opts in with a serverbound custom payload on
// HelloChannel (a VarInt, the version), again every HelloEvery until it is answered; the server ends each of its ticks
// with a payload on TickChannel to every bot that opted in (the tick, a long, and flags, a byte); it runs its next tick
// once every such bot answered with its ClientTickEnd, or once one was waited for as long as the server allows.
const (
	HelloChannel          = "ticksync:lockstep"
	TickChannel           = "ticksync:tick"
	LockstepVersion uint8 = 1
	// FlagEnd on a marker: lockstep is over (the server's plugin was turned off).
	FlagEnd uint8 = 1
)

const (
	HelloEvery = time.Second
	// HelloWait is how long a bot waits for its first marker before the run fails: the server does not lockstep.
	HelloWait = 5 * time.Second
	// MarkerWait is the longest an engine waits for a marker before it ticks anyway.
	MarkerWait = 5 * time.Second
	// ScriptWait is the longest an engine waits for its runtimes to catch up with the last tick.
	ScriptWait = time.Second
	// spin is how long a waiting engine spins after the last progress before it sleeps a millisecond between looks.
	spin = 2 * time.Millisecond

	updateDurationTarget   = time.Second / 60
	gameTickDurationTarget = time.Second / 20
)

// ScriptIdle is a runtime's "caught up through tick n" while it sleeps with nothing due: any tick.
const ScriptIdle uint64 = math.MaxUint64

// Sprint is one engine's sprint mode (`run --sprint`): on or off, its game ticks while on, and what held it back.
type Sprint struct {
	on             atomic.Bool
	ticks          atomic.Uint64
	lockstepTicks  atomic.Uint64
	markerWaitNs   atomic.Uint64
	scriptWaitNs   atomic.Uint64
	pathWaitNs     atomic.Uint64
	markerTimeouts atomic.Uint64
	scriptTimeouts atomic.Uint64
	endedByServer  atomic.Uint64
	lockstepped    atomic.Uint64

	mu      sync.Mutex
	scripts []*atomic.Uint64
	refused *string
	since   time.Time
}

// SetOn turns sprint on (the tick count starts again from 0) or off. Set before the bots join.
func (s *Sprint) SetOn(on bool) {
	if on && !s.on.Load() {
		s.ticks.Store(0)
		s.mu.Lock()
		s.since = time.Now()
		s.refused = nil
		s.mu.Unlock()
	}
	s.on.Store(on)
}

func (s *Sprint) IsOn() bool { return s.on.Load() }

// Ticks are the game ticks since sprint went on.
func (s *Sprint) Ticks() uint64 { return s.ticks.Load() }

// AddTickForTest is one game tick, as the runner counts it.
func (s *Sprint) AddTickForTest() { s.ticks.Add(1) }

// RegisterScript is a runtime that puts its bots on this engine: it stores the last tick it has handled everything
// for, ScriptIdle while it sleeps with nothing due.
func (s *Sprint) RegisterScript() *atomic.Uint64 {
	caughtUp := &atomic.Uint64{}
	caughtUp.Store(ScriptIdle)
	s.mu.Lock()
	s.scripts = append(s.scripts, caughtUp)
	s.mu.Unlock()
	return caughtUp
}

func (s *Sprint) scriptsCaughtUp(tick uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, caughtUp := range s.scripts {
		if caughtUp.Load() < tick {
			return false
		}
	}
	return true
}

// Refused is why this engine's bots cannot sprint, once a bot waited HelloWait for a marker.
func (s *Sprint) Refused() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused == nil {
		return "", false
	}
	return *s.refused, true
}

func (s *Sprint) refuse(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused == nil {
		s.refused = &reason
	}
}

func (s *Sprint) Lockstepped() uint64 { return s.lockstepped.Load() }

func (s *Sprint) EndedByServer() uint64 { return s.endedByServer.Load() }

// Report is the report's line for this engine: its ticks, and where its time between ticks went.
func (s *Sprint) Report() jsonv.Value {
	lockstep := s.lockstepTicks.Load()
	perTick := func(ns *atomic.Uint64) jsonv.Value {
		if lockstep == 0 {
			return jsonv.Float(0)
		}
		return jsonv.Float(math.Round(float64(ns.Load())/float64(lockstep)/1e4) / 100)
	}
	return jsonv.Obj(
		"ticks", jsonv.Uint(s.Ticks()),
		"lockstepTicks", jsonv.Uint(lockstep),
		"markerWaitMillis", perTick(&s.markerWaitNs),
		"scriptWaitMillis", perTick(&s.scriptWaitNs),
		"pathWaitMillis", perTick(&s.pathWaitNs),
		"markerTimeouts", jsonv.Uint(s.markerTimeouts.Load()),
		"scriptTimeouts", jsonv.Uint(s.scriptTimeouts.Load()),
		"endedByServer", jsonv.Uint(s.EndedByServer()),
	)
}

// Lockstep is a bot's part in the lockstep (sprint on, in the game).
type Lockstep struct {
	helloFirst time.Time
	helloLast  time.Time
	// Markers received, and those not ticked for yet.
	Markers uint64
	Pending uint32
	// Ended: the server ended lockstep for it.
	Ended   bool
	refused bool
}

// Active is in lockstep: answered, and not ended.
func (l *Lockstep) Active() bool { return l.Markers > 0 && !l.Ended }

// HelloPacket is the hello: HelloChannel with the protocol version (a VarInt).
func HelloPacket() *game.ServerboundCustomPayload {
	return &game.ServerboundCustomPayload{Identifier: core.NewIdentifier(HelloChannel), Data: []byte{LockstepVersion}}
}

// ReadMarker is what a TickChannel payload says: the server's tick and its flags; false when it is not one.
func ReadMarker(packet game.ClientboundPacket) (int64, uint8, bool) {
	payload, ok := packet.(*game.ClientboundCustomPayload)
	if !ok {
		return 0, 0, false
	}
	if payload.Identifier.Namespace() != "ticksync" || payload.Identifier.Path() != "tick" {
		return 0, 0, false
	}
	if len(payload.Data) < 8 {
		return 0, 0, false
	}
	tick := int64(binary.BigEndian.Uint64(payload.Data[:8]))
	var flags uint8
	if len(payload.Data) > 8 {
		flags = payload.Data[8]
	}
	return tick, flags, true
}

// countMarker counts one marker for a bot.
func (s *Sprint) countMarker(lockstep *Lockstep, flags uint8) {
	if flags&FlagEnd != 0 {
		if !lockstep.Ended {
			lockstep.Ended = true
			s.endedByServer.Add(1)
		}
		return
	}
	lockstep.Markers++
	lockstep.Pending++
}

// sayHello is one look at a bot in the game: a hello when it has none yet, again every HelloEvery until a marker
// comes, and past HelloWait the record that the server does not lockstep. It reports whether to send a hello.
func (s *Sprint) sayHello(lockstep **Lockstep, name string, now time.Time) bool {
	if *lockstep == nil {
		*lockstep = &Lockstep{helloFirst: now, helloLast: now}
		return true
	}
	l := *lockstep
	if l.Markers != 0 || l.Ended {
		return false
	}
	if now.Sub(l.helloFirst) >= HelloWait && !l.refused {
		l.refused = true
		if name == "" {
			name = "a bot"
		}
		s.refuse(fmt.Sprintf("%s got no lockstep marker within %d s of saying hello on %s: enable the ticksync lockstep plugin on the server or run without --sprint", name, int(HelloWait.Seconds()), HelloChannel))
		return false
	}
	if now.Sub(l.helloLast) >= HelloEvery && !l.refused {
		l.helloLast = now
		return true
	}
	return false
}

// Markers is what the gate saw: bots in lockstep, and whether each of them has a marker to tick for.
type Markers struct {
	Lockstepped int
	Ready       bool
}

// Decision is what an engine in sprint does next.
type Decision int

const (
	// DecisionClock: no bot in lockstep, azalea's clock.
	DecisionClock Decision = iota
	DecisionTick
	// A wait ran out: the marker's, or the runtimes'.
	DecisionTickMarkerTimeout
	DecisionTickScriptTimeout
	// DecisionWait: run Update again and look once more.
	DecisionWait
)

// Gate is the sprint gate, kept between looks: when the last tick ran, when the markers for the next were all in,
// and when the runtimes had caught up.
type Gate struct {
	sinceTick *time.Time
	markersAt *time.Time
	scriptsAt *time.Time
}

// Waited is where a tick's wait went.
type Waited struct {
	Markers, Scripts, Paths time.Duration
}

func orInsert(slot **time.Time, now time.Time) time.Time {
	if *slot == nil {
		*slot = &now
	}
	return **slot
}

// Decide is the next step at now. A path search under way gets the wall time real time would give it: the tick waits
// for it, up to 50 ms from the last.
func (g *Gate) Decide(now time.Time, markers Markers, scriptsReady, searching bool) Decision {
	if markers.Lockstepped == 0 {
		*g = Gate{}
		return DecisionClock
	}
	since := orInsert(&g.sinceTick, now)
	if !markers.Ready {
		if now.Sub(since) >= MarkerWait {
			return DecisionTickMarkerTimeout
		}
		return DecisionWait
	}
	markersAt := orInsert(&g.markersAt, now)
	if !scriptsReady {
		if now.Sub(markersAt) >= ScriptWait {
			return DecisionTickScriptTimeout
		}
		return DecisionWait
	}
	orInsert(&g.scriptsAt, now)
	if searching && now.Sub(since) < gameTickDurationTarget {
		return DecisionWait
	}
	return DecisionTick
}

// Ticked records a tick at now and says where its wait went (nothing when it ran on the clock).
func (g *Gate) Ticked(now time.Time) Waited {
	since := g.sinceTick
	g.sinceTick = &now
	markersAt := g.markersAt
	scriptsAt := g.scriptsAt
	g.markersAt = nil
	g.scriptsAt = nil
	if since == nil {
		return Waited{}
	}
	markers := now
	if markersAt != nil {
		markers = *markersAt
	}
	scripts := now
	if scriptsAt != nil {
		scripts = *scriptsAt
	}
	if scripts.Before(markers) {
		scripts = markers
	}
	return Waited{
		Markers: nonNegative(markers.Sub(*since)),
		Scripts: nonNegative(scripts.Sub(markers)),
		Paths:   nonNegative(now.Sub(scripts)),
	}
}

func nonNegative(d time.Duration) time.Duration { return max(d, 0) }

// Waiting is how long the gate has been waiting since the last progress.
func (g *Gate) Waiting(now time.Time) time.Duration {
	for _, at := range []*time.Time{g.scriptsAt, g.markersAt, g.sinceTick} {
		if at != nil {
			return nonNegative(now.Sub(*at))
		}
	}
	return 0
}
