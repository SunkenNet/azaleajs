package engine

import (
	"testing"
	"time"

	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/game"
)

func countPings(index uint32) int {
	count := 0
	for tick := range uint64(400) {
		if PingsOn(tick, index) {
			count++
		}
	}
	return count
}

func TestPingEverySetsTheIntervalAndZeroStopsPings(t *testing.T) {
	defer SetPingEverySeconds(5)
	SetPingEverySeconds(0)
	if countPings(7) != 0 {
		t.Error("no pings with --ping-every 0")
	}
	SetPingEverySeconds(2.5)
	if count := countPings(7); count != 8 {
		t.Errorf("every 50 ticks: %d", count)
	}
	SetPingEverySeconds(5)
	if PingEvery() != PingEveryTicks {
		t.Errorf("ping every %d", PingEvery())
	}
	if count := countPings(7); count != 4 {
		t.Errorf("every 100 ticks: %d", count)
	}
	SetPingEverySeconds(0.01)
	if PingEvery() != 1 {
		t.Errorf("at least one tick: %d", PingEvery())
	}
}

func TestTicksOnTimeOrALittleLateAreNotGivenUp(t *testing.T) {
	start := time.Now()
	var debt TickDebt
	if debt.Tick(start) != 0 {
		t.Error("first tick")
	}
	for n := 1; n <= 100; n++ {
		if given := debt.Tick(start.Add(TickTime*time.Duration(n) + 3*time.Millisecond)); given != 0 {
			t.Fatalf("tick %d gave up %d", n, given)
		}
	}
	if given := debt.Tick(start.Add(TickTime*101 + 400*time.Millisecond)); given != 0 {
		t.Errorf("400 ms behind gave up %d", given)
	}
}

func TestAStallPastTenTicksGivesThemUp(t *testing.T) {
	start := time.Now()
	var debt TickDebt
	debt.Tick(start)
	late := start.Add(TickTime + 2*time.Second)
	if given := debt.Tick(late); given != 40 {
		t.Errorf("gave up %d", given)
	}
	if given := debt.Tick(late.Add(TickTime)); given != 0 {
		t.Errorf("after the jump gave up %d", given)
	}
}

func TestMeasureCountsTicksGivenUpPerBotInGame(t *testing.T) {
	stats := NewStats()
	measure := NewMeasure(stats)
	start := time.Now()
	if tick := measure.tickAt(3, start); tick != 1 {
		t.Errorf("tick %d", tick)
	}
	if tick := measure.tickAt(3, start.Add(TickTime+2*time.Second)); tick != 2 {
		t.Errorf("tick %d", tick)
	}
	if stats.TicksGivenUp.Load() != 120 {
		t.Errorf("given up %d", stats.TicksGivenUp.Load())
	}
	stats.SetSprinting(true)
	if tick := measure.tickAt(3, start.Add(time.Hour)); tick != 3 {
		t.Errorf("tick %d", tick)
	}
	stats.SetSprinting(false)
	measure.tickAt(3, start.Add(2*time.Hour))
	measure.tickAt(3, start.Add(2*time.Hour+TickTime))
	if stats.TicksGivenUp.Load() != 120 {
		t.Errorf("a sprint keeps no debt: %d", stats.TicksGivenUp.Load())
	}
}

func TestPathCounters(t *testing.T) {
	stats := NewStats()
	stats.CountPathFound(false, false, 10, 30*time.Millisecond)
	stats.CountPathFound(true, false, 5, 10*time.Millisecond)
	stats.CountPathFound(true, true, 1, 1500*time.Microsecond)
	counts := [4]uint64{stats.PathsFound.Load(), stats.PathsPartial.Load(), stats.PathsNone.Load(), stats.PathNodes.Load()}
	if counts != [4]uint64{1, 1, 1, 16} {
		t.Errorf("paths %v", counts)
	}
	if stats.PlanNs.Load() != 41_500_000 {
		t.Errorf("plan_ns %d", stats.PlanNs.Load())
	}
	if times := stats.PathTimes.Times(); times.Samples != 3 || times.MaxMs != 30 || times.P50Ms != 10 {
		t.Errorf("path times %+v", times)
	}

	stats.CountPathRequests(2, 1, false)
	if stats.PathRequests.Load() != 1 || stats.PathCancels.Load() != 0 {
		t.Error("nothing under way: no cancels")
	}
	stats.CountPathRequests(1, 2, true)
	if stats.PathRequests.Load() != 3 || stats.PathCancels.Load() != 3 {
		t.Errorf("requests %d cancels %d", stats.PathRequests.Load(), stats.PathCancels.Load())
	}
}

func TestPositionAndBodyPackets(t *testing.T) {
	stats := NewStats()
	stats.CountSentPacket(&game.ServerboundClientTickEnd{})
	stats.CountSentPacket(&game.ServerboundMovePlayerRot{})
	if stats.PositionPackets.Load() != 1 || stats.Moves.Load() != 1 {
		t.Errorf("a tick end is not a position packet: %d %d", stats.PositionPackets.Load(), stats.Moves.Load())
	}
	stats.CountSentPacket(&game.ServerboundPlayerInput{})
	stats.CountSentPacket(&game.ServerboundPlayerCommand{Action: game.PlayerCommandActionStartSprinting})
	stats.CountSentPacket(&game.ServerboundClientTickEnd{})
	if stats.PositionPackets.Load() != 1 || stats.Moves.Load() != 3 {
		t.Errorf("the input and the command are moves: %d %d", stats.PositionPackets.Load(), stats.Moves.Load())
	}
	for _, packet := range []game.ServerboundPacket{&game.ServerboundMovePlayerPos{}, &game.ServerboundMovePlayerPosRot{},
		&game.ServerboundMovePlayerRot{}, &game.ServerboundMovePlayerStatusOnly{}} {
		if !IsPositionPacket(packet) || !IsBodyPacket(packet) {
			t.Errorf("%T", packet)
		}
	}
	if IsPositionPacket(&game.ServerboundPingRequest{}) || IsBodyPacket(&game.ServerboundPingRequest{}) {
		t.Error("a ping is neither")
	}
}

func TestReadErrors(t *testing.T) {
	stats := NewStats()
	stats.CountReadError("bot_0", false, packetid.Play)
	stats.CountReadError("bot_0", true, packetid.Configuration)
	if stats.DecodeSkipped.Load() != 1 || stats.BadStream.Load() != 1 || stats.Errors.Load() != 1 {
		t.Error("counts")
	}
	if streams := stats.TakeBadStreams(); len(streams) != 1 || streams[0].State != "config" || streams[0].Bot != "bot_0" {
		t.Errorf("streams %+v", streams)
	}
	names := map[packetid.State]string{packetid.Handshake: "connecting", packetid.Status: "status",
		packetid.Login: "login", packetid.Configuration: "config", packetid.Play: "play"}
	for state, name := range names {
		if StateName(state) != name {
			t.Errorf("%v: %s", state, StateName(state))
		}
	}
}

func TestPingTimeIsNanosSinceTheStart(t *testing.T) {
	stats := NewStats()
	sent := PingTime(stats)
	time.Sleep(40 * time.Millisecond)
	stats.RecordRTT((PingTime(stats) - sent) / 1000)
	p50 := QuantileMs(stats.RTT(), 0.5)
	if p50 < 40 {
		t.Errorf("rtt p50 %v", p50)
	}
}

func TestScheduleTimes(t *testing.T) {
	stats := NewStats()
	UpdateMaxUs.Store(0)
	TickMaxUs.Store(0)
	stats.RecordUpdateTime(3 * time.Millisecond)
	stats.RecordUpdateTime(time.Millisecond)
	stats.RecordTickTime(80 * time.Millisecond)
	if UpdateMaxUs.Load() != 3000 || TickMaxUs.Load() != 80_000 {
		t.Errorf("maxima %d %d", UpdateMaxUs.Load(), TickMaxUs.Load())
	}
	if p99 := QuantileMs(stats.TickTime.Snapshot(), 0.99); p99 <= TickBudgetMs {
		t.Errorf("tick p99 %v", p99)
	}
	var updates uint64
	for _, count := range stats.UpdateTime.Snapshot() {
		updates += count
	}
	if updates != 2 {
		t.Errorf("updates %d", updates)
	}
}
