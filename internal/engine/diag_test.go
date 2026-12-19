package engine

import (
	"testing"
	"time"
)

func TestDiagLine(t *testing.T) {
	EventBacklog.Store(12)
	EventBacklogMax.Store(9)
	UpdateMaxUs.Store(2500)
	TickMaxUs.Store(40_000)
	kinds := []kindLine{
		{"tick", kindTime{count: 100, nanos: 50_000_000}},
		{"event", kindTime{count: 2000, nanos: 250_000_000}},
	}
	line := diagLine(10.4, 5, 500, []int{3, 7}, []uint64{2_500_000_000, 0}, kinds)
	want := "[diag t=10] js_queue sum=10 max=7 | event_backlog sum=12 max=9 read=100/s | ecs update_max=2.5ms " +
		"tick_max=40.0ms | js busy% [50 0] | event=400/s,50ms/s tick=20/s,10ms/s"
	if line != want {
		t.Errorf("got  %q\nwant %q", line, want)
	}
	if EventBacklogMax.Load() != 0 || UpdateMaxUs.Load() != 0 || TickMaxUs.Load() != 0 {
		t.Error("the maxima are since the last line")
	}
	EventBacklog.Store(0)
}

func TestEventBacklog(t *testing.T) {
	EventBacklog.Store(0)
	EventBacklogMax.Store(0)
	read := EventsRead.Load()
	DiagEventBacklog(0, 5)
	DiagEventBacklog(5, 2)
	if EventBacklog.Load() != 2 || EventBacklogMax.Load() != 5 || EventsRead.Load() != read+2 {
		t.Errorf("backlog %d max %d", EventBacklog.Load(), EventBacklogMax.Load())
	}
	EventBacklog.Store(0)
	EventBacklogMax.Store(0)
}

func TestRuntimeDiagMergesKinds(t *testing.T) {
	registry := &diagRegistry{kinds: map[string]kindTime{}}
	slot := &runtimeSlot{registry: registry, queue: func() int { return 0 }, local: map[string]kindTime{}}
	diag := RuntimeDiag{slot: slot}
	diag.Busy(time.Millisecond)
	if slot.busyNs.Load() != 1_000_000 {
		t.Errorf("busy %d", slot.busyNs.Load())
	}
	diag.Handled("tick", time.Millisecond)
	diag.Handled("tick", 2*time.Millisecond)
	diag.Handled("event", time.Millisecond)
	if merged := registry.kinds["tick"]; merged != (kindTime{count: 1, nanos: 1_000_000}) {
		t.Errorf("the first message flushes at once: %+v", merged)
	}
	slot.flushed = time.Now().Add(-time.Second)
	diag.Handled("event", time.Millisecond)
	if tick, event := registry.kinds["tick"], registry.kinds["event"]; tick.count != 2 || tick.nanos != 3_000_000 ||
		event.count != 2 || event.nanos != 2_000_000 {
		t.Errorf("merged %+v", registry.kinds)
	}
	var off RuntimeDiag
	off.Busy(time.Second)
	off.Handled("tick", time.Second)
	if NewDiag().Enabled() != DiagEnabled() {
		t.Error("enabled")
	}
}
