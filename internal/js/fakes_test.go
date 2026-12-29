package js

import (
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

type fakeSprint struct {
	on        atomic.Bool
	ticks     atomic.Uint64
	ended     atomic.Uint64
	scriptsMu sync.Mutex
	scripts   []*atomic.Uint64
	stop      chan struct{}
	ticking   sync.Mutex
	running   bool
	// tickEvery is the fake engine's clock while sprint is on (no bot in lockstep: the engine ticks along); zero ticks
	// only by hand.
	tickEvery time.Duration
}

func (s *fakeSprint) Ticks() uint64 { return s.ticks.Load() }

func (s *fakeSprint) addTick() { s.ticks.Add(1) }

func (s *fakeSprint) SetOn(on bool) {
	s.on.Store(on)
	s.ticking.Lock()
	defer s.ticking.Unlock()
	if s.tickEvery == 0 || on == s.running {
		return
	}
	s.running = on
	if !on {
		close(s.stop)
		return
	}
	s.stop = make(chan struct{})
	stop := s.stop
	go func() {
		ticker := time.NewTicker(s.tickEvery)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.addTick()
			}
		}
	}()
}

func (s *fakeSprint) RegisterScript() *atomic.Uint64 {
	caughtUp := &atomic.Uint64{}
	caughtUp.Store(ScriptIdle)
	s.scriptsMu.Lock()
	s.scripts = append(s.scripts, caughtUp)
	s.scriptsMu.Unlock()
	return caughtUp
}

func (s *fakeSprint) Refused() (string, bool) { return "", false }
func (s *fakeSprint) EndedByServer() uint64   { return s.ended.Load() }
func (s *fakeSprint) Report() jsonv.Value     { return jsonv.Obj("ticks", jsonv.Uint(s.Ticks())) }

type fakeReading struct {
	counters map[string]uint64
	logins   int
	rtt      []uint64
}

func (r fakeReading) Get(name string) uint64 { return r.counters[name] }

// fakeStats keeps counters by name and histograms as counts per whole millisecond.
type fakeStats struct {
	mu       sync.Mutex
	counters map[string]uint64
	logins   []uint64
	rtt      []uint64
	ack      []uint64
	started  time.Time
}

var fakeCounterNames = []string{
	"online", "in_play", "lost", "failed_connect", "kicks", "kicks_timeout", "kicks_refused", "kicks_other", "errors",
	"disconnects", "deaths", "moves", "digs", "places", "attacks", "chats", "commands", "paths_found", "paths_partial",
	"paths_none", "goals_reached", "goals_failed", "plan_ns", "chunks", "rx_bytes", "path_nodes", "ticks_given_up",
	"game_ticks", "game_wall_ns", "game_time_first", "game_time_last",
}

func newFakeStats() *fakeStats {
	return &fakeStats{counters: map[string]uint64{}, started: time.Now(), rtt: make([]uint64, 1000),
		ack: make([]uint64, 1000)}
}

func (s *fakeStats) Values() []Counter {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Counter
	for _, name := range fakeCounterNames {
		out = append(out, Counter{Name: name, Value: s.counters[name]})
	}
	return out
}

func (s *fakeStats) Get(name string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counters[name]
}

func (s *fakeStats) store(name string, value uint64) {
	s.mu.Lock()
	s.counters[name] = value
	s.mu.Unlock()
}

func (s *fakeStats) AddNamed(name string, amount uint64) {
	s.mu.Lock()
	s.counters[name] += amount
	s.mu.Unlock()
}

func (s *fakeStats) disconnected(kind string) {
	s.AddNamed("disconnects", 1)
	s.AddNamed("kicks_"+kind, 1)
}

func (s *fakeStats) recordLogin(millis uint64) {
	s.mu.Lock()
	s.logins = append(s.logins, millis)
	s.mu.Unlock()
}

func (s *fakeStats) recordRTT(millis int) {
	s.mu.Lock()
	s.rtt[millis]++
	s.mu.Unlock()
}

func (s *fakeStats) RecordPlan(uint64, bool) {}
func (s *fakeStats) RecordAck(micros uint64) {
	s.mu.Lock()
	s.ack[min(micros/1000, 999)]++
	s.mu.Unlock()
}
func (s *fakeStats) SetSprinting(bool) {}

func (s *fakeStats) RTT() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rtt)
}

func (s *fakeStats) Ack() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ack)
}

func (s *fakeStats) QuantileMillis(counts []uint64, p float64) float64 {
	var total uint64
	for _, count := range counts {
		total += count
	}
	if total == 0 {
		return 0
	}
	want := uint64(float64(total)*p + 0.999999)
	var seen uint64
	for index, count := range counts {
		seen += count
		if seen >= want {
			return float64(index) + 0.5
		}
	}
	return float64(len(counts))
}

func joinTimes(samples []uint64) JoinTimes {
	if len(samples) == 0 {
		return JoinTimes{}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)
	var sum uint64
	for _, sample := range sorted {
		sum += sample
	}
	at := func(p float64) uint64 { return sorted[min(int(float64(len(sorted))*p), len(sorted)-1)] }
	return JoinTimes{Samples: len(sorted), P50Ms: at(0.5), P99Ms: at(0.99), MaxMs: sorted[len(sorted)-1],
		AvgMs: sum / uint64(len(sorted))}
}

func (s *fakeStats) RecentLogins(count int) JoinTimes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return joinTimes(s.logins[max(len(s.logins)-count, 0):])
}

func (s *fakeStats) Latencies() Latencies {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Latencies{Login: joinTimes(s.logins)}
}

func (s *fakeStats) Started() time.Time          { return s.started }
func (s *fakeStats) CPUMaxPercent() float64      { return 0 }
func (s *fakeStats) RSSMB() uint64               { return 0 }
func (s *fakeStats) SetWorkers([]BotWorker)      {}
func (s *fakeStats) TakeBadStreams() []BadStream { return nil }
func (s *fakeStats) TakeNotes() []string         { return nil }
func (s *fakeStats) ClearConnectionLines()       {}

func (s *fakeStats) Reading() Reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fakeReading{counters: maps.Clone(s.counters), logins: len(s.logins), rtt: slices.Clone(s.rtt)}
}

func (s *fakeStats) Interval(before, now Reading) Interval {
	first := before.(fakeReading)
	last := now.(fakeReading)
	deltas := map[string]uint64{}
	for name, value := range last.counters {
		deltas[name] = saturatingSub(value, first.counters[name])
	}
	s.mu.Lock()
	logins := slices.Clone(s.logins[first.logins:last.logins])
	s.mu.Unlock()
	interval := Interval{Deltas: deltas, Login: joinTimes(logins)}
	rtt := minus(last.rtt, first.rtt)
	var samples uint64
	for _, count := range rtt {
		samples += count
	}
	if samples > 0 {
		p50 := s.QuantileMillis(rtt, 0.5)
		p99 := s.QuantileMillis(rtt, 0.99)
		interval.RTTP50Ms = &p50
		interval.RTTP99Ms = &p99
	}
	return interval
}

type recordedCall struct {
	Bot  BotID
	Name string
	Args string
}

// fakeBackend records what a script sends a bot and answers from canned values (null when there is none).
type fakeBackend struct {
	id     BotID
	engine *fakeEngine
	sink   BotSink
	once   sync.Once
	stop   chan struct{}
	// endReason is what Ended says once the bot is disconnected.
	endReason string
}

func (b *fakeBackend) Call(name string, args jsonv.Value) (OpResult, error) {
	b.engine.mu.Lock()
	b.engine.calls = append(b.engine.calls, recordedCall{Bot: b.id, Name: name, Args: jsonv.Marshal(args)})
	answer, ok := b.engine.answers[name]
	b.engine.mu.Unlock()
	if name == "disconnect" {
		b.Disconnect()
	}
	if !ok {
		return Done{}, nil
	}
	return answer(args)
}

func (b *fakeBackend) Scan(ScanParams, *[]int32) bool { return false }

func (b *fakeBackend) Disconnect() {
	b.once.Do(func() {
		close(b.stop)
		b.sink.Send(Ended{ID: b.id, Reason: b.endReason})
	})
	b.engine.mu.Lock()
	b.engine.disconnected = append(b.engine.disconnected, b.id)
	b.engine.mu.Unlock()
}

// fakeEngine starts every bot at once (Started, then a tick every few milliseconds) with a recording backend.
type fakeEngine struct {
	// still is one whose bots start before Spawn returns, and never tick.
	still        bool
	nextID       atomic.Uint64
	stats        *fakeStats
	sprint       *fakeSprint
	mu           sync.Mutex
	spawned      []BotSpec
	spawnedAt    []time.Time
	calls        []recordedCall
	disconnected []BotID
	quit         []BotID
	answers      map[string]func(args jsonv.Value) (OpResult, error)
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{stats: newFakeStats(), sprint: &fakeSprint{tickEvery: 5 * time.Millisecond},
		answers: map[string]func(jsonv.Value) (OpResult, error){}}
}

func (e *fakeEngine) NextBotID() BotID { return e.nextID.Add(1) }

func (e *fakeEngine) Spawn(id BotID, spec BotSpec, sink BotSink) {
	e.mu.Lock()
	e.spawned = append(e.spawned, spec)
	e.spawnedAt = append(e.spawnedAt, time.Now())
	e.mu.Unlock()
	backend := &fakeBackend{id: id, engine: e, sink: sink, stop: make(chan struct{}), endReason: "disconnected"}
	if strings.HasSuffix(spec.Address, ":1") {
		backend.endReason = "Connection refused (os error 111)"
	}
	if e.still {
		sink.Send(Started{ID: id, Ctl: backend})
		return
	}
	go func() {
		sink.Send(Started{ID: id, Ctl: backend})
		// Port 1: nothing listens there, as in the Rust tests.
		if strings.HasSuffix(spec.Address, ":1") {
			backend.Disconnect()
			return
		}
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-backend.stop:
				return
			case <-ticker.C:
				ticks := &atomic.Uint32{}
				ticks.Store(1)
				sink.Send(Tick{ID: id, Ticks: ticks})
			}
		}
	}()
}

func (e *fakeEngine) QuitBeforeStart(ctl Backend) {
	e.mu.Lock()
	e.quit = append(e.quit, ctl.(*fakeBackend).id)
	e.mu.Unlock()
	ctl.Disconnect()
}

func (e *fakeEngine) Stats() Stats         { return e.stats }
func (e *fakeEngine) Sprint() Sprint       { return e.sprint }
func (e *fakeEngine) SnapshotTick() uint64 { return 0 }

func (e *fakeEngine) recorded() []recordedCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.calls)
}

func (e *fakeEngine) spawnTimes() []time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.spawnedAt)
}

func (e *fakeEngine) quitIDs() []BotID {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.quit)
}

func startTestHost(t *testing.T, engine Engine, threads int, dirs []string, cwd string) *Host {
	t.Helper()
	if cwd == "" {
		cwd = t.TempDir()
	}
	host, err := StartHost(engine, HostConfig{Threads: threads, ScriptDirs: dirs, Cwd: cwd, Scenario: "test",
		Stdout: io.Discard, Stderr: testWriter{t}})
	if err != nil {
		t.Fatalf("host starts: %v", err)
	}
	t.Cleanup(host.Stop)
	return host
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(data []byte) (int, error) {
	w.t.Log(string(data))
	return len(data), nil
}

func evalOn(host *Host, runtime int, code string, timeout time.Duration) (jsonv.Value, error) {
	return host.Call(runtime, "__azaleajs_eval", jsonv.Obj("code", code), timeout)
}

func mustEval(t *testing.T, host *Host, runtime int, code string) jsonv.Value {
	t.Helper()
	value, err := evalOn(host, runtime, code, 60*time.Second)
	if err != nil {
		t.Fatalf("eval: %v\n%s", err, code)
	}
	return value
}

// skipWithoutPosixPaths skips a test that hands the bundled scripts a file path: they take only paths starting with
// `/` as absolute, as they did under the Rust build.
func skipWithoutPosixPaths(t *testing.T) {
	t.Helper()
	if filepath.Separator != '/' {
		t.Skip("the bundled scripts take only /-rooted file paths as absolute")
	}
}
