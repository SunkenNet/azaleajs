package js

import (
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

func TestTheStartLine(t *testing.T) {
	plain := Connection{Address: "localhost:25565"}
	allAtOnce := func(count int, duration time.Duration) Schedule {
		return Schedule{Count: count, Duration: &duration}
	}
	if got := StartLine("smoke", allAtOnce(3, 89_600*time.Millisecond), plain, 4); got !=
		"smoke: 3 bots to localhost:25565 for 90s, 4 threads" {
		t.Error(got)
	}
	if got := StartLine("x", allAtOnce(1, 10*time.Second), plain, 1); got !=
		"x: 1 bot to localhost:25565 for 10s, 1 threads" {
		t.Error(got)
	}
	ramp := Schedule{Count: 30, Ramp: &Ramp{Bots: 10, Every: 20 * time.Second}, Hold: 60 * time.Second}
	if got := StartLine("mix", ramp, plain, 4); got !=
		"mix: 30 bots to localhost:25565, 10 more every 20s (3 steps), then 60s at the top, 4 threads" {
		t.Error(got)
	}
	hour := time.Hour
	ramp.Duration = &hour
	if got := StartLine("mix", ramp, plain, 4); !strings.HasSuffix(got,
		", then 60s at the top, at most 3600s in all, 4 threads") {
		t.Error(got)
	}
}

func mustParse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	value, err := jsonv.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func durationIs(value *time.Duration, want *time.Duration) bool {
	if value == nil || want == nil {
		return value == want
	}
	return *value == *want
}

func durationOf(value time.Duration) *time.Duration { return &value }

// The plan's ramp: the hold defaults to one step; the duration is the run's limit with a ramp (none when the plan
// has none), and the play time after the last join without one (60 s when the plan has none).
func TestThePlansSchedule(t *testing.T) {
	plain := scheduleOf(mustParse(t, `{"durationMillis":30000}`), 3, nil)
	if plain.Ramp != nil || !durationIs(plain.Duration, durationOf(30*time.Second)) {
		t.Errorf("%+v", plain)
	}
	if got := scheduleOf(mustParse(t, `{}`), 3, nil).Duration; !durationIs(got, durationOf(time.Minute)) {
		t.Error(got)
	}
	ramp := mustParse(t, `{"durationMillis":null,"ramp":{"bots":10,"everyMillis":20000}}`)
	ramped := scheduleOf(ramp, 30, nil)
	if ramped.Ramp == nil || *ramped.Ramp != (Ramp{Bots: 10, Every: 20 * time.Second}) {
		t.Errorf("%+v", ramped)
	}
	if ramped.Duration != nil || ramped.Hold != 20*time.Second {
		t.Errorf("%+v", ramped)
	}
	held := scheduleOf(mustParse(t,
		`{"durationMillis":600000,"ramp":{"bots":10,"everyMillis":20000,"holdMillis":90000}}`), 30, nil)
	if !durationIs(held.Duration, durationOf(600*time.Second)) || held.Hold != 90*time.Second {
		t.Errorf("%+v", held)
	}
	hour := durationOf(time.Hour)
	if got := scheduleOf(ramp, 30, hour).Duration; !durationIs(got, hour) {
		t.Error(got)
	}
	if got := scheduleOf(mustParse(t, `{"durationMillis":7200000}`), 3, hour).Duration; !durationIs(got, hour) {
		t.Error(got)
	}
	if got := scheduleOf(mustParse(t, `{"durationMillis":30000}`), 3, hour).Duration; !durationIs(got,
		durationOf(30*time.Second)) {
		t.Error(got)
	}
}

func TestPathsCountRouteSearchesNotGoals(t *testing.T) {
	stats := newFakeStats()
	before := TakeSnapshot(stats)
	stats.AddNamed("goals_reached", 4)
	stats.AddNamed("goals_failed", 1)
	now := TakeSnapshot(stats)
	line := ProgressLine(stats, before, now)
	for _, want := range []string{" paths=0.0/s ", " goals=4/5 "} {
		if !strings.Contains(line, want) {
			t.Error(line)
		}
	}
	if !strings.HasPrefix(line, "t=") {
		t.Error(line)
	}
}

func TestTotalsCarryEveryCounter(t *testing.T) {
	stats := newFakeStats()
	stats.store("path_nodes", 1234)
	stats.recordLogin(120)
	totals := Totals(stats)
	jsonEqual(t, jsonv.Path(totals, "counters", "path_nodes"), "1234", "path_nodes")
	for _, path := range [][]string{{"rttMillis", "p99"}, {"loginMillis", "p99"}} {
		if _, ok := jsonv.Path(totals, path...).(jsonv.Number); !ok {
			t.Error(path)
		}
	}
	jsonEqual(t, jsonv.Path(totals, "loginMillis", "p99"), "120", "login p99")
}

// The report's sprint section: virtual and wall time, the speed-up, the tick rate achieved, the server's game time
// against the bots' ticks; and the summary's line.
func TestTheSprintSection(t *testing.T) {
	stats := newFakeStats()
	sprint := &fakeSprint{}
	sprint.SetOn(true)
	clock := SprintRunClock([]Sprint{sprint})
	engineAt(sprint, 200)
	// Some wall time to divide by: Go's monotonic clock on Windows moves in steps of about half a millisecond.
	time.Sleep(5 * time.Millisecond)
	stats.store("game_ticks", 400)
	stats.store("game_wall_ns", 2_000_000_000)
	stats.store("game_time_first", 1000)
	stats.store("game_time_last", 1190)
	section := SprintSection(clock, stats, []jsonv.Value{jsonv.Obj("ticks", jsonv.Int(200))})
	jsonEqual(t, jsonv.Get(section, "sprinted"), "true", "sprinted")
	jsonEqual(t, jsonv.Get(section, "virtualSeconds"), "10.0", "virtual")
	if wall, _ := jsonv.AsF64(jsonv.Get(section, "wallSeconds")); wall >= 5 {
		t.Error(wall)
	}
	if speedup, _ := jsonv.AsF64(jsonv.Get(section, "speedup")); speedup <= 2 {
		t.Error(speedup)
	}
	jsonEqual(t, jsonv.Get(section, "achievedTps"), "200.0", "achieved")
	jsonEqual(t, jsonv.Get(section, "clientTicks"), "200", "client ticks")
	jsonEqual(t, jsonv.Get(section, "serverGameTicks"), "190", "server ticks")
	jsonEqual(t, jsonv.Path(jsonv.At(jsonv.Get(section, "engines"), 0), "ticks"), "200", "engines")
	line := SprintLine(section)
	if !strings.HasPrefix(line, "sprinted: 10.0 s of game time in ") || !strings.Contains(line,
		"x real time), 200.0 TPS achieved; the bots ticked 200 times, the server's game time went 190 ticks") {
		t.Error(line)
	}
}

func TestTheLoginPacer(t *testing.T) {
	pacing := LoginPacing{MaxInFlight: 3}
	gap := 300 * time.Millisecond
	if !pacing.MayStart(0, nil, gap, 0) {
		t.Error("first")
	}
	if pacing.MayStart(3, nil, gap, 0) {
		t.Error("three in flight")
	}
	if pacing.MayStart(1, durationOf(299*time.Millisecond), gap, 0) {
		t.Error("too soon")
	}
	if !pacing.MayStart(2, durationOf(300*time.Millisecond), gap, 0) {
		t.Error("a gap on")
	}
	if pacing.Interval(gap, 3999) != gap || pacing.Interval(gap, 4000) != 900*time.Millisecond ||
		pacing.Interval(gap, 8000) != 2400*time.Millisecond {
		t.Error("slow logins stretch the gap")
	}
	if pacing.MayStart(0, durationOf(800*time.Millisecond), gap, 5000) {
		t.Error("stretched")
	}
}
