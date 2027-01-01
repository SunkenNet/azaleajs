package js

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"azaleajs/internal/js/jsonv"
)

// Arguments as the natives read them: a JavaScript value as the engine hands it over (string, int, float64, bool, nil for
// null, undefinedValue, an object as JSON).

func argument(args []any, index int) any {
	if index < len(args) {
		return args[index]
	}
	return undefinedValue{}
}

func argF64(args []any, index int) float64 {
	switch value := argument(args, index).(type) {
	case int:
		return float64(value)
	case float64:
		return value
	case bool:
		if value {
			return 1
		}
		return 0
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return math.NaN()
		}
		return parsed
	case nil:
		return 0
	}
	return math.NaN()
}

func argString(args []any, index int) string {
	switch value := argument(args, index).(type) {
	case string:
		return value
	case int:
		return strconv.Itoa(value)
	case float64:
		return strconv.FormatFloat(value, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	case nil:
		return "null"
	case undefinedValue:
		return "undefined"
	case objectValue:
		return value.String()
	}
	return fmt.Sprint(argument(args, index))
}

func argOptionalString(args []any, index int) *string {
	switch argument(args, index).(type) {
	case nil, undefinedValue:
		return nil
	}
	text := argString(args, index)
	return &text
}

func argBool(args []any, index int) bool {
	switch value := argument(args, index).(type) {
	case bool:
		return value
	case int:
		return value != 0
	case float64:
		return value != 0 && !math.IsNaN(value)
	case string:
		return value != ""
	case nil, undefinedValue:
		return false
	}
	return true
}

func argJSON(args []any, index int) jsonv.Value {
	return jsonv.ParseOrNull(argString(args, index))
}

// asU64 is Rust's `f64 as u64`: truncated, NaN and negatives 0, saturating.
func asU64(value float64) uint64 {
	switch {
	case math.IsNaN(value) || value <= 0:
		return 0
	case value >= 18446744073709551615:
		return math.MaxUint64
	}
	return uint64(value)
}

// asI32 is Rust's `f64 as i32`.
func asI32(value float64) int32 {
	switch {
	case math.IsNaN(value):
		return 0
	case value <= math.MinInt32:
		return math.MinInt32
	case value >= math.MaxInt32:
		return math.MaxInt32
	}
	return int32(value)
}

var undefined = undefinedValue{}

// void is a native that answers undefined.
func void(fn func(args []any)) func([]any) any {
	return func(args []any) any {
		fn(args)
		return undefined
	}
}

func specFrom(shared *Shared, options jsonv.Value) (BotSpec, error) {
	connection := shared.Connection()
	username, ok := jsonv.AsString(jsonv.Get(options, "username"))
	if !ok {
		return BotSpec{}, fmt.Errorf("createBot needs a username")
	}
	address := connection.Address
	if host, ok := jsonv.AsString(jsonv.Get(options, "host")); ok && (!connection.Bedrock || connection.DefaultAddress) {
		address = host
		if port, ok := jsonv.AsU64(jsonv.Get(options, "port")); ok && (!strings.Contains(host, ":") || strings.HasSuffix(host, "]")) {
			address = host + ":" + strconv.FormatUint(port, 10)
		}
	}
	auth := connection.Auth
	if kind, _ := jsonv.AsString(jsonv.Get(options, "auth")); kind == "microsoft" {
		email, ok := jsonv.AsString(jsonv.Get(options, "email"))
		if !ok {
			email = username
		}
		auth = AuthMicrosoft{Email: email}
	}
	viewDistance := connection.ViewDistance
	if distance, ok := jsonv.AsU64(jsonv.Get(options, "viewDistance")); ok {
		viewDistance = uint8(min(distance, math.MaxUint8))
	}
	simulated, _ := jsonv.AsBool(jsonv.Get(options, "simulated"))
	var handshakeHost *string
	if host, ok := jsonv.AsString(jsonv.Get(options, "handshakeHost")); ok {
		handshakeHost = &host
	}
	assets := connection.BedrockAssets
	if path, ok := jsonv.AsString(jsonv.Get(options, "bedrockAssets")); ok {
		assets = path
	}
	return BotSpec{
		BedrockAssets: assets,
		Username:      username,
		Address:       address,
		Auth:          auth,
		ViewDistance:  viewDistance,
		Simulated:     simulated,
		HandshakeHost: handshakeHost,
	}, nil
}

const scanWrapper = `function (bot, params, out) {
  const result = raw(bot, params, out === undefined || out === null ? 0 : (out.length ?? 0));
  if (result === mark) { raise(); }
  if (typeof result === 'number') { return result; }
  const values = JSON.parse(result);
  for (let index = 0; index < values.length; index++) { out[index] = values[index]; }
  return values.length;
}`

// opWrapper is what a native that fails gets anyway, without gathering its arguments: most calls are ops.
const opWrapper = `function (bot, name, args) {
  const result = raw(bot, name, args);
  if (result === mark) { raise(); }
  return result;
}`

func install(machine *vm, state *rtState, shared *Shared, bots *botMailbox) error {
	index := state.index
	engineOf := func() Engine { return shared.Engines[index%len(shared.Engines)] }
	stats := func() Stats { return shared.Engine.Stats() }
	natives := []nativeFunction{
		{name: "op", wrapper: opWrapper, fn: func(args []any) any {
			bot := BotID(asU64(argF64(args, 0)))
			name := argString(args, 1)
			opArgs := argJSON(args, 2)
			ctl, ok := state.ctls[bot]
			if !ok {
				if name == "disconnect" {
					state.quitBeforeStart[bot] = true
					return "null"
				}
				return machine.fail(fmt.Sprintf("bot %d is not connected (op %s)", bot, name))
			}
			started := time.Now()
			result, err := ctl.Call(name, opArgs)
			if opStatsEnabled() {
				recordOp(name, time.Since(started))
			}
			if err != nil {
				return machine.fail(err.Error())
			}
			switch result := result.(type) {
			case Done:
				return jsonv.Marshal(result.Value)
			case Pending:
				id := state.next()
				state.pendings = append(state.pendings, pendingOp{id: id, bot: bot, poll: result.Poll})
				return jsonv.Marshal(jsonv.Obj("$pending", jsonv.Uint(id)))
			}
			return "null"
		}},
		// The world scan: params [radius, down, up, perClass, rays, darkRange], the answer written into the caller's
		// Int32Array; how many values it wrote, 0 when there is no class table yet or the bot is not in a world.
		{name: "scan", wrapper: scanWrapper, fn: func(args []any) any {
			params := argJSON(args, 1)
			number := func(index int) float64 {
				value, ok := jsonv.AsF64(jsonv.At(params, index))
				if !ok || math.IsNaN(value) {
					return 0
				}
				return value
			}
			scan := ScanParams{
				Radius:    asI32(number(0)),
				Down:      asI32(number(1)),
				Up:        asI32(number(2)),
				PerClass:  int(asU64(number(3))),
				Rays:      int(asU64(number(4))),
				DarkRange: asI32(number(5)),
			}
			ctl, ok := state.ctls[BotID(asU64(argF64(args, 0)))]
			if !ok {
				return 0
			}
			started := time.Now()
			state.scanBuffer = state.scanBuffer[:0]
			if !ctl.Scan(scan, &state.scanBuffer) {
				return 0
			}
			if opStatsEnabled() {
				recordOp("scan", time.Since(started))
			}
			length := int(asU64(argF64(args, 2)))
			if length < len(state.scanBuffer) {
				return machine.fail(fmt.Sprintf("scan needs an Int32Array of %d values", len(state.scanBuffer)))
			}
			return string(jsonv.AppendInts(nil, state.scanBuffer))
		}},
		{name: "spawn", fails: true, fn: func(args []any) any {
			spec, err := specFrom(shared, argJSON(args, 0))
			if err != nil {
				return machine.fail(err.Error())
			}
			engine := engineOf()
			id := shared.Engine.NextBotID()
			bedrock := shared.Connection().Bedrock
			if bedrock {
				if shared.Bedrock == nil {
					return machine.fail("Bedrock is not available in this build")
				}
				ctl, err := shared.Bedrock.Spawn(id, spec, bots, engine.Stats())
				if err != nil {
					return machine.fail(err.Error())
				}
				state.ctls[id] = ctl
			}
			state.names[id] = spec.Username
			shared.Load[index].Add(1)
			shared.Log(spec.Username, "join", spec.Address)
			if !bedrock {
				engine.Spawn(id, spec, bots)
			}
			return float64(id)
		}},
		// Whether any listener is there for a bot's event; what nobody hears isn't handed over.
		{name: "listens", fn: void(func(args []any) {
			bots.listens(BotID(asU64(argF64(args, 0))), argString(args, 1), argBool(args, 2))
		})},
		// A timer on the script clock: virtual in a sprinted run (setTimeout, sleep).
		{name: "timer", fn: func(args []any) any {
			millis := argF64(args, 0)
			id := state.next()
			if state.clock.IsVirtual() {
				state.virtualTimers.Push(state.clock.Millis()+math.Max(millis, 0), id)
			} else {
				state.addWallTimer(millis, id)
			}
			return float64(id)
		}},
		// A timer on the wall clock whatever the run (a real server's join timeout, the stop grace).
		{name: "wallTimer", fn: func(args []any) any {
			id := state.next()
			state.addWallTimer(argF64(args, 0), id)
			return float64(id)
		}},
		{name: "clearTimer", fn: void(func(args []any) { state.cancelled[asU64(argF64(args, 0))] = true })},
		// Milliseconds since the runtime started on the script clock (virtual in a sprinted run).
		{name: "now", fn: func([]any) any { return state.clock.Millis() }},
		// The same on the machine's clock whatever the run: what measurements time.
		{name: "machineNow", fn: func([]any) any { return state.clock.MachineMillis() }},
		// Date.now() in a sprinted run: the date the virtual clock has reached.
		{name: "dateNow", fn: func([]any) any { return state.clock.EpochMillis() }},
		{name: "sprinting", fn: func([]any) any { return state.clock.IsVirtual() }},
		{name: "setSprint", fn: void(func(args []any) { state.clock.SetVirtual(argBool(args, 0)) })},
		{name: "wallNow", fn: func([]any) any { return epochMillis() }},
		{name: "reply", fn: void(func(args []any) {
			id := asU64(argF64(args, 0))
			sender, ok := state.replies[id]
			if !ok {
				return
			}
			delete(state.replies, id)
			text := argString(args, 2)
			value, err := jsonv.Parse(text)
			if err != nil {
				value = text
			}
			if argBool(args, 1) {
				sender <- CallResult{Value: value}
			} else if message, isText := value.(string); isText {
				sender <- CallResult{Err: fmt.Errorf("%s", message)}
			} else {
				sender <- CallResult{Err: fmt.Errorf("%s", jsonv.Marshal(value))}
			}
		})},
		{name: "log", fn: void(func(args []any) {
			shared.Log(argString(args, 0), argString(args, 1), argString(args, 2))
		})},
		{name: "print", fn: void(func(args []any) {
			stream, text := argString(args, 0), argString(args, 1)
			switch {
			case shared.CaptureConsole.Load():
				kind := "console"
				if stream == "err" {
					kind = "error"
				}
				shared.Log("", kind, text)
			case stream == "err":
				shared.printLine(shared.Stderr, text)
			default:
				shared.printLine(shared.Stdout, text)
			}
		})},
		{name: "count", fn: void(func(args []any) {
			shared.WithReport(func(report *Report) { report.Count(argString(args, 0), argF64(args, 1)) })
		})},
		{name: "counter", fn: func(args []any) any {
			var value float64
			shared.WithReport(func(report *Report) { value = report.Counter(argString(args, 0)) })
			return value
		}},
		{name: "time", fn: void(func(args []any) {
			shared.WithReport(func(report *Report) { report.Time(argString(args, 0), argF64(args, 1)) })
		})},
		{name: "problem", fn: void(func(args []any) {
			kind, bot, detail := argString(args, 0), argString(args, 1), argString(args, 2)
			stats().AddNamed("problems", 1)
			// A script's error counts as a bot error (the `errors` metric).
			if kind == "error" {
				stats().AddNamed("errors", 1)
			}
			shared.Log(bot, "problem", kind+": "+detail)
			shared.WithReport(func(report *Report) { report.Problem(kind, bot, detail) })
		})},
		{name: "addBot", fn: void(func(args []any) {
			summary := argJSON(args, 0)
			shared.WithReport(func(report *Report) { report.AddBot(summary) })
		})},
		// A section of its own in the report: a JSON value under name, replaced when set again.
		{name: "reportSection", fn: void(func(args []any) {
			name, value := argString(args, 0), argJSON(args, 1)
			shared.WithReport(func(report *Report) { report.SetSection(name, value) })
		})},
		{name: "report", fn: func([]any) any {
			allow := shared.Allow()
			var text string
			shared.WithReport(func(report *Report) { text = jsonv.Marshal(report.ToJSON(allow)) })
			return text
		}},
		{name: "settings", fn: func([]any) any { return jsonv.Marshal(shared.Settings()) }},
		// Where the run's bots go and how they get in; the secret itself stays on this side.
		{name: "connection", fn: func([]any) any {
			connection := shared.Connection()
			edition := "java"
			if connection.Bedrock {
				edition = "bedrock"
			}
			return jsonv.Marshal(jsonv.Obj("address", connection.Address, "edition", edition))
		}},
		{name: "stopping", fn: func([]any) any { return shared.Stopping.Load() }},
		{name: "setStopping", fn: void(func(args []any) { shared.Stopping.Store(argBool(args, 0)) })},
		{name: "botNames", fn: func([]any) any { return jsonv.Marshal(jsonv.From(shared.BotNames())) }},
		// Another number each time the names may have changed.
		{name: "botNamesVersion", fn: func([]any) any { return float64(shared.namesVersion.Load()) }},
		{name: "addBotName", fn: void(func(args []any) { shared.AddBotName(argString(args, 0)) })},
		{name: "stats", fn: func([]any) any {
			out := jsonv.NewObject()
			for _, counter := range stats().Values() {
				out.Set(counter.Name, jsonv.Uint(counter.Value))
			}
			return jsonv.Marshal(out)
		}},
		{name: "addStat", fn: void(func(args []any) {
			stats().AddNamed(argString(args, 0), asU64(math.Max(argF64(args, 1), 0)))
		})},
		// One GOAP plan search: how long it took (ms) and whether it found a plan.
		{name: "recordPlan", fn: void(func(args []any) {
			stats().RecordPlan(asU64(math.Max(argF64(args, 0), 0)), argBool(args, 1))
		})},
		{name: "hud", fn: void(func(args []any) {
			name, value := argString(args, 0), argJSON(args, 1)
			shared.hud.update(func(hud *map[string]jsonv.Value) { (*hud)[name] = value })
		})},
		{name: "exit", fn: void(func(args []any) {
			shared.ExitCode.Store(asI32(argF64(args, 0)))
			shared.Stopping.Store(true)
		})},
		{name: "env", fn: func(args []any) any {
			value, ok := os.LookupEnv(argString(args, 0))
			if !ok || !utf8.ValidString(value) {
				return undefined
			}
			return value
		}},
		{name: "readFile", fn: func(args []any) any {
			data, err := os.ReadFile(argString(args, 0))
			if err != nil || !utf8.Valid(data) {
				return undefined
			}
			return string(data)
		}},
		{name: "writeFile", fails: true, fn: func(args []any) any {
			path, text := argString(args, 0), argString(args, 1)
			if parent := filepath.Dir(path); parent != "" {
				_ = os.MkdirAll(parent, 0o755)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				return machine.fail(fmt.Sprintf("could not write %s: %s", path, ioErrorText(err)))
			}
			return undefined
		}},
		{name: "listDir", fn: func(args []any) any {
			out := []jsonv.Value{}
			entries, err := os.ReadDir(argString(args, 0))
			if err == nil {
				for _, entry := range entries {
					isDir := false
					if info, err := entry.Info(); err == nil {
						isDir = info.IsDir()
					}
					out = append(out, jsonv.Obj("name", entry.Name(), "dir", isDir))
				}
			}
			return jsonv.Marshal(out)
		}},
		{name: "cwd", fn: func([]any) any { return shared.Cwd }},
		{name: "scriptDirs", fn: func([]any) any { return jsonv.Marshal(jsonv.From(shared.Dirs.List())) }},
		{name: "bundled", fn: func(args []any) any {
			list := []jsonv.Value{}
			for _, script := range BundledFolder(argString(args, 0)) {
				list = append(list, script.Path)
			}
			return jsonv.Marshal(list)
		}},
		{name: "bundledText", fn: func(args []any) any {
			text, ok := BundledText(argString(args, 0))
			if !ok {
				return undefined
			}
			return text
		}},
		{name: "stripTypes", fails: true, fn: func(args []any) any {
			out, err := StripTypes(argString(args, 0), argString(args, 1))
			if err != nil {
				return machine.fail(err.Error())
			}
			return out
		}},
		{name: "rememberSent", fn: void(func(args []any) {
			text := argString(args, 0)
			name := argOptionalString(args, 1)
			if utf8.RuneCountInString(strings.TrimSpace(text)) < 3 {
				return
			}
			shared.sentMu.Lock()
			defer shared.sentMu.Unlock()
			shared.sent = append(shared.sent, sentLine{text: text, name: name})
			if len(shared.sent) > 300 {
				shared.sent = shared.sent[1:]
			}
		})},
		{name: "echoesBots", fn: func(args []any) any {
			text := argString(args, 0)
			shared.sentMu.Lock()
			defer shared.sentMu.Unlock()
			for _, sent := range shared.sent {
				if !strings.Contains(text, sent.text) {
					continue
				}
				if sent.name == nil || strings.Contains(text, *sent.name) {
					return true
				}
			}
			return false
		}},
		{name: "kvGet", fn: func(args []any) any {
			value, _ := shared.KV(argString(args, 0))
			return jsonv.Marshal(value)
		}},
		{name: "kvSet", fn: void(func(args []any) {
			key, value := argString(args, 0), argJSON(args, 1)
			shared.kv.update(func(kv *map[string]jsonv.Value) { (*kv)[key] = value })
		})},
		{name: "kvSetIfAbsent", fn: func(args []any) any {
			key, value := argString(args, 0), argJSON(args, 1)
			var held jsonv.Value
			shared.kv.update(func(kv *map[string]jsonv.Value) {
				// A key set to null is absent: a squad builder gives a claimed step back with sharedSet(key, null).
				held = (*kv)[key]
				if held == nil {
					held = value
				}
				(*kv)[key] = held
			})
			return jsonv.Marshal(held)
		}},
		{name: "rejoining", fn: void(func(args []any) { shared.Rejoining.Add(asI32(argF64(args, 0))) })},
		{name: "kvIncrement", fn: func(args []any) any {
			key := argString(args, 0)
			var next float64
			shared.kv.update(func(kv *map[string]jsonv.Value) {
				current, _ := jsonv.AsF64((*kv)[key])
				next = current + 1
				(*kv)[key] = jsonv.Float(next)
			})
			return next
		}},
		{name: "snapshotTick", fn: func([]any) any { return float64(engineOf().SnapshotTick()) }},
		{name: "stateInfo", fn: func(args []any) any {
			id := argF64(args, 0)
			if math.IsNaN(id) || id < 0 || id > math.MaxUint32 {
				return "null"
			}
			return jsonv.Marshal(shared.Game.StateInfo(uint32(id)))
		}},
		{name: "recordAck", fn: void(func(args []any) {
			stats().RecordAck(asU64(math.Max(argF64(args, 0), 0) * 1000))
		})},
		{name: "registry", fn: func([]any) any { return shared.Game.RegistryJSON() }},
		{name: "mining", fn: func(args []any) any { return jsonv.Marshal(shared.Game.MiningJSON(argString(args, 0))) }},
		// The shared class table: set by the first runtime that builds it from the rules (azaleajs:classes), read by
		// the others, so every bot of the process sees one table.
		{name: "classTableSet", fails: true, fn: func(args []any) any {
			value := argJSON(args, 0)
			list := func(key string) []uint16 {
				items, _ := jsonv.AsArray(jsonv.Get(value, key))
				out := make([]uint16, 0, len(items))
				for _, item := range items {
					number, _ := jsonv.AsU64(item)
					out = append(out, uint16(number))
				}
				return out
			}
			generation, err := shared.Game.SetClassTable(list("blocks"), list("items"), list("entities"))
			if err != nil {
				return machine.fail(err.Error())
			}
			return float64(generation)
		}},
		{name: "classTableGet", fn: func([]any) any {
			table, ok := shared.Game.ClassTable()
			if !ok {
				return "null"
			}
			return jsonv.Marshal(jsonv.Obj(
				"generation", jsonv.Uint(table.Generation),
				"blocks", jsonv.From(table.Blocks),
				"items", jsonv.From(table.Items),
				"entities", jsonv.From(table.Entities),
			))
		}},
		// The server jar's game data, loaded on the first call.
		{name: "gameData", fails: true, fn: func(args []any) any {
			value, err := shared.Game.Query(argString(args, 0), argJSON(args, 1))
			if err != nil {
				return machine.fail(err.Error())
			}
			return jsonv.Marshal(value)
		}},
	}
	return machine.register(natives, map[string]any{"runtimeIndex": float64(index)})
}
