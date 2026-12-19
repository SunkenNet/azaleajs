package engine

import (
	"math"
	"testing"
	"time"

	"azaleajs/internal/protocol/packets/game"
)

func tpsOf(stats *Stats) float64 {
	wall := float64(stats.GameWallNs.Load())
	if wall > 0 {
		return float64(stats.GameTicks.Load()) * 1e9 / wall
	}
	return 0
}

// tps is the game ticks between two SetTimes over the wall time between them.
func TestTPSIsGameTicksOverWallTimeBetweenSetTimes(t *testing.T) {
	converter := newTestConverter()
	stats := converter.stats
	start := time.Now()
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 1000}))
	if stats.GameTicks.Load() != 0 || tpsOf(stats) != 0 {
		t.Fatal("the first SetTime only starts the clock")
	}
	time.Sleep(300 * time.Millisecond)
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 1006}))
	after := time.Since(start)
	if stats.GameTicks.Load() != 6 {
		t.Fatalf("game ticks %d", stats.GameTicks.Load())
	}
	wall := stats.GameWallNs.Load()
	if wall < 300_000_000 || wall > uint64(after.Nanoseconds()) {
		t.Fatalf("%d ns, at most %v", wall, after)
	}
	if expected := 6 / (float64(wall) / 1e9); math.Abs(tpsOf(stats)-expected) >= 0.5 {
		t.Fatalf("tps %v for 6 ticks in %d ns", tpsOf(stats), wall)
	}
	time.Sleep(300 * time.Millisecond)
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 1008}))
	if stats.GameTicks.Load() != 8 {
		t.Fatalf("game ticks %d", stats.GameTicks.Load())
	}
	if tpsOf(stats) >= 14 {
		t.Fatalf("lagging: tps %v", tpsOf(stats))
	}
	ticks, wallBefore := stats.GameTicks.Load(), stats.GameWallNs.Load()
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 10}))
	if stats.GameTicks.Load() != ticks || stats.GameWallNs.Load() != wallBefore {
		t.Fatal("a game time that goes back counts nothing")
	}
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 11}))
	if stats.GameTicks.Load() != 9 {
		t.Fatalf("counted from the new clock: %d", stats.GameTicks.Load())
	}
}

// rtt is now minus the time a pong echoes.
func TestRTTIsNowMinusTheEchoedPingTime(t *testing.T) {
	converter := newTestConverter()
	stats := converter.stats
	start := time.Now()
	sent := PingTime(stats)
	time.Sleep(40 * time.Millisecond)
	converter.Convert(packetEvent(&game.ClientboundPongResponse{Time: sent}))
	rtt := stats.RTTHistogram.Snapshot()
	var total uint64
	for _, count := range rtt {
		total += count
	}
	if total != 1 {
		t.Fatalf("%d samples", total)
	}
	p50 := QuantileMs(rtt, 0.5)
	elapsed := float64(time.Since(start).Microseconds()) / 1000
	if p50 < 40 || p50 > elapsed*1.5+10 {
		t.Fatalf("rtt p50 %v ms after %.1f ms", p50, elapsed)
	}
	converter.Convert(packetEvent(&game.ClientboundPongResponse{Time: math.MaxUint64}))
	total = 0
	for _, count := range stats.RTTHistogram.Snapshot() {
		total += count
	}
	if total != 1 {
		t.Fatal("a pong from the future is not a round trip")
	}
}
