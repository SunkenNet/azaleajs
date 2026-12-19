package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	"azaleajs/internal/js"
)

func TestQuantilesAreUpperBucketEdges(t *testing.T) {
	histogram := NewHistogram()
	for range 90 {
		histogram.RecordMicros(1000)
	}
	for range 10 {
		histogram.RecordMicros(100_000)
	}
	counts := histogram.Snapshot()
	p50 := QuantileMs(counts, 0.5)
	p99 := QuantileMs(counts, 0.99)
	if p50 < 1.0 || p50 >= 1.3 {
		t.Errorf("p50 %v", p50)
	}
	if p99 < 100.0 || p99 >= 130.0 {
		t.Errorf("p99 %v", p99)
	}
}

func TestHistogramBucketsAreFourPerOctave(t *testing.T) {
	cases := []struct {
		micros uint64
		index  int
	}{{0, 0}, {1, 1}, {2, 5}, {3, 7}, {4, 9}, {5, 10}, {7, 12}, {1000, 40}, {2000, 44}, {1 << 63, histogramBuckets - 1}}
	for _, c := range cases {
		if index := histogramIndex(c.micros); index != c.index {
			t.Errorf("index(%d) = %d, want %d", c.micros, index, c.index)
		}
	}
	if edge := upperEdgeMicros(44); edge != 2048 {
		t.Errorf("edge 44 = %v", edge)
	}
	if QuantileMs(make([]uint64, histogramBuckets), 0.5) != 0 {
		t.Error("an empty histogram has no quantile")
	}
}

func TestJoinTimesAreNearestRank(t *testing.T) {
	var samples []uint64
	for value := uint64(200); value >= 1; value-- {
		samples = append(samples, value)
	}
	times := JoinTimesOf(samples)
	want := js.JoinTimes{Samples: 200, P50Ms: 101, P99Ms: 199, MaxMs: 200, AvgMs: 100}
	if times != want {
		t.Errorf("join times %+v, want %+v", times, want)
	}
	if JoinTimesOf(nil) != (js.JoinTimes{}) {
		t.Error("no samples")
	}
	stats := NewStats()
	stats.RecordJoin(40)
	stats.RecordJoin(10)
	if stats.JoinTimes().MaxMs != 40 {
		t.Errorf("max %d", stats.JoinTimes().MaxMs)
	}
	if recent := stats.JoinTimesRecent(1); recent.Samples != 1 || recent.MaxMs != 10 {
		t.Errorf("recent %+v", recent)
	}
}

func TestSamplesKeepTheNewest(t *testing.T) {
	samples := NewSamples(3)
	for value := uint64(1); value <= 5; value++ {
		samples.Record(value)
	}
	if times := samples.Times(); times.Samples != 3 || times.AvgMs != 4 || times.MaxMs != 5 {
		t.Errorf("times %+v", times)
	}
	if since := samples.Since(4); since.Samples != 1 || since.MaxMs != 5 {
		t.Errorf("since %+v", since)
	}
	if since := samples.Since(0); since.Samples != 3 {
		t.Errorf("since 0 %+v", since)
	}
	if samples.Recorded() != 5 {
		t.Errorf("recorded %d", samples.Recorded())
	}
}

func TestConnectionLines(t *testing.T) {
	stats := NewStats()
	for index := range 5 {
		stats.RecordFailedConnect(fmt.Sprintf("bot_%d", index), "CONNREFUSED")
	}
	stats.RecordEncryptionRequest("bot_7")
	stats.RecordDisconnected("bot_7", "login", "Failed to verify username!")
	stats.RecordDisconnected("bot_8", "config", "You are banned\n\x01from this server")
	lines := stats.TakeNotes()
	if len(lines) != 5 {
		t.Fatalf("lines %q", lines)
	}
	wantFirst := []string{
		"bot_0: connect failed: CONNREFUSED",
		"bot_1: connect failed: CONNREFUSED",
		"bot_2: connect failed: CONNREFUSED",
	}
	if !slices.Equal(lines[:3], wantFirst) {
		t.Errorf("lines %q", lines[:3])
	}
	if !strings.HasPrefix(lines[3], "bot_7: the server asked for encryption") {
		t.Error(lines[3])
	}
	if lines[4] != "bot_8: disconnected in config: You are bannedfrom this server" {
		t.Error(lines[4])
	}
	if stats.FailedConnect.Load() != 5 {
		t.Errorf("failed_connect %d", stats.FailedConnect.Load())
	}
	if name := ErrnoName(syscall.Errno(111)); name != "CONNREFUSED" {
		t.Error(name)
	}
	if name := ErrnoName(syscall.Errno(110)); name != "TIMEDOUT" {
		t.Error(name)
	}
	if len(stats.TakeNotes()) != 0 {
		t.Error("taken notes stay taken")
	}
}

func TestErrnoNameFindsWrappedErrnos(t *testing.T) {
	wrapped := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.Errno(111))}
	if name := ErrnoName(wrapped); name != "CONNREFUSED" {
		t.Error(name)
	}
	plain := errors.New("no route")
	if name := ErrnoName(plain); name != "no route" {
		t.Error(name)
	}
	if name := ErrnoName(&fs.PathError{Op: "open", Path: "x", Err: syscall.Errno(2)}); name != "open x: "+syscall.Errno(2).Error() {
		t.Error(name)
	}
}

func TestDisconnectReasonIsPrintableASCIIAtMost200(t *testing.T) {
	reason := strings.Repeat("é", 10) + strings.Repeat("a", 250)
	line := Disconnected{Bot: "bot", State: "play", Reason: reason}.Line()
	if line != "bot: disconnected in play: "+strings.Repeat("a", 200) {
		t.Error(line)
	}
}

func TestConnectionLineLimitsArePerWorker(t *testing.T) {
	stats := NewStats()
	var workers []js.BotWorker
	for index := range 8 {
		workers = append(workers, js.BotWorker{Bot: fmt.Sprintf("bot_%d", index), Worker: index % 2})
	}
	stats.SetWorkers(workers)
	for round := range 3 {
		for index := range 8 {
			stats.RecordFailedConnect(fmt.Sprintf("bot_%d", index), "CONNREFUSED")
			if round == 0 {
				stats.RecordBadStream(fmt.Sprintf("bot_%d", index), "play")
			}
		}
	}
	var bots []string
	for _, note := range stats.TakeConnectionNotes() {
		bots = append(bots, note.NoteBot())
	}
	want := []string{"bot_0", "bot_1", "bot_2", "bot_3", "bot_4", "bot_5"}
	if !slices.Equal(bots, want) {
		t.Errorf("notes %q", bots)
	}
	if stats.FailedConnect.Load() != 24 {
		t.Errorf("failed_connect %d", stats.FailedConnect.Load())
	}
	var bad []string
	for _, stream := range stats.TakeBadStreams() {
		bad = append(bad, stream.Bot)
	}
	if !slices.Equal(bad, want) {
		t.Errorf("bad streams %q", bad)
	}
	if stats.BadStream.Load() != 8 {
		t.Errorf("bad_stream %d", stats.BadStream.Load())
	}
}

func TestKicksAreSplitByReason(t *testing.T) {
	for _, timeout := range []string{"Timed out", "Took too long to log in", "disconnect.timeout", "Read timed out", "ReadTimeout"} {
		if KickReasonOf(timeout) != KickTimeout {
			t.Errorf("%q is not a timeout", timeout)
		}
	}
	for _, refused := range []string{
		"The server is full!",
		"multiplayer.disconnect.server_full",
		"Connection throttled! Please wait before reconnecting.",
		"You are logging in too fast, try again later.",
	} {
		if KickReasonOf(refused) != KickRefused {
			t.Errorf("%q is not refused", refused)
		}
	}
	for _, other := range []string{"You logged in from another location", "Kicked for spamming", "Flying is not enabled", ""} {
		if KickReasonOf(other) != KickOther {
			t.Errorf("%q is not other", other)
		}
	}
	stats := NewStats()
	stats.RecordDisconnected("bot_0", "play", "Timed out")
	stats.RecordDisconnected("bot_1", "login", "The server is full!")
	stats.RecordDisconnected("bot_2", "play", "Kicked for spamming")
	stats.RecordEncryptionRequest("bot_3")
	stats.RecordDisconnected("bot_3", "login", "Failed to verify username!")
	got := [3]uint64{stats.Get("kicks_timeout"), stats.Get("kicks_refused"), stats.Get("kicks_other")}
	if got != [3]uint64{1, 1, 2} {
		t.Errorf("kicks %v", got)
	}
}

func TestIntervalsHoldOnlyTheirOwnSamples(t *testing.T) {
	stats := NewStats()
	for range 100 {
		stats.RTTHistogram.RecordMicros(100_000)
	}
	stats.LoginTimes.Record(9000)
	stats.Kicks.Add(3)
	stats.GameTicks.Add(100)
	stats.GameWallNs.Add(10_000_000_000)
	before := TakeReading(stats)
	quiet := stats.Between(before, TakeReading(stats))
	if quiet.RTTP99Ms != nil || quiet.TPS != nil || quiet.Login.Samples != 0 || quiet.Delta("kicks") != 0 {
		t.Errorf("quiet %+v", quiet)
	}
	if quiet.ClientBehind {
		t.Error("quiet is not behind")
	}

	for range 10 {
		stats.RTTHistogram.RecordMicros(2000)
	}
	stats.LoginTimes.Record(40)
	stats.LoginTimes.Record(60)
	stats.Kicks.Add(1)
	stats.GameTicks.Add(10)
	stats.GameWallNs.Add(1_000_000_000)
	interval := stats.Interval(before, stats.Reading())
	if rtt := *interval.RTTP99Ms; rtt < 2.0 || rtt >= 2.6 {
		t.Errorf("only the interval's pongs, not the 100 ms ones before: %v", rtt)
	}
	if interval.Login.Samples != 2 || interval.Login.MaxMs != 60 {
		t.Errorf("only the interval's logins: %+v", interval.Login)
	}
	if interval.Delta("kicks") != 1 {
		t.Errorf("kicks %d", interval.Delta("kicks"))
	}
	if interval.TPS == nil || *interval.TPS != 10.0 {
		t.Errorf("tps %v", interval.TPS)
	}

	stats.TicksGivenUp.Add(4)
	if !stats.Between(before, TakeReading(stats)).ClientBehind {
		t.Error("ticks given up: behind")
	}
	before = TakeReading(stats)
	stats.TickTime.RecordMicros(80_000)
	slow := stats.Between(before, TakeReading(stats))
	if !slow.ClientBehind || slow.Delta("ticks_given_up") != 0 {
		t.Errorf("slow %+v", slow)
	}
	stats.SetSprinting(true)
	if stats.Between(before, TakeReading(stats)).ClientBehind {
		t.Error("a sprinted run is never behind")
	}
	stats.SetSprinting(false)

	recent := stats.Recent()
	if recent.Delta("kicks") != 4 {
		t.Errorf("recent kicks %d", recent.Delta("kicks"))
	}
	if recent.Login.Samples != 3 {
		t.Errorf("recent logins %d", recent.Login.Samples)
	}
}

func TestOnlyTheFirstBadStreamsGetALine(t *testing.T) {
	stats := NewStats()
	for index := range 5 {
		stats.RecordBadStream(fmt.Sprintf("bot_%d", index), "play")
	}
	if stats.BadStream.Load() != 5 {
		t.Errorf("bad_stream %d", stats.BadStream.Load())
	}
	if len(stats.TakeBadStreams()) != 3 {
		t.Error("three lines")
	}
}

func TestInPlayCountsBotsNotSessions(t *testing.T) {
	stats := NewStats()
	if !stats.RecordInPlay("bot_0") {
		t.Error("bot_0 first")
	}
	if stats.RecordInPlay("bot_0") {
		t.Error("a rejoin")
	}
	if !stats.RecordInPlay("bot_1") {
		t.Error("bot_1 first")
	}
	if stats.InPlay.Load() != 2 {
		t.Errorf("in_play %d", stats.InPlay.Load())
	}
}

func TestCountersByName(t *testing.T) {
	want := []string{
		"connected", "in_play", "failed_connect", "lost", "kicks", "kicks_timeout", "kicks_refused", "kicks_other",
		"online", "sessions", "rejoins", "ticks", "moves", "digs", "places", "attacks", "chats", "commands", "deaths",
		"chunks", "packets", "rx_bytes", "paths_found", "paths_partial", "paths_none", "plan_ns", "goals_reached",
		"goals_failed", "entities_added", "game_ticks", "game_wall_ns", "bad_stream", "problems", "path_nodes",
		"decode_skipped", "ticks_given_up", "logins", "connect_attempts", "disconnects", "errors", "position_packets",
		"place_attempts", "break_attempts", "planner_invocations", "planner_failures", "path_requests", "path_cancels",
	}
	stats := NewStats()
	var names []string
	for index, counter := range stats.Values() {
		names = append(names, counter.Name)
		counterFields[index].of(stats).Store(uint64(index + 1))
	}
	if !slices.Equal(names, want) {
		t.Fatalf("names %q", names)
	}
	for index, name := range want {
		if stats.Get(name) != uint64(index+1) {
			t.Errorf("%s = %d", name, stats.Get(name))
		}
	}
	scripted := []string{"digs", "places", "attacks", "chats", "commands", "paths_found", "paths_partial", "paths_none",
		"goals_reached", "goals_failed", "rejoins", "problems", "plan_ns", "place_attempts", "break_attempts", "errors"}
	for _, name := range want {
		before := stats.Get(name)
		stats.AddNamed(name, 10)
		if added := stats.Get(name) - before; added != 10 && slices.Contains(scripted, name) || added != 0 && !slices.Contains(scripted, name) {
			t.Errorf("add_named %s added %d", name, added)
		}
	}
	stats.AddNamed("nothing", 1)
	stats.GameTimeFirst.Store(1000)
	stats.GameTimeLast.Store(1190)
	if stats.Get("game_time_first") != 1000 || stats.Get("game_time_last") != 1190 || stats.Get("nothing") != 0 {
		t.Error("raw gets")
	}
}

func TestClearConnectionLines(t *testing.T) {
	stats := NewStats()
	stats.RecordFailedConnect("bot_0", "CONNREFUSED")
	stats.RecordBadStream("bot_0", "login")
	stats.ClearConnectionLines()
	if len(stats.TakeNotes()) != 0 || len(stats.TakeBadStreams()) != 0 {
		t.Error("cleared")
	}
}

func TestIDSet(t *testing.T) {
	set := NewIDSet()
	if !set.Insert(7) || set.Insert(7) || !set.Contains(7) || !set.Remove(7) || set.Remove(7) || set.Contains(7) {
		t.Error("set")
	}
}

func TestCPUStatParsing(t *testing.T) {
	stat := "1234 (azaleajs (x)) S 1 2 3 4 5 6 7 8 9 10 250 50 0 0 20 0 1"
	nanos, parsed := cpuNsOfStat(stat)
	if !parsed || nanos != 3_000_000_000 {
		t.Errorf("cpu %d %v", nanos, parsed)
	}
	if _, parsed := cpuNsOfStat("1 (short) S 1"); parsed {
		t.Error("too few fields")
	}
}
