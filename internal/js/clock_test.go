package js

import (
	"math"
	"slices"
	"testing"
	"time"
)

func engineAt(sprint *fakeSprint, ticks uint64) {
	for sprint.Ticks() < ticks {
		sprint.addTick()
	}
}

// The wall clock until sprint, then 50 ms a game tick from where it was; the date the same.
func TestTheScriptClockFollowsTheTicksOnceVirtual(t *testing.T) {
	sprint := &fakeSprint{}
	sprint.SetOn(true)
	clock := NewScriptClock(sprint)
	time.Sleep(20 * time.Millisecond)
	wall := clock.Millis()
	if wall < 20 || clock.IsVirtual() {
		t.Fatal(wall, clock.IsVirtual())
	}
	clock.SetVirtual(true)
	from := clock.Millis()
	date := clock.EpochMillis()
	if math.Abs(from-wall) >= 5 {
		t.Errorf("no jump: %v then %v", wall, from)
	}
	time.Sleep(30 * time.Millisecond)
	if clock.Millis() != from {
		t.Error("no tick, no time")
	}
	engineAt(sprint, 3)
	if clock.Millis() != from+150 || clock.EpochMillis() != date+150 {
		t.Error(clock.Millis()-from, clock.EpochMillis()-date)
	}
	if clock.MachineMillis() < 50 {
		t.Error("the machine's clock is the wall's")
	}
	for millis, want := range map[float64]uint64{120: 3, 150: 3, 150.5: 4} {
		if got := clock.TickReaching(from + millis); got != want {
			t.Errorf("tick reaching %v: %d", millis, got)
		}
	}
}

// Real time untouched: without sprint the clock is the wall's and the ticks do not move it.
func TestTheRealTimeClockIsTheWall(t *testing.T) {
	sprint := &fakeSprint{}
	clock := NewScriptClock(sprint)
	before := clock.Millis()
	engineAt(sprint, 100)
	if clock.Millis()-before >= 1000 {
		t.Error(clock.Millis() - before)
	}
	if math.Abs(clock.EpochMillis()-epochMillis()) >= 1000 {
		t.Error(clock.EpochMillis())
	}
	if clock.TickReaching(5000) != 0 {
		t.Error(clock.TickReaching(5000))
	}
}

// Timers fire in virtual order: by due time, then in the order they were set; none before it is due.
func TestVirtualTimersFireInOrder(t *testing.T) {
	var timers VirtualTimers
	timers.Push(150, 1)
	timers.Push(50, 2)
	timers.Push(150, 3)
	timers.Push(100, 4)
	if next, ok := timers.NextDue(); !ok || next != 50 {
		t.Error(next, ok)
	}
	if due := timers.TakeDue(40); len(due) != 0 {
		t.Error(due)
	}
	if due := timers.TakeDue(100); !slices.Equal(due, []uint64{2, 4}) {
		t.Error(due)
	}
	if due := timers.TakeDue(1000); !slices.Equal(due, []uint64{1, 3}) {
		t.Error(due)
	}
	if !timers.IsEmpty() {
		t.Error("left over")
	}
}

// The run's clock: the furthest engine's ticks from when the run began, 50 ms each.
func TestTheRunClockIsTheFurthestEngine(t *testing.T) {
	first := &fakeSprint{}
	second := &fakeSprint{}
	first.SetOn(true)
	second.SetOn(true)
	engineAt(first, 10)
	clock := SprintRunClock([]Sprint{first, second})
	if clock.Elapsed() != 0 {
		t.Error(clock.Elapsed())
	}
	engineAt(second, 30)
	engineAt(first, 12)
	if clock.Ticks() != 20 || clock.Elapsed() != time.Second {
		t.Error(clock.Ticks(), clock.Elapsed())
	}
	if !clock.IsVirtual() || clock.Poll(50*time.Millisecond) != time.Millisecond {
		t.Error("virtual poll")
	}
	wall := WallRunClock()
	if wall.IsVirtual() || wall.Poll(50*time.Millisecond) != 50*time.Millisecond {
		t.Error("wall poll")
	}
}
