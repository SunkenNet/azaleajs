// Package js is the JavaScript side of azaleajs: the runtimes that run bot scripts (each a goroutine owning one QuickJS
// runtime that hosts many bots), the module loader with the bundled scripts, the TypeScript stripper, the run report,
// the join schedule (ramps), the curve and the clocks of a sprinted run.
//
// A runtime waits on its control mailbox, its bots' engine messages and its earliest timer, runs what arrived, then
// runs the promise jobs until there are none. Everything a script does to a bot goes through `__azaleajs.op`, which
// calls the bot's Backend right there. Ops that take time come back as a pending id, settled from the bot's ticks.
package js

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/osthread"
)

// LogLine is one line of what happened, kept for `status` and the MCP's log tail.
type LogLine struct {
	Seq  uint64
	At   int64
	Bot  string
	Kind string
	Text string
}

// JSON is the line as the Rust build serialised it.
func (l LogLine) JSON() *jsonv.Object {
	return jsonv.Obj("seq", jsonv.Uint(l.Seq), "at", jsonv.Int(l.At), "bot", l.Bot, "kind", l.Kind, "text", l.Text)
}

const logKept = 4000

// Connection is how a run reaches the server; set before bots start, read by every runtime.
type Connection struct {
	Bedrock bool
	Address string
	// DefaultAddress: the address is the default (no --server or AZALEAJS_SERVER), so a scenario's `server` may
	// replace it.
	DefaultAddress bool
	Auth           Auth
	ViewDistance   uint8
	// BedrockAssets is a folder or zip with Bedrock's vanilla resource pack, or empty.
	BedrockAssets string
}

func DefaultConnection() Connection {
	return Connection{Address: "localhost:25565", Auth: AuthOffline{}, ViewDistance: 4}
}

// ForScenario is the connection a scenario's run uses: its `server` when the command line named none.
func (c Connection) ForScenario(server string) Connection {
	connection := c
	server = strings.TrimSpace(server)
	if server != "" && c.DefaultAddress {
		connection.Address = server
		connection.DefaultAddress = false
	}
	return connection
}

type sentLine struct {
	text string
	name *string
}

// guardedValue is a value behind a read-write lock.
type guardedValue[T any] struct {
	mu    sync.RWMutex
	value T
}

func (g *guardedValue[T]) get() T {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.value
}

func (g *guardedValue[T]) set(value T) { g.update(func(held *T) { *held = value }) }

// read runs fn with the value under the read lock.
func (g *guardedValue[T]) read(fn func(T)) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	fn(g.value)
}

// update runs fn with the value under the write lock.
func (g *guardedValue[T]) update(fn func(*T)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fn(&g.value)
}

// Shared is the state every runtime shares.
type Shared struct {
	// Engine is the first engine (its stats are every engine's stats).
	Engine Engine
	// Engines are every engine; runtime i puts its bots on engine i % len(Engines).
	Engines []Engine
	Game    GameData
	Bedrock Bedrock
	Diag    Diag

	reportMu sync.Mutex
	report   *Report

	Stopping atomic.Bool

	settings   guardedValue[jsonv.Value]
	connection guardedValue[Connection]
	botNames   guardedValue[[]string]
	allow      guardedValue[[]string]
	hud        guardedValue[map[string]jsonv.Value]

	// namesVersion changes with botNames, for the scripts that keep a copy.
	namesVersion atomic.Uint64

	logMu  sync.Mutex
	log    []LogLine
	logSeq atomic.Uint64

	// CaptureConsole puts script output in the run log when stdout carries JSON-RPC.
	CaptureConsole atomic.Bool

	Dirs     *ScriptDirs
	Cwd      string
	ExitCode atomic.Int32
	// Rejoining are bots between quitting and joining again: the run does not end for "everyone offline" meanwhile.
	Rejoining atomic.Int32

	sentMu sync.Mutex
	sent   []sentLine

	kv guardedValue[map[string]jsonv.Value]

	// Load is the bots alive per runtime.
	Load []atomic.Uint64

	Stdout io.Writer
	Stderr io.Writer
}

// WithReport runs fn with the report locked.
func (s *Shared) WithReport(fn func(report *Report)) {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	fn(s.report)
}

func (s *Shared) SetReport(report *Report) {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	s.report = report
}

func (s *Shared) Settings() jsonv.Value { return s.settings.get() }

func (s *Shared) SetSettings(settings jsonv.Value) { s.settings.set(settings) }

// takeSetting is `settings[key].take()`: the value, leaving null in its place.
func (s *Shared) takeSetting(key string) jsonv.Value {
	var value jsonv.Value
	s.settings.update(func(settings *jsonv.Value) {
		if *settings == nil {
			*settings = jsonv.Obj(key, nil)
		} else if object, ok := (*settings).(*jsonv.Object); ok {
			value, _ = object.Get(key)
			object.Set(key, nil)
		}
	})
	return value
}

func (s *Shared) Connection() Connection { return s.connection.get() }

func (s *Shared) SetConnection(connection Connection) { s.connection.set(connection) }

func (s *Shared) BotNames() []string { return append([]string(nil), s.botNames.get()...) }

func (s *Shared) SetBotNames(names []string) {
	s.botNames.set(append([]string(nil), names...))
	s.namesVersion.Add(1)
}

// AddBotName adds a name unless it is there.
func (s *Shared) AddBotName(name string) {
	s.botNames.update(func(names *[]string) {
		if !slices.Contains(*names, name) {
			*names = append(*names, name)
		}
	})
	s.namesVersion.Add(1)
}

func (s *Shared) Allow() []string { return append([]string(nil), s.allow.get()...) }

func (s *Shared) SetAllow(allow []string) { s.allow.set(append([]string(nil), allow...)) }

// HUD is the HUD entries by name, sorted by name.
func (s *Shared) HUD() *jsonv.Object {
	out := jsonv.NewObject()
	s.hud.read(func(hud map[string]jsonv.Value) {
		for _, name := range slices.Sorted(maps.Keys(hud)) {
			out.Set(name, hud[name])
		}
	})
	return out
}

func (s *Shared) KV(key string) (jsonv.Value, bool) {
	var value jsonv.Value
	var ok bool
	s.kv.read(func(kv map[string]jsonv.Value) { value, ok = kv[key] })
	return value, ok
}

func (s *Shared) Log(bot, kind, text string) {
	seq := s.logSeq.Add(1)
	at := time.Now().UnixMilli()
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if len(s.log) >= logKept {
		s.log = slices.Delete(s.log, 0, 1)
	}
	s.log = append(s.log, LogLine{Seq: seq, At: at, Bot: bot, Kind: kind, Text: text})
}

// LogSince is the log lines after since, at most limit, optionally for one bot or one kind ("" for any).
func (s *Shared) LogSince(since uint64, limit int, bot, kind *string) []LogLine {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	var out []LogLine
	for _, line := range s.log {
		if line.Seq <= since || (bot != nil && line.Bot != *bot) || (kind != nil && line.Kind != *kind) {
			continue
		}
		out = append(out, line)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (s *Shared) printLine(stream io.Writer, text string) {
	if stream == nil {
		return
	}
	fmt.Fprintln(stream, text)
}

// RtMsg is a message to a runtime: CallMsg or StopMsg.
type RtMsg interface {
	isRtMsg()
}

// CallMsg calls `globalThis[Function](Argument, replyId)`; the script answers with `__azaleajs.reply`.
type CallMsg struct {
	Function string
	Argument jsonv.Value
	Reply    chan<- CallResult
}

type StopMsg struct{}

func (CallMsg) isRtMsg() {}
func (StopMsg) isRtMsg() {}

// CallResult is a call's answer: Value, or Err with the script's error text.
type CallResult struct {
	Value jsonv.Value
	Err   error
}

type RuntimeHandle struct {
	control *mailbox[RtMsg]
	done    chan struct{}
}

func (r RuntimeHandle) Send(message RtMsg) {
	r.control.Send(message)
}

// Host is the pool of runtimes.
type Host struct {
	Shared   *Shared
	Runtimes []RuntimeHandle
	stopOnce sync.Once
}

type HostConfig struct {
	Threads    int
	ScriptDirs []string
	Cwd        string
	Scenario   string
	Game       GameData
	Bedrock    Bedrock
	Diag       Diag
	// Stdout and Stderr take script output (console.log); nil is the process's.
	Stdout io.Writer
	Stderr io.Writer
}

func StartHost(engine Engine, config HostConfig) (*Host, error) {
	return StartHostWith([]Engine{engine}, config)
}

const startTimeout = 30 * time.Second

// StartHostWith is a host over several engines; runtime i uses engine i % len(engines).
func StartHostWith(engines []Engine, config HostConfig) (*Host, error) {
	if len(engines) == 0 {
		return nil, errors.New("a host needs an engine")
	}
	threads := max(config.Threads, 1)
	shared := &Shared{
		Engine:  engines[0],
		Engines: engines,
		Game:    config.Game,
		Bedrock: config.Bedrock,
		Diag:    config.Diag,
		report:  NewReport(config.Scenario),
		Dirs:    NewScriptDirs(config.ScriptDirs),
		Cwd:     config.Cwd,
		Load:    make([]atomic.Uint64, threads),
		Stdout:  config.Stdout,
		Stderr:  config.Stderr,
	}
	shared.settings.value = jsonv.NewObject()
	shared.connection.value = DefaultConnection()
	shared.hud.value = map[string]jsonv.Value{}
	shared.kv.value = map[string]jsonv.Value{}
	shared.ExitCode.Store(-1)
	if shared.Game == nil {
		shared.Game = NoGameData{}
	}
	if shared.Stdout == nil {
		shared.Stdout = os.Stdout
	}
	if shared.Stderr == nil {
		shared.Stderr = os.Stderr
	}
	host := &Host{Shared: shared}
	readies := make([]chan error, threads)
	for index := range threads {
		control := newMailbox[RtMsg]()
		ready := make(chan error, 1)
		done := make(chan struct{})
		host.Runtimes = append(host.Runtimes, RuntimeHandle{control: control, done: done})
		readies[index] = ready
		go func() {
			defer close(done)
			defer osthread.Own(fmt.Sprintf("azaleajs-js-%d", index))()
			runtimeMain(index, shared, control, ready)
		}()
	}
	for index, ready := range readies {
		select {
		case err := <-ready:
			if err != nil {
				host.Stop()
				return nil, fmt.Errorf("runtime %d did not start: %w", index, err)
			}
		case <-time.After(startTimeout):
			host.Stop()
			return nil, fmt.Errorf("runtime %d did not start within 30 s", index)
		}
	}
	return host, nil
}

// Call calls a global function on one runtime and waits for its answer.
func (h *Host) Call(runtime int, function string, argument jsonv.Value, timeout time.Duration) (jsonv.Value, error) {
	answer, err := h.CallAsync(runtime, function, argument)
	if err != nil {
		return nil, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-answer:
		return result.Value, result.Err
	case <-timer.C:
		return nil, fmt.Errorf("%s did not answer within %d s", function, int64(timeout.Seconds()))
	}
}

// CallAsync calls a global function on one runtime; the answer arrives on the returned channel.
func (h *Host) CallAsync(runtime int, function string, argument jsonv.Value) (<-chan CallResult, error) {
	if runtime < 0 || runtime >= len(h.Runtimes) {
		return nil, fmt.Errorf("no runtime %d", runtime)
	}
	handle := h.Runtimes[runtime]
	select {
	case <-handle.done:
		return nil, fmt.Errorf("runtime %d has stopped", runtime)
	default:
	}
	answer := make(chan CallResult, 1)
	handle.Send(CallMsg{Function: function, Argument: argument, Reply: answer})
	return answer, nil
}

// SetSprint turns sprint on or off for a run: every engine's gate, the stats, and every runtime's script clock.
func (h *Host) SetSprint(on bool) error {
	for _, engine := range h.Shared.Engines {
		engine.Sprint().SetOn(on)
	}
	h.Shared.Engine.Stats().SetSprinting(on)
	for index := range h.Runtimes {
		if _, err := h.Call(index, "__azaleajs_setSprint", jsonv.Obj("on", on), 30*time.Second); err != nil {
			return err
		}
	}
	return nil
}

// Stop stops every runtime and waits for them (each disconnects the bots it still has).
func (h *Host) Stop() {
	h.stopOnce.Do(func() {
		for _, runtime := range h.Runtimes {
			runtime.Send(StopMsg{})
		}
		for _, runtime := range h.Runtimes {
			<-runtime.done
		}
	})
}

// NoGameData is the game data of a host given none: empty registries, no tool table, no jar.
type NoGameData struct{}

func (NoGameData) RegistryJSON() string {
	return `{"version":"","protocol":0,"blocks":[],"items":[],"foods":[],"entities":[]}`
}
func (NoGameData) MiningJSON(string) jsonv.Value { return nil }
func (NoGameData) StateInfo(uint32) jsonv.Value  { return nil }
func (NoGameData) SetClassTable(_, _, _ []uint16) (uint64, error) {
	return 0, errors.New("no class table in this build")
}
func (NoGameData) ClassTable() (ClassTable, bool) { return ClassTable{}, false }
func (NoGameData) Query(what string, _ jsonv.Value) (jsonv.Value, error) {
	return nil, fmt.Errorf("no game data for %s", what)
}
