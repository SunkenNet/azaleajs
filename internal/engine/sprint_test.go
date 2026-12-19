package engine

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/core"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
)

func seen(lockstepped int, ready bool) Markers {
	return Markers{Lockstepped: lockstepped, Ready: ready}
}

// With nobody in lockstep the engine keeps azalea's clock.
func TestNoBotInLockstepIsTheClock(t *testing.T) {
	var gate Gate
	if got := gate.Decide(time.Now(), seen(0, true), false, false); got != DecisionClock {
		t.Fatalf("got %v", got)
	}
}

// The tick waits for every bot's marker, then for the runtimes; each wait ends at its limit.
func TestTheGateWaitsForTheMarkersThenTheScripts(t *testing.T) {
	start := time.Now()
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	var gate Gate
	check := func(got, want Decision, what string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got %v, want %v", what, got, want)
		}
	}
	check(gate.Decide(start, seen(3, false), true, false), DecisionWait, "a bot has no marker yet")
	check(gate.Decide(start.Add(ms(4)), seen(3, true), false, false), DecisionWait, "the runtimes are behind")
	check(gate.Decide(start.Add(ms(6)), seen(3, true), true, false), DecisionTick, "tick")
	if waited := gate.Ticked(start.Add(ms(6))); waited != (Waited{Markers: ms(4), Scripts: ms(2)}) {
		t.Fatalf("waited %+v", waited)
	}
	check(gate.Decide(start.Add(ms(7)), seen(3, false), true, false), DecisionWait, "the server never answers")
	late := start.Add(ms(6)).Add(MarkerWait)
	check(gate.Decide(late, seen(3, false), true, false), DecisionTickMarkerTimeout, "marker timeout")
	gate.Ticked(late)
	check(gate.Decide(late.Add(ms(1)), seen(3, true), false, false), DecisionWait, "runtimes behind")
	check(gate.Decide(late.Add(ms(1)).Add(ScriptWait), seen(3, true), false, false), DecisionTickScriptTimeout, "script timeout")
}

// A path search under way gets what real time gives it: the tick waits for it, up to 50 ms from the last tick.
func TestAPathSearchGetsRealTimesTick(t *testing.T) {
	start := time.Now()
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	var gate Gate
	gate.Decide(start, seen(1, false), true, false)
	if got := gate.Decide(start.Add(ms(2)), seen(1, true), true, true); got != DecisionWait {
		t.Fatalf("searching: %v", got)
	}
	if got := gate.Decide(start.Add(ms(20)), seen(1, true), true, false); got != DecisionTick {
		t.Fatalf("the search ended: %v", got)
	}
	if waited := gate.Ticked(start.Add(ms(20))); waited != (Waited{Markers: ms(2), Paths: ms(18)}) {
		t.Fatalf("waited %+v", waited)
	}
	next := start.Add(ms(20))
	gate.Decide(next, seen(1, true), true, true)
	if got := gate.Decide(next.Add(ms(49)), seen(1, true), true, true); got != DecisionWait {
		t.Fatalf("49 ms: %v", got)
	}
	if got := gate.Decide(next.Add(ms(50)), seen(1, true), true, true); got != DecisionTick {
		t.Fatalf("a tick's worth of wall time: %v", got)
	}
}

func markerPayload(channel string, data []byte) *game.ClientboundCustomPayload {
	return &game.ClientboundCustomPayload{Identifier: core.NewIdentifier(channel), Data: data}
}

// A marker is TickChannel with a long and a byte; anything else is not one.
func TestMarkersAreReadFromTheirChannel(t *testing.T) {
	data := binary.BigEndian.AppendUint64(nil, 1234)
	data = append(data, 0)
	if tick, flags, ok := ReadMarker(markerPayload(TickChannel, data)); !ok || tick != 1234 || flags != 0 {
		t.Fatalf("got %d %d %v", tick, flags, ok)
	}
	data[8] = FlagEnd
	if tick, flags, ok := ReadMarker(markerPayload(TickChannel, data)); !ok || tick != 1234 || flags != FlagEnd {
		t.Fatalf("got %d %d %v", tick, flags, ok)
	}
	if _, _, ok := ReadMarker(markerPayload("minecraft:brand", []byte("vanilla"))); ok {
		t.Fatal("brand is no marker")
	}
	if _, _, ok := ReadMarker(markerPayload(TickChannel, []byte{1, 2})); ok {
		t.Fatal("too short")
	}
	hello := HelloPacket()
	if hello.Identifier.String() != HelloChannel || string(hello.Data) != string([]byte{LockstepVersion}) {
		t.Fatalf("hello %v %v", hello.Identifier, hello.Data)
	}
}

// The runtimes' caught-up ticks gate the engine; one that sleeps with nothing due holds nothing back.
func TestRuntimesGateTheTicks(t *testing.T) {
	var sprint Sprint
	if !sprint.scriptsCaughtUp(10) {
		t.Fatal("no runtime")
	}
	first := sprint.RegisterScript()
	second := sprint.RegisterScript()
	if !sprint.scriptsCaughtUp(10) {
		t.Fatal("both idle")
	}
	first.Store(9)
	if sprint.scriptsCaughtUp(10) {
		t.Fatal("first is behind")
	}
	first.Store(10)
	second.Store(12)
	if !sprint.scriptsCaughtUp(10) {
		t.Fatal("both caught up")
	}
	sprint.SetOn(true)
	if sprint.Ticks() != 0 || !sprint.IsOn() {
		t.Fatal("on, from 0")
	}
}

func TestSprintReportShape(t *testing.T) {
	var sprint Sprint
	want := `{"ticks":0,"lockstepTicks":0,"markerWaitMillis":0.0,"scriptWaitMillis":0.0,"pathWaitMillis":0.0,"markerTimeouts":0,"scriptTimeouts":0,"endedByServer":0}`
	if got := jsonv.Marshal(sprint.Report()); got != want {
		t.Fatalf("got %s", got)
	}
	sprint.lockstepTicks.Store(4)
	sprint.markerWaitNs.Store(10_123_456)
	if got := jsonv.Marshal(jsonv.Get(sprint.Report(), "markerWaitMillis")); got != "2.53" {
		t.Fatalf("per tick %s", got)
	}
}

func sendMarker(t *testing.T, bot *SimulatedBot, tick int64, flags uint8) {
	t.Helper()
	data := binary.BigEndian.AppendUint64(nil, uint64(tick))
	data = append(data, flags)
	if err := bot.Receive(markerPayload(TickChannel, data)); err != nil {
		t.Fatal(err)
	}
}

func isHello(packet game.ServerboundPacket) bool {
	payload, ok := packet.(*game.ServerboundCustomPayload)
	return ok && payload.Identifier.String() == HelloChannel
}

func waitFor(t *testing.T, what string, timeout time.Duration, done func() bool) {
	t.Helper()
	until := time.Now().Add(timeout)
	for !done() {
		if time.Now().After(until) {
			t.Fatalf("%s: not within %v", what, timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Two bots on one engine: each says hello; once in lockstep the engine ticks only when both have a marker, one tick
// per marker, and a marker that ends lockstep puts it back on the clock.
func TestAnEngineTicksOnceEveryBotHasAMarker(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	e.EngineSprint().SetOn(true)
	a, _ := joinSim(t, e, "sim_lock_a", 0, 0)
	b, _ := joinSim(t, e, "sim_lock_b", 0, 0)
	if _, ok := a.WaitSent(3*time.Second, isHello); !ok {
		t.Fatal("a said no hello")
	}
	if _, ok := b.WaitSent(3*time.Second, isHello); !ok {
		t.Fatal("b said no hello")
	}
	sprint := e.EngineSprint()

	countTickEnds(a)
	time.Sleep(300 * time.Millisecond)
	if n := countTickEnds(a); n < 3 {
		t.Fatalf("the clock ticks while nobody is in lockstep: %d", n)
	}

	sendMarker(t, a, 1, 0)
	sendMarker(t, b, 1, 0)
	waitFor(t, "both in lockstep", 3*time.Second, func() bool { return sprint.Lockstepped() == 2 })
	time.Sleep(100 * time.Millisecond)
	countTickEnds(a)
	countTickEnds(b)
	ticks := sprint.Ticks()
	time.Sleep(300 * time.Millisecond)
	if n, now := countTickEnds(a), sprint.Ticks(); n != 0 || now != ticks {
		t.Fatalf("no marker, no tick: %d tick ends, ticks %d (was %d)", n, now, ticks)
	}

	sendMarker(t, a, 2, 0)
	time.Sleep(300 * time.Millisecond)
	if n := countTickEnds(a); n != 0 {
		t.Fatalf("b has no marker yet: %d", n)
	}
	sendMarker(t, b, 2, 0)
	waitFor(t, "the tick for marker 2", 2*time.Second, func() bool { return sprint.Ticks() == ticks+1 })
	time.Sleep(100 * time.Millisecond)
	if na, nb := countTickEnds(a), countTickEnds(b); na != 1 || nb != 1 {
		t.Fatalf("one answer each: %d %d", na, nb)
	}

	for tick := int64(3); tick <= 5; tick++ {
		sendMarker(t, a, tick, 0)
		sendMarker(t, b, tick, 0)
	}
	waitFor(t, "three ticks", 2*time.Second, func() bool { return sprint.Ticks() == ticks+4 })
	time.Sleep(200 * time.Millisecond)
	if na, nb, now := countTickEnds(a), countTickEnds(b), sprint.Ticks(); na != 3 || nb != 3 || now != ticks+4 {
		t.Fatalf("one tick per marker: %d %d %d", na, nb, now-ticks)
	}

	sendMarker(t, a, 6, FlagEnd)
	sendMarker(t, b, 6, FlagEnd)
	waitFor(t, "lockstep over", 2*time.Second, func() bool { return sprint.Lockstepped() == 0 })
	if sprint.EndedByServer() != 2 {
		t.Fatalf("ended by server %d", sprint.EndedByServer())
	}
	countTickEnds(a)
	time.Sleep(300 * time.Millisecond)
	if n := countTickEnds(a); n < 3 {
		t.Fatalf("back on the clock: %d", n)
	}
	report := sprint.Report()
	if got := jsonv.Marshal(jsonv.Get(report, "markerTimeouts")); got != "0" {
		t.Fatalf("marker timeouts %s", got)
	}
	if lockstep, _ := jsonv.AsU64(jsonv.Get(report, "lockstepTicks")); lockstep < 4 {
		t.Fatalf("%s", jsonv.Marshal(report))
	}
}

// A server that never answers: the bot says hello every second, and after five the engine says the run cannot
// sprint.
func TestAServerThatDoesNotLockstepIsRefused(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	sprint := e.EngineSprint()
	sprint.SetOn(true)
	a, _ := joinSim(t, e, "sim_unanswered", 0, 0)
	hellos := 0
	until := time.Now().Add(8 * time.Second)
	for {
		if _, refused := sprint.Refused(); refused || time.Now().After(until) {
			break
		}
		for _, packet := range a.TakeSent() {
			if isHello(packet) {
				hellos++
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	refused, ok := sprint.Refused()
	if !ok {
		t.Fatal("not refused within 8 s")
	}
	if !strings.Contains(refused, "sim_unanswered") || !strings.Contains(refused, "ticksync lockstep plugin") {
		t.Fatal(refused)
	}
	if hellos < 4 {
		t.Fatalf("a hello every second: %d", hellos)
	}
	if countTickEnds(a) == 0 && sprint.Ticks() <= 50 {
		t.Fatal("it kept the clock meanwhile")
	}
}

// With sprint off nothing of it runs: no hello, the clock.
func TestSprintOffSendsNoHello(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	a, _ := joinSim(t, e, "sim_no_sprint", 0, 0)
	time.Sleep(400 * time.Millisecond)
	tickEnds := 0
	for _, packet := range a.TakeSent() {
		if isHello(packet) {
			t.Fatal("a hello with sprint off")
		}
		if isTickEnd(packet) {
			tickEnds++
		}
	}
	if tickEnds < 4 {
		t.Fatalf("tick ends %d", tickEnds)
	}
	if e.EngineSprint().Ticks() != 0 {
		t.Fatal("ticks are counted only while sprinting")
	}
}
