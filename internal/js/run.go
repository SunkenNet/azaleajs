package js

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"azaleajs/internal/js/jsonv"
)

// A run: plan on runtime 0, pace the joins over every runtime, watch the clock, stop, collect and report.
//
// What the run prints goes to onLine: the start line, a progress line every ProgressEvery, and a line for each of the
// first failed connects, disconnects and bad streams. The summary table and the JSON report are the Report's; the
// report also carries the run's totals (`totals`).

// RunSpec is what to run.
type RunSpec struct {
	// Spec is a scenario name, an ad hoc `archetype[:count],...` list, or a script / scenario / archetype file.
	Spec *string
	// Mix is a weighted mix `archetype:weight,...` (with Count bots).
	Mix   *string
	Count *int
	// Duration is how long the bots play once the last one started joining (else the scenario's, else 60 s). With a
	// ramp: the longest the whole run may take from the first join (else the scenario's, else no limit).
	Duration *time.Duration
	// Ramp joins in steps: Bots more every Every (else the scenario's ramp, else all at once).
	Ramp *Ramp
	// Hold, with a ramp: how long the full crowd plays once the last bot started joining.
	Hold *time.Duration
	// CurveEvery is a curve sample every so often (zero: no curve).
	CurveEvery time.Duration
	// Limit caps the duration whatever the plan says (the MCP's hour): on the play after the last join started, or
	// with a ramp on the whole run.
	Limit *time.Duration
	// JoinRate is logins a second (else the scenario's join gap, else 10).
	JoinRate *float64
	// NamePrefix: the bots are <prefix><index> (else the scenario's prefix, else `bot_`).
	NamePrefix    *string
	Progress      bool
	ProgressEvery time.Duration
	// MaxLogins is at most this many logins under way at once (see LoginPacing).
	MaxLogins *int
	// Sprint on or off, else the scenario's. The run's schedule and every script's clock are then virtual; Limit
	// stays on the wall clock.
	Sprint *bool
}

func DefaultRunSpec() RunSpec {
	return RunSpec{CurveEvery: DefaultCurveEvery, Progress: true, ProgressEvery: 5 * time.Second}
}

// LoginPacing is the login pacer of --max-logins: a login starts only while fewer than MaxInFlight are under way,
// and the join gap stretches while the server is slow to let bots in (3x once the logins' p99 passes 4 s, 8x past
// 8 s).
type LoginPacing struct {
	MaxInFlight int
}

// Interval is the gap wanted between two logins, given the usual gap and the logins' p99 so far.
func (p LoginPacing) Interval(gap time.Duration, joinP99Ms uint64) time.Duration {
	switch {
	case joinP99Ms >= 8000:
		return gap * 8
	case joinP99Ms >= 4000:
		return gap * 3
	}
	return gap
}

// MayStart is whether the next login may start (since: nil for no login yet).
func (p LoginPacing) MayStart(inFlight int, since *time.Duration, gap time.Duration, joinP99Ms uint64) bool {
	return inFlight < p.MaxInFlight && (since == nil || *since >= p.Interval(gap, joinP99Ms))
}

// pacerSamples is how many of the newest login times the pacer reads.
const pacerSamples = 1024

type RunOutcome struct {
	Plan    jsonv.Value
	Passed  bool
	Report  *jsonv.Object
	Summary string
	// Curve is also the report's `curve`, for the CSV.
	Curve []Sample
}

const callTimeout = 120 * time.Second

// Prepare imports azaleajs:run on every runtime (idempotent).
func Prepare(host *Host) error {
	for index := range host.Runtimes {
		if _, err := host.Call(index, "__azaleajs_import", jsonv.Obj("specifier", "azaleajs:run"), callTimeout); err != nil {
			return fmt.Errorf("runtime %d could not load azaleajs:run: %w", index, err)
		}
	}
	return nil
}

func optionalText(value *string) jsonv.Value {
	if value == nil {
		return nil
	}
	return *value
}

func optionalMillis(value *time.Duration) jsonv.Value {
	if value == nil {
		return nil
	}
	return jsonv.Uint(uint64(value.Milliseconds()))
}

// Plan plans a run without starting it.
func Plan(host *Host, spec RunSpec) (jsonv.Value, error) {
	if err := Prepare(host); err != nil {
		return nil, err
	}
	var count, ramp, joinEvery, sprint jsonv.Value
	if spec.Count != nil {
		count = jsonv.Int(int64(*spec.Count))
	}
	if spec.Ramp != nil {
		ramp = jsonv.Obj("bots", jsonv.Int(int64(spec.Ramp.Bots)), "every", jsonv.Uint(uint64(spec.Ramp.Every.Milliseconds())))
	}
	if spec.JoinRate != nil {
		joinEvery = jsonv.Float(1000 / *spec.JoinRate)
	}
	if spec.Sprint != nil {
		sprint = *spec.Sprint
	}
	argument := jsonv.Obj(
		"spec", optionalText(spec.Spec),
		"mix", optionalText(spec.Mix),
		"count", count,
		"duration", optionalMillis(spec.Duration),
		"ramp", ramp,
		"hold", optionalMillis(spec.Hold),
		"joinEvery", joinEvery,
		"namePrefix", optionalText(spec.NamePrefix),
		"sprint", sprint,
	)
	return host.Call(0, "__azaleajs_plan", argument, callTimeout)
}

// Snapshot is the counters at one moment, for an interval line.
type Snapshot struct {
	at     time.Time
	values []Counter
	rtt    []uint64
	ack    []uint64
}

func TakeSnapshot(stats Stats) Snapshot {
	return Snapshot{at: time.Now(), values: stats.Values(), rtt: stats.RTT(), ack: stats.Ack()}
}

func (s Snapshot) get(name string) uint64 {
	for _, counter := range s.values {
		if counter.Name == name {
			return counter.Value
		}
	}
	return 0
}

func minus(now, before []uint64) []uint64 {
	out := make([]uint64, 0, min(len(now), len(before)))
	for index := range min(len(now), len(before)) {
		out = append(out, saturatingSub(now[index], before[index]))
	}
	return out
}

// ticksPerSecond is the server's tick rate from the game ticks it sent over that many nanoseconds.
func ticksPerSecond(ticks, wallNs uint64) float64 {
	if wallNs == 0 {
		return 0
	}
	return float64(ticks) * 1e9 / float64(wallNs)
}

// tpsBetween is the server's tick rate between two snapshots.
func tpsBetween(before, now Snapshot) float64 {
	return ticksPerSecond(saturatingSub(now.get("game_ticks"), before.get("game_ticks")),
		saturatingSub(now.get("game_wall_ns"), before.get("game_wall_ns")))
}

// rustFixed is Rust's `{:.N}` for an f64.
func rustFixed(value float64, digits int) string {
	return fmt.Sprintf("%.*f", digits, value)
}

// ProgressLine is the progress line: since the start, who is online, then rates over the last interval.
func ProgressLine(stats Stats, before, now Snapshot) string {
	dt := math.Max(now.at.Sub(before.at).Seconds(), 0.001)
	delta := func(name string) float64 { return float64(saturatingSub(now.get(name), before.get(name))) }
	rtt := minus(now.rtt, before.rtt)
	reached := delta("goals_reached")
	failed := delta("goals_failed")
	login := stats.RecentLogins(pacerSamples)
	return fmt.Sprintf("t=%ss online=%d joined=%d lost=%d kicks=%d errors=%d tps=%s rtt=%s/%sms login_p99=%dms "+
		"moves=%s/s digs=%s/s places=%s/s attacks=%s/s chat=%s/s paths=%s/s goals=%d/%d plan=%sms/s chunks=%d "+
		"rx=%sMB/s deaths=%d cpu_max=%s%% rss=%dMB",
		rustFixed(time.Since(stats.Started()).Seconds(), 0),
		now.get("online"),
		now.get("in_play"),
		now.get("lost")+now.get("failed_connect"),
		now.get("kicks"),
		now.get("errors"),
		rustFixed(tpsBetween(before, now), 1),
		rustFixed(stats.QuantileMillis(rtt, 0.5), 1),
		rustFixed(stats.QuantileMillis(rtt, 0.99), 1),
		login.P99Ms,
		rustFixed(delta("moves")/dt, 0),
		rustFixed(delta("digs")/dt, 1),
		rustFixed(delta("places")/dt, 1),
		rustFixed(delta("attacks")/dt, 1),
		rustFixed((delta("chats")+delta("commands"))/dt, 1),
		rustFixed((delta("paths_found")+delta("paths_partial")+delta("paths_none"))/dt, 1),
		uint64(reached),
		uint64(reached+failed),
		rustFixed(delta("plan_ns")/1e6/dt, 1),
		now.get("chunks"),
		rustFixed(delta("rx_bytes")/1e6/dt, 1),
		now.get("deaths"),
		rustFixed(stats.CPUMaxPercent(), 0),
		stats.RSSMB(),
	)
}

func latencyJSON(times JoinTimes) *jsonv.Object {
	return jsonv.Obj("p50", jsonv.Uint(times.P50Ms), "p99", jsonv.Uint(times.P99Ms), "avg", jsonv.Uint(times.AvgMs),
		"max", jsonv.Uint(times.MaxMs))
}

// Totals are the run's totals for the report: every counter, the server's tick rate, rtt and ack quantiles, the
// login, path and plan latencies, and the process's peak CPU and memory.
func Totals(stats Stats) *jsonv.Object {
	snapshot := TakeSnapshot(stats)
	counters := jsonv.NewObject()
	for _, counter := range snapshot.values {
		counters.Set(counter.Name, jsonv.Uint(counter.Value))
	}
	tps := ticksPerSecond(snapshot.get("game_ticks"), snapshot.get("game_wall_ns"))
	latencies := stats.Latencies()
	return jsonv.Obj(
		"counters", counters,
		"serverTps", jsonv.Float(round2(tps)),
		"rttMillis", jsonv.Obj("p50", jsonv.Float(round2(stats.QuantileMillis(snapshot.rtt, 0.5))),
			"p99", jsonv.Float(round2(stats.QuantileMillis(snapshot.rtt, 0.99)))),
		"ackMillis", jsonv.Obj("p50", jsonv.Float(round2(stats.QuantileMillis(snapshot.ack, 0.5))),
			"p99", jsonv.Float(round2(stats.QuantileMillis(snapshot.ack, 0.99)))),
		"loginMillis", latencyJSON(latencies.Login),
		"pathMillis", latencyJSON(latencies.Path),
		"planMillis", latencyJSON(latencies.Plan),
		"cpuMaxPercent", jsonv.Float(math.Round(stats.CPUMaxPercent())),
		"rssMb", jsonv.Uint(stats.RSSMB()),
	)
}

// WorkerOf is a bot's runtime: bot index on runtime index % runtimes.
func WorkerOf(index, workers int) int {
	return index % max(workers, 1)
}

func roundedSeconds(duration time.Duration) uint64 {
	return uint64(math.Round(float64(duration.Milliseconds()) / 1000))
}

// StartLine is `<name>: <n> bots to <address> for <duration>, <threads> threads`; with a ramp `<name>: <n> bots to
// <address>, <b> more every <every> (<k> steps), then <hold> at the top[, at most <limit> in all], <threads> threads`.
func StartLine(name string, schedule Schedule, connection Connection, threads int) string {
	bots := "bots"
	if schedule.Count == 1 {
		bots = "bot"
	}
	if schedule.Ramp == nil {
		duration := DefaultDuration
		if schedule.Duration != nil {
			duration = *schedule.Duration
		}
		return fmt.Sprintf("%s: %d %s to %s for %ds, %d threads", name, schedule.Count, bots, connection.Address,
			roundedSeconds(duration), threads)
	}
	limit := ""
	if schedule.Duration != nil {
		limit = fmt.Sprintf(", at most %ds in all", roundedSeconds(*schedule.Duration))
	}
	return fmt.Sprintf("%s: %d %s to %s, %d more every %ds (%d steps), then %ds at the top%s, %d threads", name,
		schedule.Count, bots, connection.Address, schedule.Ramp.Bots, roundedSeconds(schedule.Ramp.Every),
		schedule.Steps(), roundedSeconds(schedule.Hold), limit, threads)
}

// scheduleOf is the plan's schedule: its crowd, ramp, duration (a limit with a ramp, nil for none) and hold; limit
// caps the duration.
func scheduleOf(plan jsonv.Value, count int, limit *time.Duration) Schedule {
	millis := func(value jsonv.Value) *time.Duration {
		number, ok := jsonv.AsF64(value)
		if !ok {
			return nil
		}
		duration := time.Duration(asU64(math.Max(number, 0))) * time.Millisecond
		return &duration
	}
	var ramp *Ramp
	if rampValue, ok := jsonv.AsObject(jsonv.Get(plan, "ramp")); ok {
		bots, botsOK := jsonv.AsU64(jsonv.Get(rampValue, "bots"))
		every := millis(jsonv.Get(rampValue, "everyMillis"))
		if botsOK && every != nil && bots > 0 && *every != 0 {
			ramp = &Ramp{Bots: int(bots), Every: *every}
		}
	}
	duration := millis(jsonv.Get(plan, "durationMillis"))
	if ramp == nil && duration == nil {
		fallback := DefaultDuration
		duration = &fallback
	}
	if limit != nil {
		capped := *limit
		if duration != nil {
			capped = min(*duration, *limit)
		}
		duration = &capped
	}
	var hold time.Duration
	if held := millis(jsonv.Path(plan, "ramp", "holdMillis")); held != nil {
		hold = *held
	} else if ramp != nil {
		hold = ramp.Every
	}
	return Schedule{Count: count, Ramp: ramp, Duration: duration, Hold: hold}
}

// watch is what the run's loops keep between two looks.
type watch struct {
	last       Snapshot
	nextReport time.Time
	curve      *Curve
	// sprints are a sprinted run's engines' gates; ended is how many bots the server has taken out of lockstep.
	sprints []Sprint
	ended   uint64
}

func sleepFor(wait time.Duration, host *Host) bool {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if host.Shared.Stopping.Load() {
			return false
		}
		time.Sleep(min(50*time.Millisecond, time.Until(deadline)))
	}
	return true
}

// watchSprint prints a sprinted run's lines: the run cannot sprint (it fails at once, a `sprint` problem), or the
// server took bots out of lockstep.
func watchSprint(state *watch, host *Host, onLine func(string)) {
	if len(state.sprints) == 0 {
		return
	}
	if !host.Shared.Stopping.Load() {
		for _, sprint := range state.sprints {
			if reason, refused := sprint.Refused(); refused {
				onLine("sprint: " + reason)
				host.Shared.WithReport(func(report *Report) { report.Problem("sprint", "", reason) })
				host.Shared.Stopping.Store(true)
				break
			}
		}
	}
	var ended uint64
	for _, sprint := range state.sprints {
		ended += sprint.EndedByServer()
	}
	if ended > state.ended {
		onLine(fmt.Sprintf("sprint: the server ended lockstep for %d bot(s) (%d so far): they tick on their own clock",
			ended-state.ended, ended))
		state.ended = ended
	}
}

// SprintSection is the report's `sprint` section.
func SprintSection(clock RunClock, stats Stats, engines []jsonv.Value) *jsonv.Object {
	virtualSeconds := clock.Elapsed().Seconds()
	wallSeconds := clock.WallElapsed().Seconds()
	first := stats.Get("game_time_first")
	last := stats.Get("game_time_last")
	achieved := ticksPerSecond(stats.Get("game_ticks"), stats.Get("game_wall_ns"))
	speedup := 0.0
	if wallSeconds > 0 {
		speedup = round2(virtualSeconds / wallSeconds)
	}
	var serverTicks uint64
	if first > 0 {
		serverTicks = saturatingSub(last, first)
	}
	if engines == nil {
		engines = []jsonv.Value{}
	}
	return jsonv.Obj(
		"sprinted", true,
		"virtualSeconds", jsonv.Float(round2(virtualSeconds)),
		"wallSeconds", jsonv.Float(round2(wallSeconds)),
		"speedup", jsonv.Float(speedup),
		"achievedTps", jsonv.Float(round2(achieved)),
		"clientTicks", jsonv.Uint(clock.Ticks()),
		"serverGameTicks", jsonv.Uint(serverTicks),
		"engines", engines,
	)
}

// SprintLine is the summary's line for a sprinted run.
func SprintLine(section jsonv.Value) string {
	field := func(name string) string { return jsonv.Marshal(jsonv.Get(section, name)) }
	return fmt.Sprintf("sprinted: %s s of game time in %s s of wall time (%sx real time), %s TPS achieved; the bots "+
		"ticked %s times, the server's game time went %s ticks", field("virtualSeconds"), field("wallSeconds"),
		field("speedup"), field("achievedTps"), field("clientTicks"), field("serverGameTicks"))
}

// Run runs to the end and reports. onLine gets the start line, the progress lines and the connection lines.
func Run(host *Host, spec RunSpec, onLine func(string)) (*RunOutcome, error) {
	shared := host.Shared
	bedrock := shared.Connection().Bedrock
	if bedrock {
		if shared.Bedrock == nil {
			return nil, errors.New("Bedrock is not available in this build")
		}
		if err := shared.Bedrock.Available(); err != nil {
			return nil, err
		}
	}
	plan, err := Plan(host, spec)
	if err != nil {
		return nil, err
	}
	name, ok := jsonv.AsString(jsonv.Get(plan, "name"))
	if !ok {
		name = "scenario"
	}
	kind, ok := jsonv.AsString(jsonv.Get(plan, "kind"))
	if !ok {
		kind = "scenario"
	}
	entries, _ := jsonv.AsArray(jsonv.Get(plan, "entries"))
	var allow []string
	if list, ok := jsonv.AsArray(jsonv.Get(plan, "allow")); ok {
		for _, item := range list {
			if text, ok := item.(string); ok {
				allow = append(allow, text)
			}
		}
	}
	shared.SetAllow(allow)
	shared.SetReport(NewReport(name))
	var names []string
	var placed []BotWorker
	for index, entry := range entries {
		if bot, ok := jsonv.AsString(jsonv.Get(entry, "name")); ok {
			names = append(names, bot)
			placed = append(placed, BotWorker{Bot: bot, Worker: WorkerOf(index, len(host.Runtimes))})
		}
	}
	shared.SetBotNames(names)
	// A sprinted run's schedule is virtual time; the cap on it (the MCP's hour) stays on the wall clock.
	sprint, _ := jsonv.AsBool(jsonv.Get(plan, "sprint"))
	if sprint && bedrock {
		return nil, errors.New("--sprint needs Java ticksync")
	}
	var scheduleLimit, wallLimit *time.Duration
	if sprint {
		wallLimit = spec.Limit
	} else {
		scheduleLimit = spec.Limit
	}
	schedule := scheduleOf(plan, len(entries), scheduleLimit)
	joinEvery, ok := jsonv.AsF64(jsonv.Get(plan, "joinEveryMillis"))
	if !ok {
		joinEvery = 100
	}
	joinGap := time.Duration(asU64(math.Max(joinEvery, 0))) * time.Millisecond
	if kind == "script" && schedule.Ramp != nil {
		return nil, errors.New("a ramp is for a crowd: a script joins its own bots")
	}
	// The scenario's server, where the command line gave none (for this run only).
	baseConnection := shared.Connection()
	server, _ := jsonv.AsString(jsonv.Get(plan, "server"))
	connection := baseConnection.ForScenario(server)
	shared.SetConnection(connection)
	defer shared.SetConnection(baseConnection)
	onLine(StartLine(name, schedule, connection, len(host.Runtimes)))
	if sprint {
		if err := host.SetSprint(true); err != nil {
			return nil, err
		}
		onLine("sprint: the bots tick as fast as the server's lockstep lets them; every time in the run is virtual (50 ms a game tick)")
	}

	stats := shared.Engine.Stats()
	stats.SetWorkers(placed)
	progressEvery := spec.ProgressEvery
	if progressEvery == 0 {
		progressEvery = 5 * time.Second
	}
	// Times are from here: the first join may start now. The run's clock is virtual in a sprinted run.
	var sprints []Sprint
	for _, engine := range shared.Engines {
		sprints = append(sprints, engine.Sprint())
	}
	clock := WallRunClock()
	if sprint {
		clock = SprintRunClock(sprints)
	}
	state := &watch{
		last:       TakeSnapshot(stats),
		nextReport: time.Now().Add(progressEvery),
		curve:      NewCurve(stats, spec.CurveEvery, clock),
	}
	if sprint {
		state.sprints = sprints
	}
	// Notes from before this run (another run of the same process) are not this run's.
	stats.ClearConnectionLines()
	connectionLines := func() {
		for _, bad := range stats.TakeBadStreams() {
			onLine(bad.Bot + ": bad stream in " + bad.State)
		}
		for _, note := range stats.TakeNotes() {
			onLine(note)
		}
	}
	// The connection lines, the progress line when due, and the curve's sample when due.
	reportLine := func(started int) {
		connectionLines()
		watchSprint(state, host, onLine)
		if spec.Progress && !time.Now().Before(state.nextReport) {
			now := TakeSnapshot(stats)
			line := ProgressLine(stats, state.last, now)
			if clock.IsVirtual() {
				wall := math.Max(clock.WallElapsed().Seconds(), 0.001)
				game := clock.Elapsed().Seconds()
				line += fmt.Sprintf(" virtual=%ss speed=%sx", rustFixed(game, 0), rustFixed(game/wall, 1))
			}
			onLine(line)
			state.last = now
			state.nextReport = state.nextReport.Add(progressEvery)
		}
		if state.curve.Due() {
			state.curve.Sample(stats, schedule, started)
		}
	}

	var pacing *LoginPacing
	if spec.MaxLogins != nil {
		pacing = &LoginPacing{MaxInFlight: *spec.MaxLogins}
	}
	var pendingJoins []<-chan CallResult
	joinAnswered := map[int]bool{}
	answered := func(index int) bool {
		if joinAnswered[index] {
			return true
		}
		select {
		case <-pendingJoins[index]:
			// Kept so that later looks see it answered, as a crossbeam receiver keeps its message.
			joinAnswered[index] = true
			return true
		default:
			return false
		}
	}
	outstanding := func() int {
		count := 0
		for index := range pendingJoins {
			if !answered(index) {
				count++
			}
		}
		return count
	}
	// When the last join started, on the run's clock.
	var lastStart *time.Duration
	if kind == "script" {
		specifier, _ := jsonv.AsString(jsonv.Get(plan, "scriptSpecifier"))
		if _, err := host.Call(0, "__azaleajs_runScript", jsonv.Obj("specifier", specifier), callTimeout); err != nil {
			return nil, fmt.Errorf("the script failed to load: %w", err)
		}
	} else {
		// Bot n joins no sooner than the join gap after bot n - 1 started; with --max-logins, also only while fewer
		// logins than that are under way; with a ramp, also not before its step, and the ramp's groups interleaved.
		var order []int
		if schedule.Ramp != nil {
			order = JoinOrder(entries)
		} else {
			for index := range entries {
				order = append(order, index)
			}
		}
	joins:
		for position, index := range order {
			entry := entries[index]
			earliest := schedule.Earliest(position)
			for {
				if shared.Stopping.Load() {
					break joins
				}
				if wallLimit != nil && clock.WallElapsed() >= *wallLimit {
					break joins
				}
				if !schedule.Joining(clock.Elapsed()) {
					onLine(fmt.Sprintf("ramp: the run's limit came at step %d of %d: %d of %d bots joined",
						schedule.StepOf(max(position-1, 0))+1, schedule.Steps(), position, len(entries)))
					break joins
				}
				elapsed := clock.Elapsed()
				var since *time.Duration
				if lastStart != nil {
					gone := max(elapsed-*lastStart, 0)
					since = &gone
				}
				due := elapsed >= earliest
				ready := false
				if due {
					if pacing != nil {
						p99 := stats.RecentLogins(pacerSamples).P99Ms
						ready = pacing.MayStart(outstanding(), since, joinGap, p99)
					} else {
						ready = since == nil || *since >= joinGap
					}
				}
				if ready {
					break
				}
				reportLine(len(pendingJoins))
				var wait time.Duration
				switch {
				case !due:
					wait = min(max(earliest-elapsed, 0), 50*time.Millisecond)
				case since != nil && *since < joinGap:
					wait = min(joinGap-*since, 50*time.Millisecond)
				default:
					wait = 20 * time.Millisecond
				}
				if !sleepFor(clock.Poll(wait), host) {
					break joins
				}
			}
			if schedule.Ramp != nil && position%schedule.Ramp.Bots == 0 {
				step := schedule.StepOf(position) + 1
				to := min(step*schedule.Ramp.Bots, len(entries))
				onLine(fmt.Sprintf("ramp: step %d of %d, to %d bots", step, schedule.Steps(), to))
			}
			runtime := WorkerOf(index, len(host.Runtimes))
			answer, err := host.CallAsync(runtime, "__azaleajs_startBot", jsonv.Obj("entry", entry, "plan", plan))
			if err != nil {
				return nil, err
			}
			started := clock.Elapsed()
			lastStart = &started
			pendingJoins = append(pendingJoins, answer)
			reportLine(len(pendingJoins))
		}
	}

	// Play for the duration after the last join started (a ramp: the hold, within the run's limit). The run ends
	// sooner when every bot finished what it was run for, or when nobody is online, joining or coming back.
	lastJoin := clock.Elapsed()
	if lastStart != nil {
		lastJoin = *lastStart
	}
	until := schedule.End(lastJoin)
	rejoinSeconds, _ := jsonv.AsF64(jsonv.Path(shared.Settings(), "session", "rejoinSeconds"))
	sessionRejoin := rejoinSeconds > 0
	seenOnline := false
	nobodyPolls := 0
	for {
		if shared.Stopping.Load() || clock.Elapsed() >= until {
			break
		}
		if wallLimit != nil && clock.WallElapsed() >= *wallLimit {
			break
		}
		online := stats.Get("online")
		if online > 0 {
			seenOnline = true
		}
		if kind == "script" {
			// Renderer startup can outlast another player's entire session.
			finished := seenOnline
			if bedrock {
				finished = stats.Get("connect_attempts") > 0
				for index := range shared.Load {
					if shared.Load[index].Load() != 0 {
						finished = false
					}
				}
			}
			if online == 0 && finished && len(pendingJoins) == 0 {
				break
			}
		} else {
			var finished float64
			shared.WithReport(func(report *Report) { finished = report.Counter("bots-finished") })
			if len(entries) > 0 && int(finished) >= len(entries) {
				break
			}
			joinsOutstanding := outstanding() > 0
			rejoining := shared.Rejoining.Load() > 0
			nobody := online == 0 && !joinsOutstanding && !rejoining && !sessionRejoin && len(entries) > 0
			// Two polls in a row: a bot's rejoin is counted in JavaScript a moment after its old connection went.
			if nobody {
				nobodyPolls++
			} else {
				nobodyPolls = 0
			}
			if nobodyPolls >= 2 {
				break
			}
		}
		reportLine(len(pendingJoins))
		time.Sleep(clock.Poll(100 * time.Millisecond))
	}
	// The last interval, before the bots leave.
	state.curve.Finish(stats, schedule, len(pendingJoins))

	// Stop every runtime's bots and wait for their loops (each runtime has its own grace).
	shared.Stopping.Store(true)
	var stops []<-chan CallResult
	for index := range host.Runtimes {
		answer, err := host.CallAsync(index, "__azaleajs_stopBots", jsonv.Obj())
		if err != nil {
			return nil, err
		}
		stops = append(stops, answer)
	}
	for _, answer := range stops {
		select {
		case <-answer:
		case <-time.After(40 * time.Second):
		}
	}
	connectionLines()
	var summaries []jsonv.Value
	for index := range host.Runtimes {
		if value, err := host.Call(index, "__azaleajs_botSummaries", jsonv.Obj(), callTimeout); err == nil {
			if list, ok := jsonv.AsArray(value); ok {
				summaries = append(summaries, list...)
			}
		}
	}
	// In plan order.
	orderOf := func(summary jsonv.Value) int {
		name, _ := jsonv.AsString(jsonv.Get(summary, "name"))
		if position := slices.Index(names, name); position >= 0 {
			return position
		}
		return math.MaxInt
	}
	sort.SliceStable(summaries, func(a, b int) bool { return orderOf(summaries[a]) < orderOf(summaries[b]) })
	if kind != "script" {
		if _, err := host.Call(0, "__azaleajs_after", jsonv.Obj("plan", plan, "bots", summaries), callTimeout); err != nil {
			shared.WithReport(func(report *Report) { report.Problem("error", "after", err.Error()) })
		}
	}
	var passed bool
	var reportJSON *jsonv.Object
	var summary string
	shared.WithReport(func(report *Report) {
		// A planned bot that never joined fails the run even when its failure was not reported.
		if kind != "script" && report.ProblemCountOf("join-failed") == 0 {
			for _, entry := range summaries {
				if joined, isBool := jsonv.Get(entry, "joined").(bool); isBool && !joined {
					name, _ := jsonv.AsString(jsonv.Get(entry, "name"))
					report.Problem("join-failed", name, name+" never joined")
				}
			}
		}
		for _, entry := range summaries {
			report.AddBot(jsonv.Clone(entry))
		}
		if bedrock && kind == "script" {
			attempts := stats.Get("connect_attempts")
			if stats.Get("sessions") < attempts {
				report.Problem("join-failed", "", "a Bedrock script client never spawned")
			}
			if stats.Get("lost") > 0 {
				report.Problem("disconnect", "", "a Bedrock script client lost its connection")
			}
		}
		report.Finish()
		reportJSON = report.ToJSON(allow)
		passed, _ = jsonv.AsBool(jsonv.Get(reportJSON, "passed"))
		summary = report.Summary(allow)
	})
	reportJSON.Set("totals", Totals(stats))
	if bedrock {
		reportJSON.Set("edition", "bedrock")
	}
	if schedule.Ramp != nil {
		joined := len(pendingJoins)
		var limitSeconds jsonv.Value
		if schedule.Duration != nil {
			limitSeconds = jsonv.Float(schedule.Duration.Seconds())
		}
		stepsStarted := 0
		if joined > 0 {
			stepsStarted = schedule.StepOf(joined-1) + 1
		}
		reportJSON.Set("ramp", jsonv.Obj(
			"bots", jsonv.Int(int64(schedule.Ramp.Bots)),
			"everySeconds", jsonv.Float(schedule.Ramp.Every.Seconds()),
			"holdSeconds", jsonv.Float(schedule.Hold.Seconds()),
			"limitSeconds", limitSeconds,
			"steps", jsonv.Int(int64(schedule.Steps())),
			"stepsStarted", jsonv.Int(int64(stepsStarted)),
			"botsStarted", jsonv.Int(int64(joined)),
		))
	}
	if sprint {
		var engines []jsonv.Value
		for _, sprint := range sprints {
			engines = append(engines, sprint.Report())
		}
		section := SprintSection(clock, stats, engines)
		summary += "\n\n" + SprintLine(section)
		reportJSON.Set("sprint", section)
		_ = host.SetSprint(false)
	}
	curve := state.curve.Samples
	state.curve.Samples = nil
	if spec.CurveEvery != 0 {
		reportJSON.Set("curve", CurveJSON(curve))
	}
	return &RunOutcome{Plan: plan, Passed: passed, Report: reportJSON, Summary: summary, Curve: curve}, nil
}
