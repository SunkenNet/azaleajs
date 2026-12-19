package js

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
)

// The bot framework without a server (the Rust build's tests/framework.rs, the parts that need no socket or simulated
// world): the archetype loop, mix assignment, hashed homes, the --seed streams, and a script's Run and Report.

const archetypeLoopScript = `
        const { Archetype, runArchetype } = await import('azaleajs:archetype');
        const { EventEmitter } = await import('azaleajs:events');
        const { Vec3 } = await import('azaleajs:vec3');
        const problems = [];
        const counters = {};
        let stopping = false;
        const run = {
          options: {},
          report: { count: (name, n = 1) => { counters[name] = (counters[name] ?? 0) + n; }, time() {}, problem: (kind, bot, detail) => problems.push([kind, detail]) },
          get stopping() { return stopping; },
          botNames: ['a', 'b'],
          checkText() {},
        };
        const player = Object.assign(new EventEmitter(), {
          name: 'a', alive: true, bot: {}, senses: { perceive: () => ({}) },
          position: () => new Vec3(1, 2, 3), stop() {},
        });
        const steps = [];
        class Tester extends Archetype {
          static id = 'tester';
          async setup() { steps.push(['setup', performance.now()]); }
          async step() {
            steps.push(['step', performance.now()]);
            if (steps.length === 3) {
              throw new Error('boom');
            }
            await this.act('noop', async () => 1);
          }
          async teardown() { steps.push(['teardown', performance.now()]); }
        }
        const archetype = new Tester(player, run);
        const loop = runArchetype(archetype);
        await new Promise((resolve) => setTimeout(resolve, 2600));
        stopping = true;
        await loop;
        const times = steps.filter((s) => s[0] === 'step').map((s) => s[1]);
        const gaps = times.slice(1).map((t, i) => t - times[i]);
        return { kinds: steps.map((s) => s[0]), gaps, problems, counters, home: archetype.home.toString(), errors: archetype.errors, actions: archetype.actions };
`

const mixProportionsScript = `
        const { pickFromMix, parseMix } = await import('azaleajs:run');
        const weights = parseMix('miner:1,explorer:3');
        const counts = {};
        for (let index = 0; index < 400; index++) {
          const id = pickFromMix(weights, index);
          counts[id] = (counts[id] ?? 0) + 1;
        }
        // The sequence written out: the fraction (index × golden + 0.5) mod 1 of the total weight, walked in the order
        // the weights were written.
        const reference = (text, index) => {
          const mix = text.split(',').map((item) => { const [id, weight] = item.split(':'); return [id, weight === undefined ? 1 : Number(weight)]; });
          const total = mix.reduce((sum, [, weight]) => sum + weight, 0);
          let rest = Math.floor(((index * 0.6180339887498949 + 0.5) % 1) * total);
          for (const [id, weight] of mix) { if (rest < weight) return id; rest -= weight; }
          return null;
        };
        const sameAsReference = (text) => {
          const mix = parseMix(text);
          for (let index = 0; index < 200; index++) {
            if (pickFromMix(mix, index) !== reference(text, index)) return 'differs at ' + index + ': ' + pickFromMix(mix, index) + ' vs ' + reference(text, index);
          }
          return true;
        };
        const firstTwo = (text) => pickFromMix(parseMix(text), 0) + ',' + pickFromMix(parseMix(text), 1);
        let refused = null;
        try { parseMix('a:0,b:0'); } catch (error) { refused = error.message; }
        const zeroSkipped = new Set(Array.from({ length: 50 }, (_, index) => pickFromMix(parseMix('a:0,b:1'), index)));
        return {
          counts, refused, merged: parseMix('a:1,a:2,b'), zeroSkipped: [...zeroSkipped],
          short: sameAsReference('wanderer:30,miner:15,fighter:10'),
          long: sameAsReference('crowd:5,fighter:10,chatter:5,miner:15,wanderer:30,explorer:15,follower:10,builder:10'),
          written: firstTwo('casual:1,idle:1'),
          swapped: firstTwo('idle:1,casual:1'),
        };
`

const drifterHomesScript = `
        const { hashedHome } = await import('azaleajs:archetypes/drifter');
        const golden = [["Bot_1",2500,935,-969],["Bot_1",300,193,194],["Bot_2",2500,1669,2497],["Bot_2",300,214,31],
          ["Bot_17",2500,-962,832],["Bot_17",300,40,250],["zz",2500,-2476,-820],["zz",300,43,287],
          ["Notch",2500,-2055,-703],["Notch",300,35,37]];
        return golden.filter(([name, border, x, z]) => {
          const home = hashedHome(name, border);
          return home.x !== x || home.z !== z;
        }).map(([name, border]) => [name, border, hashedHome(name, border)]);
`

const seedStreamsScript = `
        const { streamSeed, botRandom } = await import('azaleajs:random');
        const { Archetype } = await import('azaleajs:archetype');
        const draw = (random, n = 8) => Array.from({ length: n }, () => random());
        const same = JSON.stringify(draw(botRandom(7, 3))) === JSON.stringify(draw(botRandom(7, 3)));
        const otherIndex = JSON.stringify(draw(botRandom(7, 3))) !== JSON.stringify(draw(botRandom(7, 4)));
        const otherSeed = JSON.stringify(draw(botRandom(7, 3))) !== JSON.stringify(draw(botRandom(8, 3)));
        const many = draw(botRandom(1, 0), 20000);
        const mean = many.reduce((a, b) => a + b, 0) / many.length;
        const inRange = many.every((value) => value >= 0 && value < 1);
        // An archetype's choices come from its run's stream.
        class Chooser extends Archetype {}
        const choose = (seed) => {
          const run = { options: {}, report: {}, random: botRandom(seed, 5), botNames: [], stopping: false };
          const archetype = new Chooser({ name: 'a' }, run);
          return [archetype.random(), archetype.chance(0.5), archetype.pick(['a', 'b', 'c', 'd']),
            archetype.weighted({ walk: 3, chat: 1, dig: 2 })];
        };
        const unseeded = new Chooser({ name: 'a' }, { options: {}, report: {} }).random();
        return {
          plain: streamSeed(1, 0).toString(),
          withSession: streamSeed(7, 3, 1).toString(),
          same, otherIndex, otherSeed, mean, inRange,
          archetypeSame: JSON.stringify(choose(42)) === JSON.stringify(choose(42)),
          archetypeDiffers: JSON.stringify(choose(42)) !== JSON.stringify(choose(43)),
          noSeedIsMathRandom: botRandom(undefined, 3) === Math.random && typeof unseeded === 'number',
        };
`

const runAndReportScript = `
        const bots = await import('azaleajs:bots');
        const { Run } = await import('azaleajs:run');
        const { Report, report: processReport } = await import('azaleajs:report');
        const { Wanderer } = bots;
        const report = new bots.Report('script');
        report.count('apples', 2);
        report.time('walk', 40);
        report.time('walk', 60);
        report.problem('silent-command', 'bot_a', 'nothing came back');
        const other = new bots.Report('other');
        other.count('apples', 5);
        const run = new bots.Run({ name: 'script-run', duration: '1s', joinEveryMillis: 10, bots: [{ archetype: Wanderer, count: 1 }], allow: ['silent-command'] });
        const started = Date.now();
        const passed = await run.start(new Map([['wanderer', Wanderer]]));
        const seconds = (Date.now() - started) / 1000;
        report.finishedAt = Date.now();
        report.write(FILE, ['silent-command']);
        const written = JSON.parse((await import('azaleajs:fs')).readFileSync(FILE));
        const processJson = processReport.toJson([]);
        return {
          same: bots.Run === Run && bots.Report === Report,
          passed, seconds, names: run.botNames,
          ownBots: report.bots.length,
          runBots: run.report.bots.map((bot) => [bot.archetype, bot.joined, bot.ended]),
          runScenario: run.report.toJson().scenario, runProblems: [...run.report.problems.keys()],
          runFinished: run.report.finishedAt >= run.report.startedAt && run.report.finishedAt > 0,
          allowedPasses: report.toJson(['silent-command']).passed, strictFails: report.toJson([]).passed,
          failures: report.failures([]).map((f) => f.kind),
          counters: report.counters.get('apples'), otherApples: other.counter('apples'),
          timings: report.timings.get('walk'), problems: [...report.problems.keys()].sort(),
          summary: report.summary(['silent-command']), written: written.counters.apples,
          writtenScenario: written.scenario,
          times: report.startedAt <= Date.now() && report.finishedAt >= report.startedAt,
          process: { apples: processJson.counters.apples ?? 0, problems: Object.keys(processJson.problems).sort(), bots: processJson.bots.length },
        };
`

const runSettingsScript = `
        const { Run } = await import('azaleajs:bots');
        const { Archetype } = await import('azaleajs:archetype');
        class Probe extends Archetype { static id = 'probe'; }
        const archetypes = new Map([['probe', Probe]]);
        const scenario = (name, extra = {}) => ({ name, duration: '1s', joinEveryMillis: 10, namePrefix: 'xx', bots: [{ archetype: Probe }], ...extra });
        const out = {};
        const edge = new Run(scenario('edge'), { server: 'SERVER' });
        await edge.start(archetypes);
        out.edge = { name: edge.botNames[0], options: edge.playerOptions() };
        const plain = new Run(scenario('plain', { server: 'SERVER' }), {});
        await plain.start(archetypes);
        out.plain = { name: plain.botNames[0], options: plain.playerOptions() };
        return out;
`

func numbersOf(t *testing.T, value jsonv.Value) []float64 {
	t.Helper()
	items, ok := jsonv.AsArray(value)
	if !ok {
		t.Fatalf("not an array: %s", jsonv.Marshal(value))
	}
	var out []float64
	for _, item := range items {
		number, _ := jsonv.AsF64(item)
		out = append(out, number)
	}
	return out
}

func TestArchetypeLoopPadsStepsAndBacksOffAfterErrors(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, archetypeLoopScript)
	kinds := stringsOf(t, jsonv.Get(result, "kinds"))
	if kinds[0] != "setup" || kinds[len(kinds)-1] != "teardown" {
		t.Error(kinds)
	}
	gaps := numbersOf(t, jsonv.Get(result, "gaps"))
	for _, gap := range gaps {
		if gap < 245 {
			t.Error("steps are padded to 250 ms:", gaps)
		}
	}
	if len(gaps) < 2 || gaps[1] < 990 {
		t.Error("the error backoff:", gaps)
	}
	jsonEqual(t, jsonv.Get(result, "errors"), "1", "errors")
	jsonEqual(t, jsonv.At(jsonv.At(jsonv.Get(result, "problems"), 0), 0), `"error"`, "problem kind")
	if detail, _ := jsonv.AsString(jsonv.At(jsonv.At(jsonv.Get(result, "problems"), 0), 1)); !strings.Contains(detail, "step: boom") {
		t.Error(detail)
	}
	jsonEqual(t, jsonv.Get(result, "home"), `"(1, 2, 3)"`, "home")
	if noops, _ := jsonv.AsF64(jsonv.Path(result, "counters", "tester.noop")); noops < 2 {
		t.Error(jsonv.Marshal(result))
	}
}

func TestMixProportionsFollowTheWeights(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, mixProportionsScript)
	if miners, _ := jsonv.AsF64(jsonv.Path(result, "counts", "miner")); miners < 98 || miners > 102 {
		t.Error("miners within 2 of 100:", miners)
	}
	jsonEqual(t, jsonv.Get(result, "short"), "true", "short")
	jsonEqual(t, jsonv.Get(result, "long"), "true", "long")
	jsonEqual(t, jsonv.Get(result, "written"), `"idle,casual"`, "written")
	jsonEqual(t, jsonv.Get(result, "swapped"), `"casual,idle"`, "the order written decides")
	jsonEqual(t, jsonv.Get(result, "zeroSkipped"), `["b"]`, "a weight of 0 gets no bots")
	if refused, _ := jsonv.AsString(jsonv.Get(result, "refused")); !strings.Contains(refused, "at least one weight") {
		t.Error(refused)
	}
	jsonEqual(t, jsonv.Get(result, "merged"), `[{"id":"a","weight":3},{"id":"b","weight":1}]`, "merged")
}

func TestDrifterHomesAreHashedFromTheName(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	jsonEqual(t, mustEval(t, host, 0, drifterHomesScript), "[]", "homes that differ from the golden ones")
}

func TestSeedGivesEveryBotItsOwnStream(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, seedStreamsScript)
	golden := uint64(0x9e37_79b9_7f4a_7c15)
	session := uint64(0x2545_f491_4f6c_dd1d)
	jsonEqual(t, jsonv.Get(result, "plain"), strconv.Quote(strconv.FormatUint(golden, 10)), "plain")
	jsonEqual(t, jsonv.Get(result, "withSession"), strconv.Quote(strconv.FormatUint(7*golden+3+session, 10)), "session")
	for _, key := range []string{"same", "otherIndex", "otherSeed", "inRange", "archetypeSame", "archetypeDiffers",
		"noSeedIsMathRandom"} {
		jsonEqual(t, jsonv.Get(result, key), "true", key)
	}
	if mean, _ := jsonv.AsF64(jsonv.Get(result, "mean")); mean < 0.49 || mean >= 0.51 {
		t.Error("mean", mean)
	}
}

func TestRunAndReportAreExported(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	connection := host.Shared.Connection()
	connection.Address = "127.0.0.1:1"
	host.Shared.SetConnection(connection)
	host.Shared.SetSettings(mustParse(t, `{"options":{},"joinTimeoutMillis":3000}`))
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "report.json"))
	writeFile(t, file, "{}")
	result := mustEval(t, host, 0, strings.ReplaceAll(runAndReportScript, "FILE", jsonv.Marshal(file)))
	all := jsonv.Marshal(result)
	jsonEqual(t, jsonv.Get(result, "same"), "true", "same")
	jsonEqual(t, jsonv.Get(result, "passed"), "false", "a bot that cannot join fails the run")
	if seconds, _ := jsonv.AsF64(jsonv.Get(result, "seconds")); seconds >= 2.5 {
		t.Error("nobody online: it ends at once:", all)
	}
	for key, want := range map[string]string{
		"names":           `["bot_0"]`,
		"ownBots":         "0",
		"runBots":         `[["wanderer",false,"never joined"]]`,
		"runScenario":     `"script-run"`,
		"runProblems":     `["join-failed"]`,
		"runFinished":     "true",
		"allowedPasses":   "true",
		"strictFails":     "false",
		"failures":        `["silent-command"]`,
		"counters":        "2",
		"otherApples":     "5",
		"timings":         `{"count":2,"total":100,"max":60,"min":40}`,
		"problems":        `["silent-command"]`,
		"written":         "2",
		"writtenScenario": `"script"`,
		"times":           "true",
		"process":         `{"apples":0,"problems":["join-failed"],"bots":1}`,
	} {
		jsonEqual(t, jsonv.Get(result, key), want, key)
	}
	summary, _ := jsonv.AsString(jsonv.Get(result, "summary"))
	if !strings.HasPrefix(summary, "scenario script: PASSED after ") ||
		!strings.Contains(summary, "    silent-command x1 (allowed)") ||
		!strings.Contains(summary, "    walk                             50 / 40 / 60  (2)") {
		t.Error(summary)
	}
}

// A Run goes to its settings' server (else its scenario's, else the command line's). The Rust test read the
// handshakes a server got; here the fake engine has the addresses the bots were started with.
func TestRunHonoursItsSettings(t *testing.T) {
	engine := newFakeEngine()
	host := startTestHost(t, engine, 1, nil, "")
	connection := host.Shared.Connection()
	connection.Address = "127.0.0.1:1"
	host.Shared.SetConnection(connection)
	host.Shared.SetSettings(mustParse(t, `{"options":{},"joinTimeoutMillis":3000}`))
	const server = "127.0.0.1:25577"
	result := mustEval(t, host, 0, strings.ReplaceAll(runSettingsScript, "SERVER", server))
	if len(engine.spawned) != 2 {
		t.Fatalf("%+v", engine.spawned)
	}
	for _, spec := range engine.spawned {
		if spec.Address != server || spec.HandshakeHost != nil {
			t.Errorf("each Run's bot went to its server: %+v", spec)
		}
	}
	for _, run := range []string{"edge", "plain"} {
		jsonEqual(t, jsonv.Path(result, run, "name"), `"xx0"`, run)
		jsonEqual(t, jsonv.Path(result, run, "options"), `{"host":"127.0.0.1","port":25577}`, run)
	}
}

const randomPointsScript = `
        const { Player } = await import('azaleajs:player');
        const { Vec3 } = await import('azaleajs:vec3');
        // The world: x < 0 is a tree canopy (leaves up to y 80), 0 <= x < 10 a hill of stone up to y 69 with a cave at
        // 64-65, 10 <= x < 20 water to y 63 over sand, x >= 20 grass at y 63.
        const block = (x, y) => {
          const of = (name, box = 'block', liquid = false) => ({ name, boundingBox: box, liquid });
          const air = of('air', 'empty');
          if (x < 0) return y <= 63 ? of('grass_block') : y <= 80 ? of('oak_leaves') : air;
          if (x < 10) return (y === 64 || y === 65) ? air : y <= 69 ? of('stone') : air;
          if (x < 20) return y <= 60 ? of('sand') : y <= 63 ? of('water', 'empty', true) : air;
          return y <= 63 ? of('grass_block') : air;
        };
        const client = { _op: (name, { positions }) => positions.map((p) => block(p.x, p.y)) };
        let draws = [];
        // When the listed draws run out, 0.5: angle π, half the radius (x -10, the canopy).
        const player = new Player({ name: 'p', random: () => (draws.length > 0 ? draws.shift() : 0.5) });
        player.client = client;
        const at = (x) => player.groundNear(new Vec3(x + 0.5, 64, 0.5));
        // randomPointNear draws angle then distance per try: angle 0 points +x; distance = draw × radius.
        draws = [0, 0.05];                 // x 1: the hill, its top at 70
        const hill = player.randomPointNear(20, new Vec3(0, 64, 0));
        draws = [0.5, 0.25, 0, 0.5, 0, 0.75];  // x -5 (canopy), x 10 and 15 (water), then the canopy for the other five
        const fallback = player.randomPointNear(20, new Vec3(0, 64, 0));
        draws = [0.5, 0.25, 0, 0.55, 0, 1];  // canopy, water, then x 20 (grass)
        const grass = player.randomPointNear(20, new Vec3(0, 64, 0));
        return { canopy: at(-5), hill: at(5), water: at(15), grass: at(25)?.y ?? null, pickedHill: [hill.x, hill.y], pickedGrass: [grass.x, grass.y], fallback: [fallback.x, fallback.y] };
`

// The random walk targets every archetype uses (Player.randomPointNear) are places a player can stand: not inside a
// tree canopy or a hill, not in water, and on the surface rather than in a cave below it.
func TestRandomPointsAreOnTheGround(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, randomPointsScript)
	jsonEqual(t, jsonv.Get(result, "canopy"), "null", "nowhere to stand inside leaves")
	jsonEqual(t, jsonv.Get(result, "water"), "null", "not in water")
	jsonEqual(t, jsonv.Path(result, "hill", "y"), "70", "the hill's top, not its cave")
	jsonEqual(t, jsonv.Get(result, "grass"), "64", "grass")
	jsonEqual(t, jsonv.Get(result, "pickedHill"), "[1,70]", "picked hill")
	jsonEqual(t, jsonv.Get(result, "pickedGrass"), "[20,64]", "picked grass")
	jsonEqual(t, jsonv.Get(result, "fallback"), "[-10,64]", "with no ground found, the last point at around's height")
}

// Every plan names its bots <prefix><index> from 0: the given prefix, else the scenario's namePrefix, else bot_.
func TestBotsAreNamedByPrefixAndIndex(t *testing.T) {
	skipWithoutPosixPaths(t)
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	host.Shared.SetSettings(mustParse(t, `{"options":{}}`))
	names := func(spec RunSpec) string {
		plan, err := Plan(host, spec)
		if err != nil {
			t.Fatal(err)
		}
		entries, _ := jsonv.AsArray(jsonv.Get(plan, "entries"))
		var out []jsonv.Value
		for _, entry := range entries {
			out = append(out, jsonv.Get(entry, "name"))
		}
		return jsonv.Marshal(out)
	}
	mix := func(prefix *string) RunSpec {
		return RunSpec{Mix: stringOf("idle:1"), Count: intOf(3), NamePrefix: prefix}
	}
	for _, check := range []struct {
		spec RunSpec
		want string
	}{
		{mix(nil), `["bot_0","bot_1","bot_2"]`},
		{mix(stringOf("load_")), `["load_0","load_1","load_2"]`},
		{mix(stringOf("abcdefghijklmno")), `["abcdefghijklmno0","abcdefghijklmno1","abcdefghijklmno2"]`},
		{RunSpec{Spec: stringOf("idle:2,wanderer")}, `["bot_0","bot_1","bot_2"]`},
	} {
		if got := names(check.spec); got != check.want {
			t.Error(got)
		}
	}
	scenario := filepath.Join(t.TempDir(), "named.scenario.mjs")
	writeFile(t, scenario, "export default { namePrefix: 'tester_', bots: [{ archetype: 'idle', count: 2 }] };")
	if got := names(RunSpec{Spec: stringOf(scenario)}); got != `["tester_0","tester_1"]` {
		t.Error(got)
	}
	if got := names(RunSpec{Spec: stringOf(scenario), NamePrefix: stringOf("cli_")}); got != `["cli_0","cli_1"]` {
		t.Error(got)
	}
}
