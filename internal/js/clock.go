package js

import (
	"container/heap"
	"math"
	"time"
)

// The clocks of a sprinted run (`run --sprint`): everything a script or the run's schedule times comes from one of
// these, so in a sprinted run it is virtual time, 50 ms a game tick, and behaviour per game tick is what it is in real
// time.
//
//   - ScriptClock: a runtime's Date.now(), performance.now() and timers. The wall clock until the run turns sprint
//     on, then the game ticks of the runtime's engine, carrying on from where the wall clock was (no jump).
//   - VirtualTimers: timers due on the script clock, fired in virtual order (due time, then the order they were set).
//   - RunClock: the run's schedule (joins, ramp steps, --duration, curve samples): the wall clock, or the furthest
//     engine's game ticks.
//
// What stays on the wall clock: measurements of the machine and the network, the join timeout and the stop grace,
// the MCP's run cap, the progress line, log lines' times.

// TickMillis is one game tick of virtual time.
const TickMillis = 50.0

func epochMillis() float64 {
	return float64(time.Now().UnixNano()) / 1e6
}

type takeover struct {
	millis      float64
	epochMillis float64
	ticks       uint64
}

// ScriptClock is a runtime's clock.
type ScriptClock struct {
	started     time.Time
	sprint      Sprint
	virtualFrom *takeover
}

func NewScriptClock(sprint Sprint) *ScriptClock {
	return &ScriptClock{started: time.Now(), sprint: sprint}
}

// SetVirtual makes the clock virtual from now on, carrying on from the wall clock's reading; or the wall clock again.
func (c *ScriptClock) SetVirtual(on bool) {
	if on == (c.virtualFrom != nil) {
		return
	}
	if !on {
		c.virtualFrom = nil
		return
	}
	c.virtualFrom = &takeover{
		millis: c.MachineMillis(),
		// whole milliseconds, as Date.now() is
		epochMillis: math.Floor(epochMillis()),
		ticks:       c.sprint.Ticks(),
	}
}

func (c *ScriptClock) IsVirtual() bool {
	return c.virtualFrom != nil
}

// MachineMillis are the milliseconds since the runtime started on the machine's clock (measurements).
func (c *ScriptClock) MachineMillis() float64 {
	return float64(time.Since(c.started).Nanoseconds()) / 1e6
}

func (c *ScriptClock) ticksSince(from *takeover) uint64 {
	return saturatingSub(c.sprint.Ticks(), from.ticks)
}

// Millis are the milliseconds since the runtime started on the script clock (performance.now()).
func (c *ScriptClock) Millis() float64 {
	if c.virtualFrom == nil {
		return c.MachineMillis()
	}
	return c.virtualFrom.millis + float64(c.ticksSince(c.virtualFrom))*TickMillis
}

// EpochMillis is the date on the script clock, in milliseconds since 1970 (Date.now()).
func (c *ScriptClock) EpochMillis() float64 {
	if c.virtualFrom == nil {
		return epochMillis()
	}
	return c.virtualFrom.epochMillis + float64(c.ticksSince(c.virtualFrom))*TickMillis
}

// TickReaching is the engine's tick count once the script clock reads millis.
func (c *ScriptClock) TickReaching(millis float64) uint64 {
	if c.virtualFrom == nil {
		return 0
	}
	return c.virtualFrom.ticks + uint64(math.Ceil(math.Max(millis-c.virtualFrom.millis, 0)/TickMillis))
}

// EngineTicks are the engine's game ticks.
func (c *ScriptClock) EngineTicks() uint64 {
	return c.sprint.Ticks()
}

func saturatingSub(a, b uint64) uint64 {
	if a < b {
		return 0
	}
	return a - b
}

type timerEntry struct {
	due uint64
	id  uint64
}

func (t timerEntry) before(other timerEntry) bool {
	if t.due != other.due {
		return t.due < other.due
	}
	return t.id < other.id
}

// timerHeap is a container/heap of timers, the earliest first.
type timerHeap[T interface{ before(T) bool }] []T

func (h timerHeap[T]) Len() int           { return len(h) }
func (h timerHeap[T]) Less(a, b int) bool { return h[a].before(h[b]) }
func (h timerHeap[T]) Swap(a, b int)      { h[a], h[b] = h[b], h[a] }
func (h *timerHeap[T]) Push(x any)        { *h = append(*h, x.(T)) }
func (h *timerHeap[T]) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

// VirtualTimers are timers on the virtual clock: due (in microseconds of the script clock) and id.
type VirtualTimers struct {
	heap timerHeap[timerEntry]
}

func (t *VirtualTimers) Push(dueMillis float64, id uint64) {
	heap.Push(&t.heap, timerEntry{due: uint64(math.Max(dueMillis, 0) * 1000), id: id})
}

// NextDue is the earliest due time, in milliseconds.
func (t *VirtualTimers) NextDue() (float64, bool) {
	if len(t.heap) == 0 {
		return 0, false
	}
	return float64(t.heap[0].due) / 1000, true
}

func (t *VirtualTimers) IsEmpty() bool {
	return len(t.heap) == 0
}

// TakeDue takes the ids due by nowMillis, in virtual order.
func (t *VirtualTimers) TakeDue(nowMillis float64) []uint64 {
	now := uint64(math.Max(nowMillis, 0) * 1000)
	var due []uint64
	for len(t.heap) > 0 && t.heap[0].due <= now {
		due = append(due, heap.Pop(&t.heap).(timerEntry).id)
	}
	return due
}

// RunClock is the run's clock.
type RunClock struct {
	started time.Time
	engines []Sprint
	from    uint64
	virtual bool
}

// WallRunClock is the wall clock, from now.
func WallRunClock() RunClock {
	return RunClock{started: time.Now()}
}

// SprintRunClock is the furthest of these engines' game ticks, from now.
func SprintRunClock(engines []Sprint) RunClock {
	return RunClock{started: time.Now(), engines: engines, from: furthest(engines), virtual: true}
}

func furthest(engines []Sprint) uint64 {
	var best uint64
	for _, sprint := range engines {
		best = max(best, sprint.Ticks())
	}
	return best
}

func (c RunClock) IsVirtual() bool {
	return c.virtual
}

// Elapsed is the run's time so far: virtual when sprinting.
func (c RunClock) Elapsed() time.Duration {
	if !c.virtual {
		return time.Since(c.started)
	}
	return time.Duration(saturatingSub(furthest(c.engines), c.from)*50) * time.Millisecond
}

// Ticks are the game ticks so far (sprinting), else 0.
func (c RunClock) Ticks() uint64 {
	if !c.virtual {
		return 0
	}
	return saturatingSub(furthest(c.engines), c.from)
}

func (c RunClock) WallElapsed() time.Duration {
	return time.Since(c.started)
}

// Poll is how long to sleep between two looks at the clock: in a sprinted run time moves fast, so look often.
func (c RunClock) Poll(wall time.Duration) time.Duration {
	if c.virtual {
		return min(wall, time.Millisecond)
	}
	return wall
}
