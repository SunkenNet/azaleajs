package js

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

func TestEvaluatesAndRunsTimersOnEveryRuntime(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 2, nil, "")
	jsonEqual(t, mustEval(t, host, 0, "return 1 + 2;"), "3", "1 + 2")
	waited, _ := jsonv.AsF64(mustEval(t, host, 1,
		"const t = performance.now(); await new Promise(r => setTimeout(r, 120)); return performance.now() - t;"))
	if waited < 110 {
		t.Error(waited)
	}
	jsonEqual(t, mustEval(t, host, 0, "let n = 0; await new Promise(r => { const h = setInterval(() => { n++; "+
		"if (n === 3) { clearInterval(h); r(); } }, 10); }); return n;"), "3", "interval")
}

func TestPathResolveStartsFromTheWorkingFolder(t *testing.T) {
	cwd := filepath.ToSlash(t.TempDir())
	host := startTestHost(t, newFakeEngine(), 1, nil, cwd)
	resolved := mustEval(t, host, 0, "const p = await import('azaleajs:path'); return [p.resolve('./a/b'), "+
		"p.resolve('a', '../c'), p.resolve('/x', 'y'), p.resolve('/x', '/z'), p.resolve('')];")
	want := fmt.Sprintf(`[%q,%q,"/x/y","/z",%q]`, cwd+"/a/b", cwd+"/c", cwd)
	jsonEqual(t, resolved, want, "resolve")
}

func TestErrorsComeBackWithTheirMessage(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	_, err := evalOn(host, 0, "throw new Error('boom');", 10*time.Second)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Error(err)
	}
}

func TestResolvesBundledTypeScriptAndOverrides(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "azaleajs"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "azaleajs/override-check.js"), "export const who = 'override';")
	writeFile(t, filepath.Join(dir, "typed.ts"),
		"interface P { x: number }\nexport function twice(p: P): number { return p.x * 2; }\n")
	host := startTestHost(t, newFakeEngine(), 2, []string{dir}, "")
	code := fmt.Sprintf("const typed = await import(%q); const o = await import('azaleajs:override-check'); "+
		"const r = await import('azaleajs:runtime'); return [typed.twice({ x: 21 }), o.who, typeof r.op];",
		filepath.ToSlash(filepath.Join(dir, "typed.ts")))
	jsonEqual(t, mustEval(t, host, 0, code), `[42,"override","function"]`, "imports")
	_, err := evalOn(host, 1, "await import('left-pad');", 10*time.Second)
	if err == nil || !strings.Contains(err.Error(), "left-pad") {
		t.Error(err)
	}
}

func writeFile(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The catalogue `list` prints (__azaleajs_catalog): every bundled archetype with a description, sorted by id; a
// --scripts folder's archetype and scenario marked as the folder's; and each scenario's bot count.
func TestListCatalogueHasTheBundledAndScriptsArchetypes(t *testing.T) {
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, "archetypes/cafe.mjs"), "import { Archetype } from 'azaleajs:bots';\n"+
		"export class Regular extends Archetype {\n  static id = 'cafe-regular';\n  static description = 'orders a coffee';\n}\n")
	writeFile(t, filepath.Join(folder, "scenarios/rush.scenario.mjs"), "export default { description: 'lunch rush', "+
		"bots: [{ archetype: 'cafe-regular', count: 3 }, { archetype: 'wanderer' }] };\n")
	host := startTestHost(t, newFakeEngine(), 1, []string{normalizePath(folder)}, "")
	mustEval(t, host, 0, "await import('azaleajs:run'); return null;")
	catalog, err := host.Call(0, "__azaleajs_catalog", jsonv.NewObject(), 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	archetypes, _ := jsonv.AsArray(jsonv.Get(catalog, "archetypes"))
	find := func(id string) jsonv.Value {
		for _, archetype := range archetypes {
			if name, _ := jsonv.AsString(jsonv.Get(archetype, "id")); name == id {
				return archetype
			}
		}
		return nil
	}
	for _, id := range []string{"afk", "autonomous", "brawler", "builder", "casual", "chaos", "chatter", "clicker",
		"commander", "crowd", "drifter", "eat", "explorer", "fighter", "flee", "follower", "fuzzer", "gatherer", "goap",
		"hide", "hopper", "hunter", "idle", "idler", "investigate", "lumberjack", "miner", "random-walk", "roam", "scout",
		"socialite", "squad", "survival", "survivor", "wanderer"} {
		listed := find(id)
		if listed == nil {
			t.Errorf("%s is not listed", id)
			continue
		}
		if description, _ := jsonv.AsString(jsonv.Get(listed, "description")); description == "" {
			t.Errorf("%s: %s", id, jsonv.Marshal(listed))
		}
		jsonEqual(t, jsonv.Get(listed, "source"), `"bundled"`, id)
	}
	var ids []string
	for _, archetype := range archetypes {
		id, _ := jsonv.AsString(jsonv.Get(archetype, "id"))
		ids = append(ids, id)
	}
	if !slices.IsSorted(ids) {
		t.Error("listed by id:", ids)
	}
	jsonEqual(t, jsonv.Get(find("cafe-regular"), "source"), `"scripts"`, "cafe source")
	jsonEqual(t, jsonv.Get(find("cafe-regular"), "description"), `"orders a coffee"`, "cafe description")
	scenarios, _ := jsonv.AsArray(jsonv.Get(catalog, "scenarios"))
	scenario := func(name string) jsonv.Value {
		for _, entry := range scenarios {
			if got, _ := jsonv.AsString(jsonv.Get(entry, "name")); got == name {
				return entry
			}
		}
		t.Fatalf("no scenario %s: %s", name, jsonv.Marshal(catalog))
		return nil
	}
	rush := scenario("rush")
	jsonEqual(t, jsonv.Get(rush, "bots"), "4", "3 + 1 (a group with no count is one bot)")
	jsonEqual(t, jsonv.Get(rush, "description"), `"lunch rush"`, "rush description")
	jsonEqual(t, jsonv.Get(rush, "source"), `"scripts"`, "rush source")
	jsonEqual(t, jsonv.Get(scenario("smoke"), "source"), `"bundled"`, "smoke source")
}

// A sprinted run's script clock: Date, performance.now() and timers move 50 ms a game tick of the runtime's engine,
// timers fire in virtual order, the wall timers and machineNow() stay on the wall, and sprint off brings the wall
// clock back to Date.
func TestTheScriptClockIsVirtualInASprintedRun(t *testing.T) {
	engine := newFakeEngine()
	host := startTestHost(t, engine, 1, nil, "")
	if err := host.SetSprint(true); err != nil {
		t.Fatal(err)
	}
	result := mustEval(t, host, 0, `
        const { wallSleep, machineNow } = await import('azaleajs:runtime');
        const d0 = Date.now();
        const p0 = performance.now();
        const order = [];
        await new Promise((resolve) => {
          setTimeout(() => order.push('c'), 120);
          setTimeout(() => order.push('a'), 40);
          setTimeout(() => order.push('b'), 40);
          setTimeout(resolve, 200);
        });
        const slept = Date.now() - d0;
        const dated = new Date().getTime() - d0;
        const w0 = machineNow();
        await wallSleep(60);
        return { order, slept, dated, perf: performance.now() - p0, wall: machineNow() - w0 };`)
	jsonEqual(t, jsonv.Get(result, "order"), `["a","b","c"]`, "order")
	slept, _ := jsonv.AsF64(jsonv.Get(result, "slept"))
	if slept < 200 || math.Mod(slept, 50) != 0 {
		t.Error("virtual time moves a tick at a time:", jsonv.Marshal(result))
	}
	if dated, _ := jsonv.AsF64(jsonv.Get(result, "dated")); math.Mod(dated, 50) != 0 {
		t.Error("new Date() is virtual too:", jsonv.Marshal(result))
	}
	perf, _ := jsonv.AsF64(jsonv.Get(result, "perf"))
	if perf < 200 || math.Abs(perf-math.Round(perf/50)*50) >= 1e-6 {
		t.Error("performance.now() too:", jsonv.Marshal(result))
	}
	if wall, _ := jsonv.AsF64(jsonv.Get(result, "wall")); wall < 55 {
		t.Error("wallSleep is wall time:", jsonv.Marshal(result))
	}
	if engine.sprint.Ticks() < 4 {
		t.Error("the engine counted its ticks")
	}
	if err := host.SetSprint(false); err != nil {
		t.Fatal(err)
	}
	real, _ := jsonv.AsF64(mustEval(t, host, 0, "const { machineNow } = await import('azaleajs:runtime'); "+
		"const d0 = Date.now(); const m = machineNow(); while (machineNow() - m < 30) {} return Date.now() - d0;"))
	if real < 25 {
		t.Error("the wall clock again:", real)
	}
}

// Real time untouched: without sprint Date is the built-in one and time passes inside a synchronous loop.
func TestTheScriptClockIsTheWallWithoutSprint(t *testing.T) {
	engine := newFakeEngine()
	host := startTestHost(t, engine, 2, nil, "")
	result := mustEval(t, host, 1, "const { machineNow } = await import('azaleajs:runtime'); const d0 = Date.now(); "+
		"const p0 = performance.now(); const m = machineNow(); while (machineNow() - m < 30) {} "+
		"return [Date.now() - d0, performance.now() - p0, typeof Date.now];")
	date, _ := jsonv.AsF64(jsonv.At(result, 0))
	perf, _ := jsonv.AsF64(jsonv.At(result, 1))
	if date < 25 || perf < 25 {
		t.Error(jsonv.Marshal(result))
	}
	if engine.sprint.Ticks() != 0 {
		t.Error(engine.sprint.Ticks())
	}
}

// The store every bot of a process shares, across runtimes: a claim given back with null can be taken again.
func TestAClaimGivenBackWithNullCanBeTakenAgain(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 2, nil, "")
	eval := func(runtime int, code string) jsonv.Value {
		return mustEval(t, host, runtime, "const { native } = await import('azaleajs:runtime'); "+code)
	}
	claim := func(runtime int, who string) jsonv.Value {
		return eval(runtime, fmt.Sprintf("return JSON.parse(native.kvSetIfAbsent('squad.0.claim.3', JSON.stringify('%s')));", who))
	}
	jsonEqual(t, claim(0, "builder_a"), `"builder_a"`, "first claim")
	jsonEqual(t, claim(1, "builder_b"), `"builder_a"`, "taken: the other builder gets the holder's name")
	eval(0, "native.kvSet('squad.0.claim.3', JSON.stringify(null)); return null;")
	jsonEqual(t, claim(1, "builder_b"), `"builder_b"`, "a step given back is free again")
	jsonEqual(t, claim(0, "builder_a"), `"builder_b"`, "taken again")
	eval(0, "native.kvSet('squad.0.flag', JSON.stringify(false)); return null;")
	jsonEqual(t, eval(1, "return JSON.parse(native.kvSetIfAbsent('squad.0.flag', JSON.stringify(true)));"), "false",
		"false is a value")
}

// A bot its script lets go of before the engine has its client is disconnected as soon as its client starts.
func TestABotLetGoBeforeItStartedIsDisconnectedWhenItDoes(t *testing.T) {
	engine := newFakeEngine()
	host := startTestHost(t, engine, 1, nil, "")
	result := mustEval(t, host, 0, `
        const { Client } = await import('azaleajs:client');
        const client = Client.join({ username: 'early_quit', simulated: true });
        client.disconnect();
        return { id: client._id, ended: client._ended };`)
	jsonEqual(t, jsonv.Get(result, "ended"), "true", "ended")
	id, ok := jsonv.AsU64(jsonv.Get(result, "id"))
	if !ok {
		t.Fatal(jsonv.Marshal(result))
	}
	until := time.Now().Add(10 * time.Second)
	for !slices.Contains(engine.quitIDs(), id) {
		if time.Now().After(until) {
			t.Fatal("the connection was not closed when its client started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(engine.spawned) != 1 || engine.spawned[0].Username != "early_quit" || !engine.spawned[0].Simulated {
		t.Errorf("%+v", engine.spawned)
	}
}
