// Package mcp is `azaleajs mcp`: an MCP server over stdio (newline-delimited JSON-RPC 2.0).
//
// What an agent does with it:
//   - drive players by hand (`mc_*`, DrivenPlayer: keys, mouse, look, chat, windows, dialogs, a CPU screenshot);
//   - work with scripts: list and read the bundled ones (worked examples of common use cases), copy one into its own
//     scripts folder, change it, write new ones, delete them (`script_*`); every run loads them fresh;
//   - start bots that run an archetype, a mix, a scenario or its own script against a server, watch them
//     (`bots_status`, `bots_logs`), read the report, stop them (`bots_*`);
//   - look into a run: its metrics, the path finder, and the GOAP brains (`metrics_snapshot`, `pathfinder_stats`,
//     `goap_scripts`, `bot_*`).
//
// Every answer is a text content block (JSON for structured answers); a failure is a tool error with the message. An
// unknown tool is JSON-RPC error -32602. The players and runs connect to `--server` (else AZALEAJS_SERVER, else
// localhost:25565). `run --mcp-port N` serves the same tools over TCP on the live run (ServeTCP), and the scripts
// folder is watched: an edited script reloads into the running GOAP brains unless `--no-watch`.
//
// The stdio server sleeps until the first `tools/call`: `initialize` and `tools/list` make no scripts folder and start
// no watcher or engine, since an agent it is registered with (`mcp install`) starts one every session.
package mcp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/cli/jsonc"
	"azaleajs/internal/cli/update"
	"azaleajs/internal/cli/watch"
	"azaleajs/internal/client"
	"azaleajs/internal/engine"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
)

const toolTimeout = 150 * time.Second

func displaySeconds(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// field is `input.get(key)`: the value and whether the object has the key at all.
func field(input jsonv.Value, key string) (jsonv.Value, bool) {
	object, ok := input.(*jsonv.Object)
	if !ok || object == nil {
		return nil, false
	}
	return object.Get(key)
}

func stringField(input jsonv.Value, key string) (string, bool) {
	return jsonv.AsString(jsonv.Get(input, key))
}

func toolConnection(defaults common.ConnectArgs, input jsonv.Value) (common.ConnectArgs, error) {
	connect := defaults
	if edition, ok := field(input, "edition"); ok {
		text, isText := jsonv.AsString(edition)
		switch {
		case isText && text == "java":
			connect.Edition = common.EditionJava
		case isText && text == "bedrock":
			connect.Edition = common.EditionBedrock
		default:
			return connect, errors.New("expected java or bedrock")
		}
		if connect.Edition != defaults.Edition {
			connect.Server = nil
		}
	}
	if server, ok := stringField(input, "server"); ok {
		connect.Server = &server
	}
	if path, ok := stringField(input, "bedrock_assets"); ok {
		connect.BedrockAssets = &path
	}
	return connect, nil
}

type outcome struct {
	value *js.RunOutcome
	err   string
}

type runHandle struct {
	host    *js.Host
	started *common.Started
	// thread is closed when the run's goroutine ends; nil once settled, and for the live run of `run --mcp-port`.
	thread      chan struct{}
	result      *js.RunOutcome
	resultErr   string
	outcome     *outcome
	begun       time.Time
	description string
}

type liveHosts struct {
	mu    sync.Mutex
	hosts []*js.Host
}

func (l *liveHosts) add(host *js.Host) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hosts = append(l.hosts, host)
}

func (l *liveHosts) list() []*js.Host {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]*js.Host(nil), l.hosts...)
}

type server struct {
	connect common.ConnectArgs
	scripts string
	threads int
	driver  *common.Started
	runs    map[uint32]*runHandle
	nextRun uint32
	live    *liveHosts
	// asleep: until the first tool call, scripts is as it was given, and nothing was made or started for it.
	asleep  bool
	watch   bool
	watcher *watch.Watcher
}

func newServer(connect common.ConnectArgs, scripts string, threads int) *server {
	return &server{connect: connect, scripts: scripts, threads: threads, runs: map[uint32]*runHandle{}, nextRun: 1,
		live: &liveHosts{}}
}

func asleepServer(connect common.ConnectArgs, scripts string, threads int, watching bool) *server {
	s := newServer(connect, scripts, threads)
	s.asleep = true
	s.watch = watching
	return s
}

func (s *server) wake() error {
	if !s.asleep {
		return nil
	}
	if err := createDirAll(s.scripts); err != nil {
		return fmt.Errorf("creating the scripts folder %s: %w", s.scripts, err)
	}
	resolved, err := common.Canonicalize(s.scripts)
	if err != nil {
		return err
	}
	s.scripts = resolved
	if s.watch {
		live := s.live
		s.watcher = watch.Watch([]string{s.scripts}, func(changes watch.Changes) { reloadLive(live, changes) })
	}
	s.asleep = false
	return nil
}

// startHost starts a host on the scripts folder that captures the console, connected as connect unless it is nil.
func (s *server) startHost(threads int, connect *common.ConnectArgs) (*common.Started, error) {
	started, err := common.Start(threads, []string{s.scripts}, s.scripts, nil)
	if err != nil {
		return nil, err
	}
	started.Host.Shared.CaptureConsole.Store(true)
	if connect != nil {
		connection, err := common.Connection(*connect)
		if err != nil {
			started.Close()
			return nil, err
		}
		started.Host.Shared.SetConnection(connection)
	}
	return started, nil
}

func (s *server) driverHost() (*js.Host, error) {
	if s.driver == nil {
		started, err := s.startHost(1, &s.connect)
		if err != nil {
			return nil, err
		}
		host := started.Host
		host.Shared.SetSettings(common.Settings(nil, false))
		if _, err := host.Call(0, "__azaleajs_import", jsonv.Obj("specifier", "azaleajs:mc"), toolTimeout); err != nil {
			started.Close()
			return nil, err
		}
		s.driver = started
	}
	return s.driver.Host, nil
}

// runID is the run a tool names (`run`), else the newest.
func (s *server) runID(input jsonv.Value) (uint32, error) {
	given, ok := field(input, "run")
	if !ok || given == nil {
		if len(s.runs) == 0 {
			return 0, errors.New("no run yet; start one with bots_run")
		}
		return slices.Max(slices.Collect(maps.Keys(s.runs))), nil
	}
	if id, ok := jsonv.AsU64(given); ok && id <= math.MaxUint32 {
		if _, exists := s.runs[uint32(id)]; exists {
			return uint32(id), nil
		}
	}
	return 0, fmt.Errorf("no run %s", jsonv.Display(given))
}

func (s *server) runEntry(input jsonv.Value) (uint32, *runHandle, error) {
	id, err := s.runID(input)
	return id, s.runs[id], err
}

func secondsDuration(seconds float64) time.Duration {
	return time.Duration(math.Round(seconds * 1e9))
}

func (s *server) startRun(input jsonv.Value) (uint32, error) {
	seconds, hasSeconds := jsonv.AsF64(jsonv.Get(input, "seconds"))
	if hasSeconds && !(seconds >= 1 && seconds <= runSecondsMax) {
		return 0, fmt.Errorf("seconds is 1 to %s", displaySeconds(runSecondsMax))
	}
	var ramp *js.Ramp
	if text, ok := stringField(input, "ramp"); ok {
		parsed, err := common.ParseRamp(text)
		if err != nil {
			return 0, errors.New(err.Error())
		}
		ramp = &parsed
	}
	hold, hasHold := jsonv.AsF64(jsonv.Get(input, "hold_seconds"))
	if hasHold && !(hold >= 0 && hold <= runSecondsMax) {
		return 0, fmt.Errorf("hold_seconds is 0 to %s", displaySeconds(runSecondsMax))
	}
	mix, hasMix := stringField(input, "mix")
	bots, hasBots := stringField(input, "bots")
	if !hasMix && !hasBots {
		return 0, errors.New("give bots (a scenario, an archetype crowd or a script) or mix")
	}
	connect, err := toolConnection(s.connect, input)
	if err != nil {
		return 0, err
	}
	threads := s.threads
	if given, ok := jsonv.AsU64(jsonv.Get(input, "threads")); ok {
		threads = int(min(given, uint64(math.MaxInt32)))
	}
	started, err := s.startHost(min(max(threads, 1), common.ThreadsMax), &connect)
	if err != nil {
		return 0, err
	}
	host := started.Host
	settings := common.Settings(nil, false)
	if options, ok := jsonv.AsObject(jsonv.Get(input, "options")); ok {
		target, _ := jsonv.AsObject(jsonv.Get(settings, "options"))
		for _, key := range options.Keys() {
			value, _ := options.Get(key)
			target.Set(key, jsonv.Clone(value))
		}
	}
	host.Shared.SetSettings(settings)
	spec := js.DefaultRunSpec()
	if hasBots {
		spec.Spec = &bots
	}
	if hasMix {
		spec.Mix = &mix
	}
	if count, ok := jsonv.AsU64(jsonv.Get(input, "count")); ok {
		value := int(min(count, uint64(math.MaxInt)))
		spec.Count = &value
	} else if hasMix {
		one := 1
		spec.Count = &one
	}
	// Without seconds: the scenario's duration, else 60 s of play; with a ramp (this one or the scenario's) the
	// scenario's limit, else none but the hour.
	if hasSeconds {
		duration := secondsDuration(seconds)
		spec.Duration = &duration
	}
	spec.Ramp = ramp
	if hasHold {
		duration := secondsDuration(hold)
		spec.Hold = &duration
	}
	limit := secondsDuration(runSecondsMax)
	spec.Limit = &limit
	if rate, ok := jsonv.AsF64(jsonv.Get(input, "join_rate")); ok && rate > 0 {
		spec.JoinRate = &rate
	}
	if sprint, ok := jsonv.AsBool(jsonv.Get(input, "sprint")); ok {
		spec.Sprint = &sprint
	}
	spec.Progress = false
	description := mix
	if hasBots {
		description = bots
	}
	s.live.add(host)
	handle := &runHandle{host: host, started: started, thread: make(chan struct{}), description: description}
	go func() {
		defer close(handle.thread)
		defer func() {
			if recover() != nil {
				handle.result, handle.resultErr = nil, "the run panicked"
			}
		}()
		result, err := js.Run(host, spec, func(line string) { host.Shared.Log("", "run", line) })
		if err != nil {
			handle.resultErr = err.Error()
			return
		}
		handle.result = result
	}()
	id := s.nextRun
	s.nextRun++
	handle.begun = time.Now()
	s.runs[id] = handle
	return id, nil
}

func settle(handle *runHandle) {
	if handle.outcome != nil || handle.thread == nil {
		return
	}
	select {
	case <-handle.thread:
	default:
		return
	}
	handle.thread = nil
	if handle.result != nil {
		handle.outcome = &outcome{value: handle.result}
	} else {
		handle.outcome = &outcome{err: handle.resultErr}
	}
}

func runState(handle *runHandle) string {
	settle(handle)
	switch {
	case handle.outcome == nil && (handle.thread != nil || !handle.host.Shared.Stopping.Load()):
		// A run served by `run --mcp-port` has no thread here: it runs until it stops.
		return "running"
	case handle.outcome == nil:
		return "stopped"
	case handle.outcome.value != nil && handle.outcome.value.Passed:
		return "passed"
	case handle.outcome.value != nil:
		return "failed"
	default:
		return "broken"
	}
}

func botStatuses(host *js.Host) []jsonv.Value {
	out := []jsonv.Value{}
	for index := range host.Runtimes {
		answer, err := host.Call(index, "__azaleajs_botStatus", jsonv.NewObject(), 10*time.Second)
		if list, ok := answer.([]jsonv.Value); err == nil && ok {
			out = append(out, list...)
		}
	}
	return out
}

// goapCall is a GOAP tool, answered by the runtime whose brain has the bot (azaleajs:goap's `__azaleajs_goapTool`;
// null from a runtime without it).
func (s *server) goapCall(name string, input jsonv.Value) (jsonv.Value, error) {
	id, err := s.runID(input)
	if err != nil {
		return nil, err
	}
	host := s.runs[id].host
	timeout := 10 * time.Second
	if name == "goap_scripts" {
		name = "script_goals"
	}
	for index := range host.Runtimes {
		// A run without GOAP bots has not loaded azaleajs:goap; loading it (once, cached) lets it answer anyway.
		if _, err := host.Call(index, "__azaleajs_import", jsonv.Obj("specifier", "azaleajs:goap"), timeout); err != nil {
			return nil, err
		}
		answer, err := host.Call(index, "__azaleajs_goapTool", jsonv.Obj("tool", name, "input", jsonv.Clone(input)), timeout)
		if err != nil {
			return nil, err
		}
		if answer != nil {
			return answer, nil
		}
	}
	username, _ := stringField(input, "username")
	return nil, fmt.Errorf("no GOAP bot %s in run %d", username, id)
}

type unknownTool struct {
	name string
}

func (u *unknownTool) Error() string { return "unknown tool: " + u.name }

func textResult(value jsonv.Value) jsonv.Value {
	text, ok := value.(string)
	if !ok {
		text = jsonv.MarshalPretty(value)
	}
	return jsonv.Obj("content", []jsonv.Value{jsonv.Obj("type", "text", "text", text)}, "isError", false)
}

func errorResult(message string) jsonv.Value {
	return jsonv.Obj("content", []jsonv.Value{jsonv.Obj("type", "text", "text", message)}, "isError", true)
}

func (s *server) call(name string, input jsonv.Value) (jsonv.Value, error) {
	if !knownTool(name) {
		return nil, &unknownTool{name: name}
	}
	if err := s.wake(); err != nil {
		return nil, err
	}
	value, err := s.callTool(name, input)
	if err != nil {
		return nil, err
	}
	_, hasContent := field(value, "content")
	_, hasError := field(value, "isError")
	if hasContent && hasError {
		return value, nil
	}
	return textResult(value), nil
}

func (s *server) callMc(name string, input jsonv.Value) (jsonv.Value, error) {
	args := jsonv.Clone(input)
	if name == "mc_record_start" {
		object, ok := args.(*jsonv.Object)
		if !ok {
			object = jsonv.NewObject()
			args = object
		}
		object.Set("path", fmt.Sprintf(".azaleajs/media/bedrock-%d.mp4", time.Now().UnixNano()))
	}
	var launch *js.Connection
	if name == "mc_launch" {
		connect, err := toolConnection(s.connect, input)
		if err != nil {
			return nil, err
		}
		connection, err := common.Connection(connect)
		if err != nil {
			return nil, err
		}
		launch = &connection
	}
	driver, err := s.driverHost()
	if err != nil {
		return nil, err
	}
	// Only spawning reads the route. Existing players retain their own backend.
	var prior js.Connection
	if launch != nil {
		prior = driver.Shared.Connection()
		driver.Shared.SetConnection(*launch)
	}
	value, err := driver.Call(0, "__azaleajs_mc", jsonv.Obj("tool", name, "input", args), toolTimeout)
	if launch != nil {
		driver.Shared.SetConnection(prior)
	}
	if err != nil {
		return nil, err
	}
	if pngs, ok := jsonv.AsArray(jsonv.Get(value, "pngs")); ok {
		text, _ := stringField(value, "text")
		content := []jsonv.Value{jsonv.Obj("type", "text", "text", text)}
		for _, png := range pngs {
			content = append(content, jsonv.Obj("type", "image", "data", png, "mimeType", "image/png"))
		}
		return jsonv.Obj("content", content, "isError", false), nil
	}
	return value, nil
}

func (s *server) callTool(name string, input jsonv.Value) (jsonv.Value, error) {
	if strings.HasPrefix(name, "mc_") {
		return s.callMc(name, input)
	}
	switch name {
	case "bots_list":
		started, err := s.startHost(1, nil)
		if err != nil {
			return nil, err
		}
		defer started.Close()
		started.Host.Shared.SetSettings(common.Settings(nil, false))
		if err := js.Prepare(started.Host); err != nil {
			return nil, err
		}
		return started.Host.Call(0, "__azaleajs_catalog", jsonv.NewObject(), toolTimeout)
	case "bots_run":
		id, err := s.startRun(input)
		if err != nil {
			return nil, err
		}
		return jsonv.Obj("run", jsonv.Uint(uint64(id)), "state", "running", "next",
			"bots_status / bots_logs to watch it, bots_stop to end it early, bots_report for the result"), nil
	case "bots_play":
		return s.play(input)
	case "bots_status":
		id, handle, err := s.runEntry(input)
		if err != nil {
			return nil, err
		}
		state := runState(handle)
		var report *jsonv.Object
		allow := handle.host.Shared.Allow()
		handle.host.Shared.WithReport(func(r *js.Report) { report = r.ToJSON(allow) })
		bots := []jsonv.Value{}
		if state == "running" {
			bots = botStatuses(handle.host)
		}
		var failure jsonv.Value
		if handle.outcome != nil && handle.outcome.value == nil {
			failure = handle.outcome.err
		}
		return jsonv.Obj(
			"run", jsonv.Uint(uint64(id)),
			"bots", handle.description,
			"state", state,
			"seconds", jsonv.Uint(uint64(time.Since(handle.begun)/time.Second)),
			"online", jsonv.Uint(handle.host.Shared.Engine.Stats().Get("online")),
			"botStatus", bots,
			"counters", jsonv.Get(report, "counters"),
			"problems", jsonv.Get(report, "problems"),
			"error", failure,
		), nil
	case "bots_logs":
		id, handle, err := s.runEntry(input)
		if err != nil {
			return nil, err
		}
		since, ok := jsonv.AsU64(jsonv.Get(input, "since"))
		if !ok {
			since = 0
		}
		limit, ok := jsonv.AsU64(jsonv.Get(input, "limit"))
		if !ok {
			limit = 100
		}
		var bot, kind *string
		if text, ok := stringField(input, "bot"); ok {
			bot = &text
		}
		if text, ok := stringField(input, "kind"); ok {
			kind = &text
		}
		lines := handle.host.Shared.LogSince(since, int(min(limit, uint64(math.MaxInt))), bot, kind)
		next := since
		out := make([]jsonv.Value, len(lines))
		for index, line := range lines {
			out[index] = line.JSON()
			next = line.Seq
		}
		return jsonv.Obj("run", jsonv.Uint(uint64(id)), "lines", out, "next", jsonv.Uint(next)), nil
	case "bots_report":
		id, handle, err := s.runEntry(input)
		if err != nil {
			return nil, err
		}
		return report(id, handle), nil
	case "bots_stop":
		id, handle, err := s.runEntry(input)
		if err != nil {
			return nil, err
		}
		handle.host.Shared.Stopping.Store(true)
		limit := time.Now().Add(90 * time.Second)
		for handle.thread != nil && runState(handle) == "running" && time.Now().Before(limit) {
			time.Sleep(200 * time.Millisecond)
		}
		return report(id, handle), nil
	case "bots_runs":
		list := []jsonv.Value{}
		for _, id := range slices.Sorted(maps.Keys(s.runs)) {
			handle := s.runs[id]
			state := runState(handle)
			list = append(list, jsonv.Obj("run", jsonv.Uint(uint64(id)), "bots", handle.description, "state", state,
				"seconds", jsonv.Uint(uint64(time.Since(handle.begun)/time.Second))))
		}
		return list, nil
	case "script_list":
		if info, err := os.Stat(s.scripts); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("scripts folder does not exist: %s", s.scripts)
		}
		var names []string
		listFiles(s.scripts, s.scripts, &names)
		slices.Sort(names)
		return strs(names...), nil
	case "script_bundled":
		return scriptBundled(), nil
	case "script_read":
		name, _ := stringField(input, "name")
		if strings.HasPrefix(name, "azaleajs:") {
			if path, ok := js.BundledPath(name); ok {
				if _, source, ok := js.BundledSource(path); ok {
					return source, nil
				}
			}
			return "script not found: " + name, nil
		}
		path, err := s.scriptsPath(name)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil || !utf8.Valid(data) {
			return "script not found: " + name, nil
		}
		return string(data), nil
	case "script_write":
		name, _ := stringField(input, "name")
		content, _ := stringField(input, "content")
		extended := false
		for _, extension := range []string{".ts", ".mts", ".js", ".mjs", ".json"} {
			extended = extended || strings.HasSuffix(name, extension)
		}
		if !extended {
			name += ".ts"
		}
		path, err := s.scriptsPath(name)
		if err != nil {
			return nil, err
		}
		if parent, ok := parentOf(path); ok {
			if err := createDirAll(parent); err != nil {
				return nil, err
			}
		}
		temporary := path + ".tmp"
		if err := writeFile(temporary, content); err != nil {
			return nil, err
		}
		if err := rename(temporary, path); err != nil {
			return nil, err
		}
		return fmt.Sprintf("wrote %s (%d chars)", name, len(utf16.Encode([]rune(content)))), nil
	case "script_copy":
		from, ok := stringField(input, "from")
		if !ok {
			return nil, errors.New("from")
		}
		path, ok := js.BundledPath(from)
		if !ok {
			return nil, errors.New("from is an azaleajs: specifier")
		}
		file, source, ok := js.BundledSource(path)
		if !ok {
			return nil, fmt.Errorf("no bundled %s", from)
		}
		target := file
		if to, ok := stringField(input, "to"); ok {
			target = to
		}
		destination, err := s.scriptsPath(target)
		if err != nil {
			return nil, err
		}
		if parent, ok := parentOf(destination); ok {
			if err := createDirAll(parent); err != nil {
				return nil, err
			}
		}
		if err := writeFile(destination, source); err != nil {
			return nil, err
		}
		note := "change its static id so it does not replace the bundled archetype, unless that is what you want"
		if _, given := field(input, "to"); !given {
			note = fmt.Sprintf("this file now overrides %s in every run", from)
		}
		return jsonv.Obj("copied", from, "to", destination, "note", note), nil
	case "script_delete":
		name, _ := stringField(input, "name")
		path, err := s.scriptsPath(name)
		if err != nil {
			return nil, err
		}
		if removeFile(path) != nil {
			return "not found: " + name, nil
		}
		return "deleted " + name, nil
	case "script_check":
		name, ok := stringField(input, "name")
		if !ok {
			return nil, errors.New("name")
		}
		specifier := name
		if !strings.HasPrefix(name, "azaleajs:") {
			path, err := s.scriptsPath(name)
			if err != nil {
				return nil, err
			}
			specifier = path
		}
		started, err := s.startHost(1, &s.connect)
		if err != nil {
			return nil, err
		}
		defer started.Close()
		exports, err := started.Host.Call(0, "__azaleajs_import", jsonv.Obj("specifier", specifier), toolTimeout)
		if err != nil {
			return jsonv.Obj("ok", false, "error", err.Error()), nil
		}
		return jsonv.Obj("ok", true, "exports", exports), nil
	case "types_snapshot":
		_, text, ok := js.BundledSource("types/azaleajs.d.ts")
		if !ok {
			return nil, errors.New("no bundled types")
		}
		return text, nil
	case "metrics_snapshot":
		id, err := s.runID(input)
		if err != nil {
			return nil, err
		}
		stats, err := engineStats(s.runs[id].host)
		if err != nil {
			return nil, err
		}
		return metricsJSON(id, engine.MetricsOf(stats)), nil
	case "pathfinder_stats":
		id, err := s.runID(input)
		if err != nil {
			return nil, err
		}
		return pathfinderStats(s.runs[id].host)
	case "goap_scripts", "bot_facts", "bot_goals", "bot_actions", "bot_current", "bot_set_goal", "bot_clear_goal",
		"bot_path_to", "bot_cancel", "bot_predicates":
		return s.goapCall(name, input)
	}
	return nil, &unknownTool{name: name}
}

func scriptBundled() jsonv.Value {
	bundled := []jsonv.Value{}
	for _, folder := range []string{"azaleajs", "archetypes", "scenarios", "goals", "reactions", "classes", "examples", "types"} {
		for _, script := range js.BundledFolder(folder) {
			specifier := "azaleajs:" + script.Path
			if folder == "azaleajs" {
				rest := script.Path
				for strings.HasPrefix(rest, "azaleajs/") {
					rest = rest[len("azaleajs/"):]
				}
				specifier = "azaleajs:" + rest
			}
			var parts []string
			for _, line := range rustLines(script.Source) {
				if !strings.HasPrefix(line, "//") {
					break
				}
				for strings.HasPrefix(line, "//") {
					line = line[2:]
				}
				parts = append(parts, strings.TrimSpace(line))
			}
			summary := []rune(strings.Join(parts, " "))
			if len(summary) > 240 {
				summary = summary[:240]
			}
			bundled = append(bundled, jsonv.Obj("name", specifier, "about", string(summary)))
		}
	}
	return bundled
}

// rustLines is str::lines: split at `\n`, a `\r` before it dropped, no empty last line.
func rustLines(text string) []string {
	var out []string
	for text != "" {
		line, rest, found := strings.Cut(text, "\n")
		if found {
			line = strings.TrimSuffix(line, "\r")
		}
		out = append(out, line)
		text = rest
	}
	return out
}

func engineStats(host *js.Host) (*engine.Stats, error) {
	if e, ok := host.Shared.Engine.(*engine.Engine); ok {
		return e.EngineStats(), nil
	}
	return nil, errors.New("this run has no engine stats")
}

func optionalFloat(value *float64) jsonv.Value {
	if value == nil {
		return nil
	}
	return jsonv.Float(*value)
}

func metricsJSON(id uint32, metrics engine.Metrics) jsonv.Value {
	latency := func(times js.JoinTimes) *jsonv.Object {
		return jsonv.Obj("p99", jsonv.Uint(times.P99Ms), "avg", jsonv.Uint(times.AvgMs), "max", jsonv.Uint(times.MaxMs))
	}
	return jsonv.Obj(
		"run", jsonv.Uint(uint64(id)),
		"in_play", jsonv.Uint(metrics.InPlay),
		"connect_attempts", jsonv.Uint(metrics.ConnectAttempts),
		"logins", jsonv.Uint(metrics.LoginsCompleted),
		"spawns", jsonv.Uint(metrics.Spawns),
		"disconnects", jsonv.Uint(metrics.Disconnects),
		"reconnects", jsonv.Uint(metrics.Reconnects),
		"kicks", jsonv.Uint(metrics.Kicks),
		"errors", jsonv.Uint(metrics.Errors),
		"position_packets", jsonv.Uint(metrics.PositionPacketsSent),
		"pathfinder", jsonv.Obj("searches", jsonv.Uint(metrics.PathfinderInvocations), "failures", jsonv.Uint(metrics.PathfinderFailures)),
		"planner", jsonv.Obj("searches", jsonv.Uint(metrics.PlannerInvocations), "failures", jsonv.Uint(metrics.PlannerFailures)),
		"place_attempts", jsonv.Uint(metrics.PlaceAttempts),
		"break_attempts", jsonv.Uint(metrics.BreakAttempts),
		"login_ms", latency(metrics.Login),
		"path_ms", latency(metrics.Path),
		"plan_ms", latency(metrics.Plan),
		"kicks_by_reason", jsonv.Obj("timeout", jsonv.Uint(metrics.KicksTimeout), "refused", jsonv.Uint(metrics.KicksRefused),
			"other", jsonv.Uint(metrics.KicksOther)),
		"ticks_given_up", jsonv.Uint(metrics.TicksGivenUp),
		"recent", jsonv.Obj(
			"server_tps", optionalFloat(metrics.ServerTPS),
			"rtt_ms", jsonv.Obj("p50", optionalFloat(metrics.RTTP50Ms), "p99", optionalFloat(metrics.RTTP99Ms)),
			"ack_ms", jsonv.Obj("p50", optionalFloat(metrics.AckP50Ms), "p99", optionalFloat(metrics.AckP99Ms)),
			"client_tick_p99_ms", optionalFloat(metrics.ClientTickP99Ms),
			"cpu_percent", jsonv.Float(metrics.CPUPercent),
		),
		"rss_mb", jsonv.Uint(metrics.RSSMB),
	)
}

// pathfinderStats is the path finder's searches under way and its totals.
func pathfinderStats(host *js.Host) (jsonv.Value, error) {
	stats, err := engineStats(host)
	if err != nil {
		return nil, err
	}
	var inFlight uint64
	for _, each := range host.Shared.Engines {
		e, ok := each.(*engine.Engine)
		if !ok {
			continue
		}
		for _, bot := range e.Bots() {
			if computing(bot) {
				inFlight++
			}
		}
	}
	return jsonv.Obj(
		"in_flight", jsonv.Uint(inFlight),
		"total_requests", jsonv.Uint(stats.PathRequests.Load()),
		"total_successes", jsonv.Uint(stats.PathsFound.Load()+stats.PathsPartial.Load()),
		"total_failures", jsonv.Uint(stats.PathsNone.Load()),
		"total_cancels", jsonv.Uint(stats.PathCancels.Load()),
	), nil
}

func computing(bot *client.Client) bool {
	finder := bot.Pathfinder()
	return finder != nil && finder.Computing()
}

// play is a run that is waited for: `{ passed, summary, report }` (the report's path, under .azaleajs/reports/), and
// `curve`, the curve's CSV beside it.
func (s *server) play(input jsonv.Value) (jsonv.Value, error) {
	// The run is at most the hour (after the last join started, or with a ramp in all), and the joins on top.
	seconds, ok := jsonv.AsF64(jsonv.Get(input, "seconds"))
	if !ok {
		seconds = runSecondsMax
	}
	id, err := s.startRun(input)
	if err != nil {
		return nil, err
	}
	handle := s.runs[id]
	until := time.Now().Add(secondsDuration(seconds + 120))
	for runState(handle) == "running" && time.Now().Before(until) {
		time.Sleep(200 * time.Millisecond)
	}
	switch {
	case handle.outcome != nil && handle.outcome.value != nil:
		result := handle.outcome.value
		name, ok := jsonv.AsString(jsonv.Get(result.Plan, "name"))
		if !ok {
			name = "run"
		}
		cwd, err := os.Getwd()
		if err != nil {
			return nil, assets.IOError(err)
		}
		path := filepath.Join(cwd, common.ReportPath(nil, name))
		if err := common.WriteReport(path, result.Report); err != nil {
			return nil, err
		}
		curvePath, written, err := common.WriteCurve(path, result.Curve)
		if err != nil {
			return nil, err
		}
		var curve jsonv.Value
		if written {
			curve = curvePath
		}
		return jsonv.Obj("run", jsonv.Uint(uint64(id)), "passed", result.Passed, "summary", result.Summary, "report", path,
			"curve", curve), nil
	case handle.outcome != nil:
		return nil, errors.New(handle.outcome.err)
	}
	return nil, fmt.Errorf("run %d is still going; stop it with bots_stop", id)
}

func report(id uint32, handle *runHandle) jsonv.Value {
	state := runState(handle)
	switch {
	case handle.outcome != nil && handle.outcome.value != nil:
		result := handle.outcome.value
		return jsonv.Obj("run", jsonv.Uint(uint64(id)), "state", state, "summary", result.Summary, "report", result.Report)
	case handle.outcome != nil:
		return jsonv.Obj("run", jsonv.Uint(uint64(id)), "state", state, "error", handle.outcome.err)
	}
	allow := handle.host.Shared.Allow()
	var summary string
	var report *jsonv.Object
	handle.host.Shared.WithReport(func(r *js.Report) {
		summary = r.Summary(allow)
		report = r.ToJSON(allow)
	})
	return jsonv.Obj("run", jsonv.Uint(uint64(id)), "state", state, "summary", summary, "report", report)
}

// handle answers one JSON-RPC message; nil for a notification.
func handle(s *server, message jsonv.Value) jsonv.Value {
	id, hasID := field(message, "id")
	method, _ := stringField(message, "method")
	params := jsonv.Get(message, "params")
	var result, failure jsonv.Value
	switch method {
	case "initialize":
		result = jsonv.Obj(
			"protocolVersion", protocolVersion,
			"capabilities", jsonv.Obj("tools", jsonv.Obj("listChanged", false)),
			"serverInfo", jsonv.Obj("name", "azaleajs", "version", update.Version),
			"instructions", instructions,
		)
	case "ping":
		result = jsonv.NewObject()
	case "tools/list":
		result = jsonv.Obj("tools", tools())
	case "tools/call":
		name, _ := stringField(params, "name")
		arguments, ok := field(params, "arguments")
		if !ok {
			arguments = jsonv.NewObject()
		}
		value, err := s.call(name, arguments)
		var unknown *unknownTool
		switch {
		case err == nil:
			result = value
		case errors.As(err, &unknown):
			failure = jsonv.Obj("code", jsonv.Int(-32602), "message", "unknown tool: "+name)
		default:
			result = errorResult(err.Error())
		}
	default:
		if !hasID {
			return nil
		}
		failure = jsonv.Obj("code", jsonv.Int(-32601), "message", "unknown method: "+method)
	}
	if !hasID {
		return nil
	}
	if failure != nil {
		return jsonv.Obj("jsonrpc", "2.0", "id", id, "error", failure)
	}
	return jsonv.Obj("jsonrpc", "2.0", "id", id, "result", result)
}

type lockedServer struct {
	mu     sync.Mutex
	server *server
}

func (l *lockedServer) handle(message jsonv.Value) jsonv.Value {
	l.mu.Lock()
	defer l.mu.Unlock()
	return handle(l.server, message)
}

var errNotUTF8 = errors.New("stream did not contain valid UTF-8")

// readLine is BufRead::lines' next line: without its `\n` (or `\r\n`); io.EOF when the reader ended.
func readLine(reader *bufio.Reader) (string, error) {
	data, err := reader.ReadBytes('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(data) > 0) {
		if errors.Is(err, io.EOF) {
			return "", io.EOF
		}
		return "", assets.IOError(err)
	}
	data = []byte(strings.TrimSuffix(string(data), "\n"))
	if len(data) > 0 && data[len(data)-1] == '\r' && err == nil {
		data = data[:len(data)-1]
	}
	if !utf8.Valid(data) {
		return "", errNotUTF8
	}
	return string(data), nil
}

// serveLines answers newline-delimited JSON-RPC from reader on writer until the reader ends.
func serveLines(l *lockedServer, reader io.Reader, writer io.Writer) error {
	lines := bufio.NewReader(reader)
	for {
		line, err := readLine(lines)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		var answer jsonv.Value
		message, err := jsonc.Strict(line)
		if err != nil {
			answer = jsonv.Obj("jsonrpc", "2.0", "id", nil, "error",
				jsonv.Obj("code", jsonv.Int(-32700), "message", "parse error: "+err.Error()))
		} else {
			answer = l.handle(message)
		}
		if answer != nil {
			if _, err := io.WriteString(writer, jsonv.Marshal(answer)+"\n"); err != nil {
				return assets.IOError(err)
			}
		}
	}
}

// reloadLive reloads changed scripts into every run that is still going.
func reloadLive(live *liveHosts, changes watch.Changes) {
	for _, host := range live.list() {
		if host.Shared.Stopping.Load() {
			continue
		}
		brains, err := watch.ReloadInto(host, changes)
		if err != nil {
			fmt.Fprintf(os.Stderr, "scripts: reload failed: %v\n", err)
			continue
		}
		fmt.Fprintln(os.Stderr, watch.AppliedLine(changes, brains))
	}
}

// Command is `azaleajs mcp`: the server on stdin and stdout until stdin ends.
func Command(args common.McpArgs) (int, error) {
	// Refuse a missing --email now, not at the first tool call.
	if _, err := common.Connection(args.Connect); err != nil {
		return 0, err
	}
	packs := ""
	if args.ResourcePacks != nil {
		packs = *args.ResourcePacks
	}
	engine.SetTextureSources("", packs)
	// The folder is resolved against the directory the server was started in, whenever it wakes.
	scripts, err := absolute(args.Scripts)
	if err != nil {
		return 0, err
	}
	threads := min(max(args.Threads, 1), common.ThreadsMax)
	locked := &lockedServer{server: asleepServer(args.Connect, scripts, threads, !args.NoWatch)}
	if err := serveLines(locked, os.Stdin, os.Stdout); err != nil {
		return 0, err
	}
	locked.mu.Lock()
	defer locked.mu.Unlock()
	for _, handle := range locked.server.runs {
		handle.host.Shared.Stopping.Store(true)
	}
	locked.server.close()
	return 0, nil
}

// close is what dropping the server does: the watcher and the driver stop, and so do the runs nothing runs any more.
func (s *server) close() {
	s.watcher.Stop()
	s.watcher = nil
	if s.driver != nil {
		s.driver.Close()
		s.driver = nil
	}
	for _, handle := range s.runs {
		settle(handle)
		if handle.thread == nil && handle.started != nil {
			handle.started.Close()
			handle.started = nil
		}
	}
}
