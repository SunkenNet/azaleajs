package js

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

// The rest of the Rust build's tests/framework.rs that need no game data or socket: the Brain, the personality
// traits, the Senses, and archetypes driven by a fake player.

// sameJSON compares as serde_json's Value does in the Rust tests: object keys in any order, numbers by value.
func sameJSON(t *testing.T, got jsonv.Value, want string, what string) {
	t.Helper()
	var left, right any
	if err := json.Unmarshal([]byte(jsonv.Marshal(got)), &left); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatalf("%s: the expected JSON: %v", what, err)
	}
	if !reflect.DeepEqual(left, right) {
		t.Errorf("%s: got %s, want %s", what, jsonv.Marshal(got), want)
	}
}

func numberOf(t *testing.T, value jsonv.Value, what string) float64 {
	t.Helper()
	number, ok := jsonv.AsF64(value)
	if !ok {
		t.Fatalf("%s: not a number: %s", what, jsonv.Marshal(value))
	}
	return number
}

func closeTo(value jsonv.Value, expected float64) bool {
	number, ok := jsonv.AsF64(value)
	return ok && math.Abs(number-expected) < 1e-9
}

func evalWithFakes(t *testing.T, host *Host, code string) jsonv.Value {
	t.Helper()
	return mustEval(t, host, 0, frameworkFakes+"\n"+code)
}

// frameworkFakes is a fake run and player for driving one archetype without a server: the player records the verbs it
// is asked for.
const frameworkFakes = `
const { Vec3 } = await import('azaleajs:vec3');
const { EventEmitter } = await import('azaleajs:events');
const sleepFor = (millis) => new Promise((resolve) => setTimeout(resolve, millis));
function fakeRun(options = {}, extra = {}) {
  const problems = [];
  const counters = {};
  return Object.assign({
    options, problems, counters, stopping: false, botNames: ['me'], checkText() {},
    report: { count: (name, amount = 1) => { counters[name] = (counters[name] ?? 0) + amount; }, time() {}, problem: (kind, bot, detail) => problems.push([kind, detail]) },
  }, extra);
}
function fakeEntity(name, x, z, extra = {}) {
  return Object.assign({ username: name, kind: 'player', category: 'player', alive: true, position: new Vec3(x, 64, z) }, extra);
}
function fakePlayer(extra = {}) {
  const calls = [];
  return Object.assign(new EventEmitter(), {
    name: 'me', alive: true, calls, here: new Vec3(0, 64, 0),
    senses: { perceive: () => ({ threat: null, attacker: null, mention: null, friends: [], healthFraction: 1, hostiles: [] }), configure() {}, mention: null },
    position() { return this.here.clone(); },
    distanceTo(point) { return this.here.distanceTo(new Vec3(point.x, point.y, point.z)); },
    stop() { calls.push(['stop']); },
    say(text) { calls.push(['say', text]); },
    command(text) { calls.push(['command', text]); },
    async gotoXZ(x, z, range, timeout) { calls.push(['gotoXZ', x, z, range, timeout]); return 'arrived'; },
    async goto(point, range, timeout) { calls.push(['goto', point.x, point.y, point.z, range, timeout]); return 'arrived'; },
    async walkStraight(yRot, millis) { calls.push(['walkStraight', millis]); await sleepFor(5); return 1; },
    follow(entity) { calls.push(['follow', entity.username]); },
    nearestPlayer() { return null; },
    nearestHostile() { return null; },
    nearestEntity() { return null; },
    nearestNamed() { return null; },
    async equip() { return false; },
  }, extra);
}
`

const brainScript = `
        const { Brain } = await import('azaleajs:brain');
        const { Archetype } = await import('azaleajs:archetype');
        const { EventEmitter } = await import('azaleajs:events');
        const { Vec3 } = await import('azaleajs:vec3');
        const counters = {};
        const problems = [];
        const times = [];
        const run = {
          options: { thinkMillis: 40, jitter: 0, senses: { sightRange: 10 } },
          report: { count: (name, n = 1) => { counters[name] = (counters[name] ?? 0) + n; }, time: (name) => times.push(name), problem: (kind, bot, detail) => problems.push(detail) },
          stopping: false,
          botNames: ['brainy', 'friend'],
          checkText() {},
        };
        // What the bot senses: each behaviour scores itself on one number of it.
        let world = { a: 0.8, b: 0.1 };
        const senses = { configured: null, configure(options) { this.configured = options; }, perceive: (friends) => ({ at: Date.now(), ...world, friends: [...friends] }) };
        const player = Object.assign(new EventEmitter(), { name: 'brainy', alive: true, client: {}, senses, stops: 0, position: () => new Vec3(0, 64, 0), stop() { this.stops++; } });
        const log = [];
        class Walker extends Archetype {
          static id = 'walker';
          utility(perception) { return perception.a; }
          async enter() { log.push('enter walker'); }
          async leave() { log.push('leave walker'); }
          async step() { log.push('step walker'); this.actions++; await this.pause(3000); log.push('walker interrupted ' + this.interrupted); }
        }
        class Fleer extends Archetype {
          static id = 'fleer';
          utility(perception) { return perception.b; }
          async enter() { log.push('enter fleer'); }
          async step() { log.push('step fleer'); this.actions++; }
        }
        class Broken extends Archetype {
          static id = 'broken';
          utility() { throw new Error('no utility'); }
        }
        class Tester extends Brain {
          static id = 'tester';
          static personality = { courage: 0.9 };
          static behaviours = [{ archetype: Walker }, { archetype: Fleer, weight: 2 }, { archetype: Broken }];
        }
        const random = Math.random;
        Math.random = () => 0; // no noise: the scores are exact
        try {
          const brain = new Tester(player, run);
          brain.home = player.position();
          await brain.setup();
          const fresh = () => { brain.perception = null; return brain.perceive(); };
          const perception = fresh();
          const scores = Object.fromEntries(brain.behaviours.map((b) => [b.archetype.id, brain.score(b, perception)]));
          const first = brain.choose(perception)?.archetype.id ?? null;
          // The walker runs until the fleer scores switchMargin (0.15) above it and its stickiness (0.1).
          const stepping = brain.step();
          await new Promise((resolve) => setTimeout(resolve, 150));
          world = { a: 0.8, b: 0.5 }; // fleer 1.0 < walker 0.8 + 0.1 + 0.15: no interruption yet
          await new Promise((resolve) => setTimeout(resolve, 250));
          const stillWalking = brain.current.archetype.id;
          world = { a: 0.8, b: 0.6 }; // fleer 1.2 > 1.05
          await stepping;
          fresh();
          await brain.step();
          const second = brain.current.archetype.id;
          world = { a: 0.5, b: 0.25 }; // walker 0.5, fleer 0.5 + stickiness
          const sticky = brain.choose(fresh()).archetype.id;
          // Nothing wants the bot: the running behaviour keeps it on its stickiness alone; with none running, null.
          world = { a: 0, b: 0 };
          const idle = brain.choose(fresh());
          const kept = { id: idle?.archetype.id ?? null, score: idle?.score ?? null };
          const running = brain.current;
          brain.current = null;
          const none = brain.choose(fresh());
          brain.current = running;
          world = { a: 7, b: 0 };
          const clamped = brain.score(brain.behaviours[0], fresh());
          await brain.teardown();
          return {
            traits: brain.traits, shared: brain.behaviours.every((b) => b.archetype.traits === brain.traits),
            behaviourOptions: brain.behaviours[0].archetype.options.thinkMillis, configured: senses.configured,
            friends: perception.friends, scores, first, stillWalking, second, sticky, kept, none, clamped, log, counters,
            problems: [...new Set(problems)], times, actions: brain.actions, stops: player.stops,
          };
        } finally {
          Math.random = random;
        }
`

func TestBrainChoosesByUtilityTimesWeightAndSwitches(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, brainScript)
	sameJSON(t, jsonv.Get(result, "traits"), `{"aggression":0.5,"courage":0.9,"curiosity":0.5,"sociability":0.5,"greed":0.5,"patience":0.5,"skill":0.5}`, "traits")
	sameJSON(t, jsonv.Get(result, "shared"), "true", "every behaviour reads the brain's traits")
	sameJSON(t, jsonv.Get(result, "behaviourOptions"), "40", "run options reach the behaviours")
	sameJSON(t, jsonv.Get(result, "configured"), `{"sightRange":10}`, "the senses option configures the senses")
	sameJSON(t, jsonv.Get(result, "friends"), `["friend"]`, "the run's other bots are friends")
	scores := jsonv.Get(result, "scores")
	if !closeTo(jsonv.Get(scores, "walker"), 0.8) || !closeTo(jsonv.Get(scores, "fleer"), 0.2) ||
		!closeTo(jsonv.Get(scores, "broken"), 0) {
		t.Error("score = clamp(utility) x weight; a utility that throws scores 0:", jsonv.Marshal(scores))
	}
	sameJSON(t, jsonv.Get(result, "problems"), `["broken utility: no utility"]`, "problems")
	sameJSON(t, jsonv.Get(result, "first"), `"walker"`, "first")
	sameJSON(t, jsonv.Get(result, "stillWalking"), `"walker"`, "a behaviour less than switchMargin better does not interrupt")
	sameJSON(t, jsonv.Get(result, "second"), `"fleer"`, "second")
	sameJSON(t, jsonv.Get(result, "sticky"), `"fleer"`, "the running behaviour keeps the bot on a tie")
	sameJSON(t, jsonv.Path(result, "kept", "id"), `"fleer"`, "the running behaviour keeps the bot when nothing wants it")
	if !closeTo(jsonv.Path(result, "kept", "score"), 0.1) {
		t.Error("on its stickiness alone:", jsonv.Marshal(jsonv.Get(result, "kept")))
	}
	sameJSON(t, jsonv.Get(result, "none"), "null", "nothing running and nothing wanted: no choice")
	if !closeTo(jsonv.Get(result, "clamped"), 1) {
		t.Error("utility is clamped to 1:", jsonv.Marshal(jsonv.Get(result, "clamped")))
	}
	sameJSON(t, jsonv.Get(result, "log"),
		`["enter walker","step walker","walker interrupted true","leave walker","enter fleer","step fleer"]`, "log")
	sameJSON(t, jsonv.Path(result, "counters", "tester.chose.walker"), "1", "chose walker")
	sameJSON(t, jsonv.Path(result, "counters", "tester.chose.fleer"), "1", "chose fleer")
	sameJSON(t, jsonv.Path(result, "counters", "tester.interrupted.walker"), "1", "interrupted walker")
	sameJSON(t, jsonv.Get(result, "times"), `["tester.walker","tester.fleer"]`, "time in each behaviour is reported")
	sameJSON(t, jsonv.Get(result, "actions"), "2", "the brain's actions are its behaviours'")
	if stops := numberOf(t, jsonv.Get(result, "stops"), "stops"); stops < 3 {
		t.Error("each switch and the interruption stop the player:", stops)
	}
}

const traitsScript = `
        const { rollTraits } = await import('azaleajs:brain');
        const { TRAITS, neutralTraits } = await import('azaleajs:archetype');
        const personality = { aggression: 0.95, courage: 0.05, curiosity: 0.7 };
        const rolls = [];
        for (let index = 0; index < 2000; index++) {
          rolls.push(rollTraits(personality, 0.15, null));
        }
        const range = {};
        for (const trait of TRAITS) {
          const values = rolls.map((roll) => roll[trait]);
          range[trait] = [Math.min(...values), Math.max(...values)];
        }
        const random = Math.random;
        const draws = [0, 1, 0.5, 0.25, 0.75, 0.9];
        let next = 0;
        Math.random = () => draws[next++ % draws.length];
        const fixedA = rollTraits(personality, 0.2, null);
        next = 0;
        const fixedB = rollTraits(personality, 0.2, null);
        Math.random = random;
        return {
          keys: Object.keys(rolls[0]), traits: TRAITS, range, fixedA, fixedB,
          still: [rollTraits(personality, 0, null), rollTraits(personality, 0, null)],
          exact: rollTraits(personality, 0.5, { patience: 2, greed: -1, courage: 0.33 }),
          neutral: neutralTraits(), distinct: new Set(rolls.map((roll) => JSON.stringify(roll))).size,
        };
`

func TestTraitsRollAroundThePersonalityWithinRange(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, traitsScript)
	sameJSON(t, jsonv.Get(result, "keys"), jsonv.Marshal(jsonv.Get(result, "traits")), "keys")
	sameJSON(t, jsonv.Get(result, "traits"), `["aggression","courage","curiosity","sociability","greed","patience","skill"]`,
		"traits")
	rangeOf := func(name string) (float64, float64) {
		pair := jsonv.Path(result, "range", name)
		return numberOf(t, jsonv.At(pair, 0), name), numberOf(t, jsonv.At(pair, 1), name)
	}
	// personality ± jitter, clamped to 0..1; an untouched trait rolls around 0.5.
	if low, high := rangeOf("aggression"); !(low >= 0.8-1e-9 && high == 1) {
		t.Errorf("aggression %v..%v: clamped at 1", low, high)
	}
	if low, high := rangeOf("courage"); !(low == 0 && high <= 0.2+1e-9) {
		t.Errorf("courage %v..%v: clamped at 0", low, high)
	}
	if low, high := rangeOf("curiosity"); !(low >= 0.55-1e-9 && high <= 0.85+1e-9 && high-low > 0.25) {
		t.Errorf("curiosity %v..%v", low, high)
	}
	for _, name := range []string{"sociability", "greed", "patience", "skill"} {
		if low, high := rangeOf(name); !(low >= 0.35-1e-9 && high <= 0.65+1e-9 && high-low > 0.25) {
			t.Errorf("%s %v..%v", name, low, high)
		}
	}
	if distinct := numberOf(t, jsonv.Get(result, "distinct"), "distinct"); distinct <= 1990 {
		t.Error("every bot rolls its own:", distinct)
	}
	// The same random draws give the same personality: value = base + (draw × 2 − 1) × jitter.
	sameJSON(t, jsonv.Get(result, "fixedA"), jsonv.Marshal(jsonv.Get(result, "fixedB")), "the same draws")
	fixed := jsonv.Get(result, "fixedA")
	for _, check := range []struct {
		name     string
		expected float64
	}{{"aggression", 0.75}, {"courage", 0.25}, {"curiosity", 0.7}, {"sociability", 0.4}, {"greed", 0.6}, {"patience", 0.66}} {
		if !closeTo(jsonv.Get(fixed, check.name), check.expected) {
			t.Errorf("%s: %s (expected %v)", check.name, jsonv.Marshal(jsonv.Get(fixed, check.name)), check.expected)
		}
	}
	// No jitter: exactly the personality over neutral 0.5.
	still := `{"aggression":0.95,"courage":0.05,"curiosity":0.7,"sociability":0.5,"greed":0.5,"patience":0.5,"skill":0.5}`
	sameJSON(t, jsonv.Get(result, "still"), "["+still+","+still+"]", "still")
	// Exact traits win, clamped.
	sameJSON(t, jsonv.Path(result, "exact", "patience"), "1", "exact patience")
	sameJSON(t, jsonv.Path(result, "exact", "greed"), "0", "exact greed")
	sameJSON(t, jsonv.Path(result, "exact", "courage"), "0.33", "exact courage")
	sameJSON(t, jsonv.Get(result, "neutral"),
		`{"aggression":0.5,"courage":0.5,"curiosity":0.5,"sociability":0.5,"greed":0.5,"patience":0.5,"skill":0.5}`, "neutral")
}

const fighterTargetsScript = `
        const { Fighter } = await import('azaleajs:archetypes/fighter');
        const bot = fakeEntity('bot_1', 3, 0);
        const zombie = fakeEntity(null, 5, 0, { kind: 'zombie', category: 'hostile' });
        const cow = fakeEntity(null, 6, 0, { kind: 'cow', category: 'animal' });
        const stranger = fakeEntity('alex', 4, 0);
        const world = (players) => fakePlayer({
          nearestPlayer: (radius, allowed) => players.find((p) => allowed === null || allowed.has(p.username)) ?? null,
          nearestHostile: () => zombie,
          nearestEntity: (accepts) => [cow].find(accepts) ?? null,
        });
        const choose = (options, load, players) => {
          const run = fakeRun(options, { load, botNames: ['me', 'bot_1'] });
          const fighter = new Fighter(world(players), run);
          const target = fighter.chooseTarget({ attacker: null });
          return target ? (target.username ?? target.kind) : null;
        };
        const optionsOf = (options, extra) => {
          const fighter = new Fighter(fakePlayer(), fakeRun(options, extra));
          return [fighter.options.bots, fighter.options.mobs, fighter.options.targets, fighter.options.load];
        };
        return {
          plain: choose({}, false, [stranger, bot]),
          plainNoBots: choose({}, false, [stranger]),
          load: choose({}, true, [bot]),
          loadPvpNoMonster: (() => {
            const run = fakeRun({ pvp: true }, { load: true });
            const fighter = new Fighter(fakePlayer({ nearestPlayer: () => stranger, nearestHostile: () => null }), run);
            return fighter.chooseTarget({ attacker: null })?.username ?? null;
          })(),
          loadNoPvpNoMonster: (() => {
            const run = fakeRun({}, { load: true });
            const fighter = new Fighter(fakePlayer({ nearestPlayer: () => stranger, nearestHostile: () => null, nearestEntity: () => null }), run);
            return fighter.chooseTarget({ attacker: null });
          })(),
          optionsPlain: optionsOf({}, { load: false }),
          optionsLoad: optionsOf({}, { load: true }),
          // The load option wins over the run's flavour either way; the run's options win over loadDefaults.
          optionsOff: optionsOf({ load: false }, { load: true }),
          optionsOn: optionsOf({ load: true }, {}),
          optionsGiven: optionsOf({ bots: true }, { load: true }),
        };
`

// The fighter fights the run's bots only; in a load run (its loadDefaults) it hunts monsters, players only with pvp,
// then animals. A scenario's load: true makes a load run; a --mix plan does not.
func TestFighterTargetsFollowItsFlavour(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, fighterTargetsScript)
	sameJSON(t, jsonv.Get(result, "plain"), `"bot_1"`, "the fighter takes a bot of the run, never a stranger")
	sameJSON(t, jsonv.Get(result, "plainNoBots"), "null", "outside a load run it has no mobs")
	sameJSON(t, jsonv.Get(result, "load"), `"zombie"`, "a load-run fighter takes the monster before any player")
	sameJSON(t, jsonv.Get(result, "loadPvpNoMonster"), `"alex"`, "loadPvpNoMonster")
	sameJSON(t, jsonv.Get(result, "loadNoPvpNoMonster"), "null", "loadNoPvpNoMonster")
	// The defaults have no bots or mobs switch: left out, it fights the run's bots and no mobs.
	sameJSON(t, jsonv.Get(result, "optionsPlain"), `[null,null,"bots",false]`, "optionsPlain")
	sameJSON(t, jsonv.Get(result, "optionsLoad"), `[false,true,"all",true]`, "optionsLoad")
	sameJSON(t, jsonv.Get(result, "optionsOff"), `[null,null,"bots",false]`, "optionsOff")
	sameJSON(t, jsonv.Get(result, "optionsOn"), `[false,true,"all",true]`, "optionsOn")
	sameJSON(t, jsonv.Get(result, "optionsGiven"), `[true,true,"all",true]`, "optionsGiven")

	// A --mix plan is not a load run; a scenario with load: true is.
	mustEval(t, host, 0, "await import('azaleajs:run'); return null;")
	mix, err := host.Call(0, "__azaleajs_plan", jsonv.Obj("mix", "fighter:1", "count", jsonv.Int(2)), 60*time.Second)
	if err != nil {
		t.Fatal("plan:", err)
	}
	sameJSON(t, jsonv.Get(mix, "load"), "false", "a --mix plan")
	skipWithoutPosixPaths(t)
	scenario := filepath.Join(t.TempDir(), "load.scenario.mjs")
	writeFile(t, scenario, "export default { bots: [{ archetype: 'fighter', count: 2 }], load: true };")
	load, err := host.Call(0, "__azaleajs_plan", jsonv.Obj("spec", scenario), 60*time.Second)
	if err != nil {
		t.Fatal("plan:", err)
	}
	sameJSON(t, jsonv.Get(load, "load"), "true", "a load scenario")
	if entries, _ := jsonv.AsArray(jsonv.Get(load, "entries")); len(entries) != 2 {
		t.Error(jsonv.Marshal(load))
	}
}

const chatterScript = `
        const { startChatting } = await import('azaleajs:run');
        const { Chatter, CHAT_COMMANDS, CHAT_LINES } = await import('azaleajs:archetypes/chatter');
        const wanderer = { archetypeId: 'wanderer', player: fakePlayer() };
        const chatter = { archetypeId: 'chatter', player: fakePlayer() };
        startChatting(wanderer, { chatEvery: 0.02, commands: ['/list'] });
        startChatting(chatter, { chatEvery: 0.02, commands: ['/list'] });
        await sleepFor(600);
        wanderer.player.alive = false;
        const wandererCalls = wanderer.player.calls.slice();

        // A load-run chatter talks on its own clock (chatTick, every tick) while it walks; a plain one a line a step.
        const steps = async (load, options) => {
          const player = fakePlayer();
          const archetype = new Chatter(player, fakeRun({ everyMillis: 1, ...options }, { load }));
          if (load) {
            const until = Date.now() + 1500;
            while (Date.now() < until) {
              archetype.chatTick();
              await sleepFor(5);
            }
          } else {
            for (let index = 0; index < 40; index++) {
              await archetype.step();
            }
          }
          return { calls: player.calls, options: archetype.options };
        };
        const load = await steps(true, { everyMillis: 30 });
        const plain = await steps(false, {});
        const given = await steps(true, { commands: ['/spawn'] });
        return {
          wanderSays: wandererCalls.filter((c) => c[0] === 'say').length,
          wanderCommands: wandererCalls.filter((c) => c[0] === 'command').length,
          wanderLinesAreChatLines: wandererCalls.every((c) => c[0] !== 'say' || CHAT_LINES.includes(c[1])),
          chatterExtra: chatter.player.calls.length,
          loadCommands: load.calls.filter((c) => c[0] === 'command').map((c) => c[1]),
          loadSays: load.calls.filter((c) => c[0] === 'say').length,
          loadWalks: load.options.wander,
          loadDefault: load.options.commands,
          plainCommands: plain.calls.filter((c) => c[0] === 'command').length,
          plainWalks: plain.calls.filter((c) => c[0] === 'walkStraight').length,
          givenCommands: [...new Set(given.calls.filter((c) => c[0] === 'command').map((c) => c[1]))],
          defaults: CHAT_COMMANDS,
        };
`

// With chatEvery every bot but chatters says one of CHAT_LINES now and then, never a command. A chatter says a line a
// step and runs no commands by default; in a load run it walks about and talks on its own clock, running one of its
// commands (CHAT_COMMANDS unless given) half the time.
func TestChatEveryAndChatterCommands(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, chatterScript)
	all := jsonv.Marshal(result)
	if says := numberOf(t, jsonv.Get(result, "wanderSays"), "wanderSays"); says < 5 {
		t.Error(all)
	}
	sameJSON(t, jsonv.Get(result, "wanderCommands"), "0", "chatEvery bots never run commands")
	sameJSON(t, jsonv.Get(result, "wanderLinesAreChatLines"), "true", "wanderLinesAreChatLines")
	sameJSON(t, jsonv.Get(result, "chatterExtra"), "0", "chatters talk at their own pace")
	sameJSON(t, jsonv.Get(result, "loadDefault"), `["/list","/help","/me waves","/seed","/time query gametime"]`,
		"loadDefault")
	commands := stringsOf(t, jsonv.Get(result, "loadCommands"))
	if len(commands) < 8 || numberOf(t, jsonv.Get(result, "loadSays"), "loadSays") < 8 {
		t.Error("about half and half:", all)
	}
	defaults := stringsOf(t, jsonv.Get(result, "defaults"))
	for _, command := range commands {
		if !slices.Contains(defaults, command) {
			t.Error(all)
		}
	}
	sameJSON(t, jsonv.Get(result, "loadWalks"), "true", "a load-run chatter walks about")
	sameJSON(t, jsonv.Get(result, "plainCommands"), "0", "plainCommands")
	sameJSON(t, jsonv.Get(result, "plainWalks"), "0", "plainWalks")
	sameJSON(t, jsonv.Get(result, "givenCommands"), `["/spawn"]`, "givenCommands")
}

const explorerScript = `
        const { Explorer } = await import('azaleajs:archetypes/explorer');
        const { Follower } = await import('azaleajs:archetypes/follower');
        const legs = async (load, options, far) => {
          const player = fakePlayer();
          const explorer = new Explorer(player, fakeRun(options, { load }));
          explorer.home = new Vec3(0, 64, 0);
          await explorer.setup();
          const out = [];
          for (let index = 0; index < 30; index++) {
            player.here = new Vec3(far, 64, 0);
            const before = player.position();
            await explorer.step();
            const call = player.calls.filter((c) => c[0] === 'gotoXZ').at(-1);
            out.push(Math.hypot(call[1] - before.x, call[2] - before.z));
          }
          return { lengths: out, turned: explorer.run.counters['explorer.turned-back'] ?? 0 };
        };
        const load = await legs(true, {}, 1000);
        const unbounded = await legs(true, { maxDistance: 0 }, 5000);
        const bounded = await legs(true, { maxDistance: 300 }, 1000);
        const plain = await legs(false, {}, 1000);
        const plainZero = await legs(false, { maxDistance: 0 }, 5000);

        // Followers: bot_0 wanderer, bot_1 idle, bot_2 follower, bot_3 me (a follower), bot_4 wanderer.
        const info = { bot_0: 'wanderer', bot_1: 'idle', bot_2: 'follower', bot_3: 'follower', bot_4: 'wanderer' };
        const names = Object.keys(info);
        const entities = { bot_0: fakeEntity('bot_0', 30, 0), bot_1: fakeEntity('bot_1', 1, 0), bot_2: fakeEntity('bot_2', 2, 0), bot_4: fakeEntity('bot_4', 3, 0) };
        const player = fakePlayer({
          name: 'bot_3',
          nearestNamed: (list) => entities[list[0]] ?? null,
          nearestPlayer: (radius, allowed) => Object.values(entities).filter((e) => allowed.has(e.username)).sort((a, b) => a.position.x - b.position.x)[0] ?? null,
        });
        const run = fakeRun({ leading: true }, { botNames: names, botInfo: (name) => ({ archetype: info[name], index: names.indexOf(name) }) });
        const follower = new Follower(player, run);
        // Without leading: the nearest other bot, whatever it plays.
        const nearestLeader = new Follower(player, fakeRun({}, { botNames: names, botInfo: run.botInfo })).findLeader()?.username;
        const leader = follower.findLeader()?.username;
        const leaders = [...follower.leaderNames()].sort();
        // Without bot_0 in sight, the nearest leader that is not idle or a follower.
        delete entities.bot_0;
        const fallback = follower.findLeader()?.username;
        return { load, unbounded, bounded, plain, plainZero, leader, leaders, fallback, nearestLeader };
`

// The explorer walks 32-block legs and turns back past 256 blocks (maxDistance 0: never); in a load run its legs are
// 48-128 blocks with no limit unless maxDistance gives one. A follower with leading picks a leader by archetype and
// join order, not by name; without it, the nearest bot.
func TestExplorerLegsAndFollowerLeaders(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, explorerScript)
	all := jsonv.Marshal(result)
	lengths := func(key string) []float64 { return numbersOf(t, jsonv.Path(result, key, "lengths")) }
	turned := func(key string) float64 { return numberOf(t, jsonv.Path(result, key, "turned"), key) }
	load := lengths("load")
	longer := false
	for _, leg := range load {
		if leg < 47.9 || leg > 128.1 {
			t.Error("load-run legs are 48-128 blocks:", load)
		}
		longer = longer || leg > 64
	}
	if !longer {
		t.Error(load)
	}
	if turned("load") != 0 {
		t.Error("a load-run explorer has no limit by default")
	}
	if turned("unbounded") != 0 {
		t.Error("maxDistance 0 is no limit")
	}
	if turned("bounded") <= 0 {
		t.Error("maxDistance 300 turns back at 1000 out")
	}
	for _, leg := range lengths("plain") {
		if math.Abs(leg-32) >= 0.01 {
			t.Error("the explorer keeps 32-block legs:", lengths("plain"))
		}
	}
	if turned("plain") <= 0 {
		t.Error("the explorer turns back past 256")
	}
	if turned("plainZero") != 0 {
		t.Error("maxDistance 0 is no limit outside a load run too")
	}
	sameJSON(t, jsonv.Get(result, "nearestLeader"), `"bot_1"`, "without leading a follower takes the nearest bot: "+all)
	sameJSON(t, jsonv.Get(result, "leader"), `"bot_0"`, "with leading, the nearest earlier bot that leads, by archetype")
	sameJSON(t, jsonv.Get(result, "leaders"), `["bot_0","bot_4"]`, "leaders")
	sameJSON(t, jsonv.Get(result, "fallback"), `"bot_4"`, "fallback")
}

const fixedTargetsScript = `
        const { pointOption } = await import('azaleajs:archetype');
        const { Roam } = await import('azaleajs:archetypes/roam');
        const { GoapBrain } = await import('azaleajs:archetypes/goap');
        const { SquadMember } = await import('azaleajs:archetypes/squad');
        let malformed = null;
        try { pointOption({ target: '1,2,x' }, 'target'); } catch (error) { malformed = error.message; }
        const parsed = [
          pointOption({ target: '10,70,-20' }, 'target'), pointOption({ target: '10,-20' }, 'target'),
          pointOption({ target: [1, 2, 3] }, 'target'), pointOption({ anchorX: 5, anchorZ: 6 }, 'anchor'),
          pointOption({}, 'target'),
        ];

        const roamPlayer = fakePlayer();
        const roam = new Roam(roamPlayer, fakeRun({ target: '10,70,-20', finish: false, planDelayMillis: 0 }));
        await roam.setup();
        await roam.step();
        roamPlayer.here = new Vec3(10, 70, -20);
        await roam.step();
        const roamXZ = fakePlayer();
        const flat = new Roam(roamXZ, fakeRun({ targetX: 7, targetZ: 8, planDelayMillis: 0 }));
        await flat.setup();
        await flat.step();

        const shared = new Map();
        let members = 0;
        const squadPlayer = () => fakePlayer({
          sharedIncrement: () => ++members,
          sharedSetIfAbsent: (key, value) => { if (!shared.has(key)) shared.set(key, value); return shared.get(key); },
        });
        const anchors = [];
        for (let index = 0; index < 5; index++) {
          const member = new SquadMember(squadPlayer(), fakeRun({ squadSize: 4, anchor: '100,64,200' }));
          await member.setup();
          anchors.push(member.anchor);
        }

        const goapPlayer = fakePlayer({ client: { on() {}, off() {} } });
        const brain = new GoapBrain(goapPlayer, fakeRun({ target: '40,-12' }));
        brain.home = new Vec3(0, 64, 0);
        await brain.setup();
        brain.domain.sensors = [];
        brain.perceive = () => ({});
        brain.sense();
        const first = brain.intent.objective;
        const { Predicates } = await import('azaleajs:goap');
        brain.blackboard.set(Predicates.AT_OBJECTIVE, true);
        brain.sense();
        return {
          malformed, parsed,
          roam: roamPlayer.calls.filter((c) => c[0] !== 'stop'), roamCounters: roam.run.counters,
          flat: roamXZ.calls,
          anchors,
          goap: [first.x, first.y, first.z], goapKept: brain.intent.objective === first,
        };
`

// Fixed targets from options, in the forms a command line gives them: roam and goap with target, squad with anchor.
func TestFixedTargetsFromOptions(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, fixedTargetsScript)
	if malformed, _ := jsonv.AsString(jsonv.Get(result, "malformed")); !strings.Contains(malformed, "not a point") {
		t.Error(jsonv.Marshal(result))
	}
	sameJSON(t, jsonv.Get(result, "parsed"),
		`[{"x":10,"y":70,"z":-20},{"x":10,"y":null,"z":-20},{"x":1,"y":2,"z":3},{"x":5,"y":null,"z":6},null]`, "parsed")
	sameJSON(t, jsonv.Get(result, "roam"), `[["goto",10,70,-20,1.5,30000]]`, "roam walks there once, then stays")
	sameJSON(t, jsonv.Path(result, "roamCounters", "roam.reached-target"), "1", "roam.reached-target")
	sameJSON(t, jsonv.Get(result, "flat"), `[["gotoXZ",7,8,1.5,30000]]`, "flat")
	// Squads of four: the first at the anchor, the second 8 blocks east.
	sameJSON(t, jsonv.At(jsonv.Get(result, "anchors"), 0), `{"x":100,"y":64,"z":200}`, "anchor 0")
	sameJSON(t, jsonv.At(jsonv.Get(result, "anchors"), 3), `{"x":100,"y":64,"z":200}`, "anchor 3")
	sameJSON(t, jsonv.At(jsonv.Get(result, "anchors"), 4), `{"x":108,"y":64,"z":200}`, "anchor 4")
	sameJSON(t, jsonv.Get(result, "goap"), "[40,64,-12]", "goap's objective, at the bot's height")
	sameJSON(t, jsonv.Get(result, "goapKept"), "true", "the fixed objective stays once reached")
}

const brainDebugScript = `
        const { Brain } = await import('azaleajs:brain');
        const { Archetype } = await import('azaleajs:archetype');
        class Busy extends Archetype {
          static id = 'busy';
          utility() { return 0.6; }
          async step() { await this.pause(20); }
        }
        class Thinker extends Brain {
          static id = 'thinker';
          static behaviours = [{ archetype: Busy }];
        }
        const lines = [];
        const log = console.log;
        console.log = (...args) => lines.push(args.join(' '));
        try {
          const brain = new Thinker(fakePlayer(), fakeRun());
          brain.home = new Vec3(0, 64, 0);
          await brain.setup();
          await brain.step();
        } finally {
          console.log = log;
        }
        return lines;
`

// AZALEAJS_BOTS_DEBUG=1 prints each brain's traits and every change of mind; without it a brain prints nothing.
func TestBrainDebugLinesFollowAzaleajsBotsDebug(t *testing.T) {
	t.Setenv("AZALEAJS_BOTS_DEBUG", "")
	if err := os.Unsetenv("AZALEAJS_BOTS_DEBUG"); err != nil {
		t.Fatal(err)
	}
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	sameJSON(t, evalWithFakes(t, host, brainDebugScript), "[]", "no debug lines without AZALEAJS_BOTS_DEBUG")
	t.Setenv("AZALEAJS_BOTS_DEBUG", "1")
	lines := stringsOf(t, evalWithFakes(t, host, brainDebugScript))
	traits, change := false, false
	for _, line := range lines {
		traits = traits || strings.HasPrefix(line, "[brain] me is aggression ")
		change = change || strings.HasPrefix(line, "[brain] me: nothing -> busy (")
	}
	if !traits || !change {
		t.Error(lines)
	}
}

const fixedTargetsEndScript = `
        const { Roam } = await import('azaleajs:archetypes/roam');
        const { GoapBrain, Predicates } = await import('azaleajs:goap');
        const { SquadMember } = await import('azaleajs:archetypes/squad');
        const ending = (options) => {
          const finished = [];
          return [finished, fakeRun({ planDelayMillis: 0, ...options }, { finish: (reason) => finished.push(reason) })];
        };
        const out = {};

        // roam with a target: there, then it ends.
        const [walked, walkRun] = ending({ target: '10,70,-20' });
        const walker = fakePlayer();
        const roam = new Roam(walker, walkRun);
        await roam.setup();
        await roam.step();
        walker.here = new Vec3(10, 70, -20);
        await roam.step();
        out.roamArrived = walked;
        // Its timeoutMillis.
        const [late, lateRun] = ending({ target: '10,70,-20', timeoutMillis: 0 });
        const slow = new Roam(fakePlayer(), lateRun);
        await slow.setup();
        await sleepFor(5);
        await slow.step();
        out.timedOut = late;
        // finish=false: it stays.
        const [stays, stayRun] = ending({ target: '0,64,0', finish: false });
        const stayer = new Roam(fakePlayer(), stayRun);
        await stayer.setup();
        await stayer.step();
        out.stays = stays;
        // roam without a target never ends on its own.
        const [roams, roamRun] = ending({});
        const roamer = new Roam(fakePlayer({ groundNear: () => null }), roamRun);
        await roamer.setup();
        await roamer.step();
        out.roams = roams;
        // planDelayMillis (2 s by default) before the first walk.
        const delayed = new Roam(fakePlayer(), fakeRun({ target: '10,70,-20' }));
        const before = Date.now();
        await delayed.setup();
        out.planDelay = Date.now() - before;

        // goap with a target: its objective reached ends it.
        const [planned, goapRun] = ending({ target: '40,-12' });
        const brain = new GoapBrain(fakePlayer({ client: { on() {}, off() {} } }), goapRun);
        brain.home = new Vec3(0, 64, 0);
        await brain.setup();
        brain.domain.sensors = [];
        brain.perceive = () => ({});
        brain.blackboard.set(Predicates.AT_OBJECTIVE, true);
        for (let tick = 0; tick < 5; tick++) brain.tick();
        out.goapArrived = planned;

        // squad with an anchor: the shelter built ends it; goal 'idle' and a squad without an anchor do not.
        const squad = (options) => {
          const [finished, run] = ending(options);
          const shared = new Map([['squad.0.complete', true]]);
          let members = 0;
          const member = new SquadMember(fakePlayer({
            sharedIncrement: () => ++members,
            sharedGet: (key) => shared.get(key) ?? null,
            sharedSet: (key, value) => shared.set(key, value),
            sharedSetIfAbsent: (key, value) => { if (!shared.has(key)) shared.set(key, value); return shared.get(key); },
            lookAround: async () => {},
          }), run);
          member.setup();
          return [member, finished];
        };
        const [builder, built] = squad({ anchor: '0,64,0' });
        await builder.step();
        out.squadBuilt = built;
        const [idler, idled] = squad({ anchor: '0,64,0', goal: 'idle' });
        await idler.step();
        out.squadIdle = idled;
        const [loose, unanchored] = squad({});
        await loose.step();
        out.unanchored = unanchored;
        return out;
`

// Fixed targets end when they are done: roam with target once there, goap with target once its objective is reached,
// squad with anchor once the shelter stands, or when timeoutMillis runs out; finish: false keeps them playing. A squad
// with goal 'idle' does not end.
func TestFixedTargetsEndWhenDone(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, fixedTargetsEndScript)
	sameJSON(t, jsonv.Get(result, "roamArrived"), `["arrived"]`, "roamArrived")
	sameJSON(t, jsonv.Get(result, "timedOut"), `["timed out"]`, "timedOut")
	sameJSON(t, jsonv.Get(result, "stays"), "[]", "stays")
	sameJSON(t, jsonv.Get(result, "roams"), "[]", "roams")
	if delay := numberOf(t, jsonv.Get(result, "planDelay"), "planDelay"); delay < 1990 {
		t.Error(jsonv.Marshal(result))
	}
	sameJSON(t, jsonv.Get(result, "goapArrived"), `["arrived"]`, "goapArrived")
	sameJSON(t, jsonv.Get(result, "squadBuilt"), `["shelter built"]`, "squadBuilt")
	sameJSON(t, jsonv.Get(result, "squadIdle"), "[]", "squadIdle")
	sameJSON(t, jsonv.Get(result, "unanchored"), "[]", "unanchored")
}

const mixPartsScript = `
        const { Mix } = await import('azaleajs:mix');
        const { Archetype } = await import('azaleajs:archetype');
        const seen = [];
        class Part extends Archetype {
          static defaults = { pace: 1, label: 'part' };
          async setup() { seen.push(['setup', this.id, this.options.label, this.options.pace, this.options.loud, this.home?.x]); }
          async step() { this.actions++; if (this.options.label === 'b' && this.actions === 2) this.errors++; seen.push(['step', this.id]); }
          onMessage(text) { seen.push(['message', this.id, text]); }
          onDeath() { seen.push(['death', this.id]); }
          async teardown() { seen.push(['teardown', this.id, this.player.name]); }
        }
        class Talker extends Part { static id = 'talker'; }
        class Walker extends Part { static id = 'walker'; static defaults = { pace: 2, label: 'walk' }; }
        class Regular extends Mix {
          static id = 'regular';
          static parts = [{ archetype: Talker, weight: 3, options: { label: 'a' } }, { archetype: Walker, options: { label: 'b' } }];
        }
        // Rolls spread over [0, 1): three quarters land on the talker (weight 3), one on the walker (weight 1, the default).
        const rolls = [0.1, 0.9, 0.5, 0.7, 0.3, 0.8, 0.05, 0.6];
        let roll = 0;
        const run = fakeRun({ loud: true }, { random: () => rolls[roll++ % rolls.length] });
        const mix = new Regular(fakePlayer(), run);
        mix.home = new Vec3(7, 64, 0);
        await mix.setup();
        for (let step = 0; step < 8; step++) {
          await mix.step();
        }
        const steps = seen.filter((entry) => entry[0] === 'step').map((entry) => entry[1]);
        mix.onMessage('hi');
        mix.onDeath();
        mix.usePlayer(fakePlayer({ name: 'again' }));
        await mix.teardown();
        return {
          setups: seen.filter((entry) => entry[0] === 'setup'),
          steps,
          actions: mix.actions,
          errors: mix.errors,
          after: seen.filter((entry) => ['message', 'death', 'teardown'].includes(entry[0])),
        };
`

// azaleajs:mix: an archetype made of weighted parts on one player. Each part is set up with its options over its
// defaults (the run's last); each step hands over to a part chosen by weight; the Mix's actions and errors are its
// parts'; a rejoin's new player, chat lines, deaths and the teardown reach every part.
func TestMixRunsWeightedParts(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, mixPartsScript)
	sameJSON(t, jsonv.Get(result, "setups"), `[["setup","talker","a",1,true,7],["setup","walker","b",2,true,7]]`,
		"each part: its defaults, the part's options, the run's; the Mix's home")
	sameJSON(t, jsonv.Get(result, "steps"),
		`["talker","walker","talker","talker","talker","walker","talker","talker"]`, "a roll under 3/4 is the talker")
	sameJSON(t, jsonv.Get(result, "actions"), "8", "actions")
	sameJSON(t, jsonv.Get(result, "errors"), "1", "the parts' errors")
	sameJSON(t, jsonv.Get(result, "after"), `[["message","talker","hi"],["message","walker","hi"],["death","talker"],`+
		`["death","walker"],["teardown","talker","again"],["teardown","walker","again"]]`, "after")
}

// An unknown brain profile is refused before the first bot joins (the plan checks every bot's options) instead of
// falling back to the default profile.
func TestAnUnknownBrainProfileIsRefused(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	mustEval(t, host, 0, "await import('azaleajs:run'); return null;")
	plan := func(options string) error {
		host.Shared.SetSettings(mustParse(t, `{"options":`+options+`}`))
		_, err := host.Call(0, "__azaleajs_plan", jsonv.Obj("mix", "autonomous:1", "count", jsonv.Int(2)), 60*time.Second)
		return err
	}
	err := plan(`{"profile":"berserker"}`)
	if err == nil || !strings.Contains(err.Error(), "unknown brain profile 'berserker'; registered: default, forager, skirmisher") {
		t.Error("an unknown profile:", err)
	}
	err = plan(`{"profiles":["forager","nope"]}`)
	if err == nil || !strings.Contains(err.Error(), "unknown brain profile 'nope'") {
		t.Error("an unknown profile among several:", err)
	}
	if err := plan(`{"profiles":["forager","skirmisher"]}`); err != nil {
		t.Error(err)
	}
	if err := plan(`{}`); err != nil {
		t.Error(err)
	}
	// A brain made without a run (a script's own) refuses it in setup.
	result := evalWithFakes(t, host, `
        const { GoapBrain } = await import('azaleajs:goap');
        const brain = new GoapBrain(fakePlayer({ client: { on() {}, off() {} } }), fakeRun({ profile: 'berserker' }));
        try { await brain.setup(); return null; } catch (error) { return error.message; }
	`)
	if message, _ := jsonv.AsString(result); !strings.HasPrefix(message, "unknown brain profile 'berserker'") {
		t.Error(jsonv.Marshal(result))
	}
}

const botContextScript = `
        const { BotContext, Run, stopBots } = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        const { report } = await import('azaleajs:report');
        const { Archetype } = await import('azaleajs:archetype');
        const plan = { name: 'shared-plan', file: null, durationMillis: 5000, joinEveryMillis: 100 };
        const record = (name) => ({ name, planName: plan.name, plan, archetypeId: 'idle', random: Math.random });
        native.addBotName('bot_a');
        native.addBotName('bot_b');
        const a = new BotContext(record('bot_a'), {}, false);
        const b = new BotContext(record('bot_b'), {}, false);
        a.shared.note = 'kept';
        a.shared.checkText('bot_a', 'chat', 'An internal error occurred while attempting to perform this command');
        const process = {
          same: a.shared === b.shared, note: b.shared.note, name: a.shared.name,
          reportIsShared: a.report === a.shared.report, scenario: a.shared.report.scenario,
          host: a.shared.host, port: a.shared.port,
          durationMillis: a.shared.durationMillis, joinEveryMillis: a.shared.joinEveryMillis,
          botNames: a.shared.botNames, stopping: a.shared.stopping,
          checked: Object.keys(report.toJson([]).problems).length > 0,
          methods: ['checkText', 'rejoin', 'anyoneOnline', 'echoesBots', 'stop'].every((name) => typeof a.shared[name] === 'function'),
        };
        await stopBots();
        process.nextRun = new BotContext(record('bot_c'), {}, false).shared !== a.shared;

        class Probe extends Archetype { static id = 'probe'; }
        const run = new Run({ name: 'shared-run', duration: '1s', joinEveryMillis: 10, bots: [{ archetype: Probe }] });
        let seen = null;
        run.connect = async (bot) => {
          const player = fakePlayer({ name: bot.name, quit() { this.alive = false; } });
          bot.player = player;
          bot.joined = true;
          return player;
        };
        const started = run.start(new Map([['probe', Probe]]));
        await sleepFor(100);
        const archetype = run.bots[0].archetype;
        seen = { shared: archetype.run.shared === run, report: archetype.report === run.report, names: archetype.run.botNames === run.botNames };
        run.stopping = true;
        await started;
        return { process, run: seen };
`

// A bot's context has shared, the run it plays in. A Run's archetypes see the Run itself (its report, stop flag, bot
// names); a run of the command line gives every bot of a runtime one object for the run (what one bot keeps on it the
// others see), with the run's name, report, where it goes and its checks, and a new one for the next run.
func TestBotContextSharedIsTheRun(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	connection := host.Shared.Connection()
	connection.Address = "127.0.0.1:25599"
	host.Shared.SetConnection(connection)
	host.Shared.SetSettings(mustParse(t, `{"options":{},"joinTimeoutMillis":3000}`))
	result := evalWithFakes(t, host, botContextScript)
	sameJSON(t, jsonv.Get(result, "process"), `{"same":true,"note":"kept","name":"shared-plan","reportIsShared":true,`+
		`"scenario":"shared-plan","host":"127.0.0.1","port":25599,"durationMillis":5000,"joinEveryMillis":100,`+
		`"botNames":["bot_a","bot_b"],"stopping":false,"checked":true,"methods":true,"nextRun":true}`, "process")
	sameJSON(t, jsonv.Get(result, "run"), `{"shared":true,"report":true,"names":true}`, "run")
}

const archetypeDefaultsScript = `
        const weapons = ['netherite_sword', 'diamond_sword', 'iron_sword', 'stone_sword', 'wooden_sword', 'netherite_axe', 'diamond_axe', 'iron_axe'];
        const NATURAL = ['stone', 'cobblestone', 'deepslate', 'dirt', 'grass_block', 'sand', 'gravel', 'oak_log', 'birch_log',
          'spruce_log', 'coal_ore', 'iron_ore', 'copper_ore', 'deepslate_iron_ore', 'deepslate_coal_ore'];
        const LINES = ['hi all', 'anyone want to team up?', 'gg', 'where is spawn?', 'lol', 'nice build', 'brb', 'how do I start?'];
        const TEXT = ['', ' ', '/', '//', '/ ', '&kbroken', '{0}', '<red>hi</red>', '%s', '\u202ereversed', 'ä ö ü 漢字 😀', 'x'.repeat(256)];
        const BLOCKS = ['chest', 'barrel', 'crafting_table', 'anvil', 'enchanting_table', 'lectern', 'smithing_table',
          'ender_chest', 'stonecutter', 'loom', 'cartography_table', 'grindstone', 'note_block', 'oak_sign', 'lever',
          'stone_button', 'oak_button'];
        const NPC_KINDS = ['villager', 'wandering_trader', 'armor_stand', 'mannequin', 'interaction'];
        const ODD_ARGUMENTS = ['', 'help', '?', '0', '-1', '999999999', 'nobody', '"', 'a'.repeat(80), '@a', '../..'];
        const CONTAINERS = ['chest', 'trapped_chest', 'barrel', 'shulker_box', 'ender_chest'];
        // Each archetype's static defaults (brawler, casual, scout, socialite and survivor are Brains with none of their
        // own).
        const DEFAULTS = {
          builder: { blocks: null, height: 3, maxBlocks: 24 },
          chaos: { everyMillis: 150, text: TEXT },
          chatter: { lines: LINES, everyMillis: 15000 },
          clicker: { blocks: BLOCKS, npcs: NPC_KINDS, clicksPerMenu: 3, depth: 2, searchRadius: 12 },
          commander: { commands: null, skip: [], arguments: ODD_ARGUMENTS, waitMillis: 1200, everyMillis: 1500 },
          eat: { hungryAt: 16 },
          explorer: { legBlocks: 32, maxDistance: 256 },
          fighter: { targets: 'bots', searchRadius: 32, weapons },
          flee: { safeDistance: 24, legBlocks: 12, triesBeforeGivingUp: 3, giveUpMillis: 5000 },
          follower: { leader: null, distance: 3, searchRadius: 64 },
          fuzzer: { skip: [], only: null, suggestChance: 0.35, tabEvery: 3, waitMillis: 1500, everyMillis: 700, log: null },
          gatherer: { containers: CONTAINERS, take: false, searchRadius: 16 },
          hide: { searchRadius: 10, waitMillis: 3000, giveUpMillis: 5000, threatRange: 16 },
          hopper: { stayMillis: 15000, switchCommands: [] },
          hunter: { mobs: null, class: null, tier: null, searchRadius: 24, wanderRadius: 32 },
          idler: { lookEveryMillis: 8000 },
          investigate: { freshMillis: 20000 },
          miner: { blocks: NATURAL, searchRadius: 16, maxBlocks: 32 },
          wanderer: { radius: 24, restMillis: 2000 },
        };
        const differ = {};
        for (const [id, expected] of Object.entries(DEFAULTS)) {
          const Class = Object.values(await import('azaleajs:archetypes/' + id)).find((value) => typeof value === 'function' && value.id === id);
          const plain = JSON.stringify(Class.defaults);
          if (plain !== JSON.stringify(expected)) {
            differ[id] = Class.defaults;
            continue;
          }
          const archetype = new Class(fakePlayer({ client: {} }), fakeRun({}));
          const { load, ...options } = archetype.options;
          if (JSON.stringify(options) !== JSON.stringify(expected)) {
            differ[id + ' (run)'] = options;
          }
        }

        const stopped = (options = {}) => fakeRun(options, { stopping: true, random: () => 0.99 });
        const out = { differ };
        // The miner: nothing it wants near is a walk near home, not a tunnel; a block out of reach is walked to by an
        // ordinary route (2 blocks, 15 s).
        const { Miner } = await import('azaleajs:archetypes/miner');
        const nothing = fakePlayer({ nearestBlock: () => null, randomPointNear: () => new Vec3(5, 64, 5), dig: async () => { throw new Error('dug'); } });
        const miner = new Miner(nothing, stopped());
        await miner.setup();
        await miner.step();
        out.minerSearch = nothing.calls.map((c) => c[0]);
        out.minerCounters = Object.keys(miner.run.counters).sort();
        const far = { name: 'stone', kind: 'stone', position: new Vec3(9, 63, 0) };
        const walker = fakePlayer({ nearestBlock: () => far, canReach: () => false });
        const farMiner = new Miner(walker, stopped());
        await farMiner.setup();
        await farMiner.step();
        out.minerApproach = walker.calls;
        // The builder with no blocks: no gathering, it waits.
        const { Builder } = await import('azaleajs:archetypes/builder');
        const empty = fakePlayer({ items: () => [], nearestBlock: () => { throw new Error('gathers'); } });
        const builder = new Builder(empty, stopped());
        await builder.setup();
        await builder.step();
        out.builder = { calls: empty.calls.map((c) => c[0]), counters: Object.keys(builder.run.counters).sort() };
        const loadBuilder = new Builder(fakePlayer(), fakeRun({}, { load: true }));
        out.loadBuilder = [loadBuilder.options.rules, loadBuilder.options.buildItem, loadBuilder.options.load];
        // The wanderer: a route that does not get there is given up, no leg on the keys; with style 'mixed' it walks one.
        const { Wanderer } = await import('azaleajs:archetypes/wanderer');
        const wander = async (options) => {
          const player = fakePlayer({ randomPointNear: () => new Vec3(10, 64, 10), async gotoXZ() { this.calls.push(['gotoXZ']); return 'no path'; } });
          const wanderer = new Wanderer(player, fakeRun({ restMillis: 0, ...options }, { random: () => 0.99 }));
          wanderer.home = new Vec3(0, 64, 0);
          await wanderer.step();
          return player.calls.map((c) => c[0]);
        };
        out.wanderer = await wander({});
        out.wandererMixed = await wander({ style: 'mixed' });
        return out;
`

// Outside a load run every archetype runs with its static defaults exactly, and the behaviour behind them: the miner
// digs the nearest block it wants and does not tunnel, the builder out of blocks waits instead of gathering, the
// wanderer gives a route up instead of walking a leg on the keys. The load flavour comes with a load run
// (loadDefaults) or an option.
func TestArchetypeDefaultsAndPlainBehaviour(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, archetypeDefaultsScript)
	sameJSON(t, jsonv.Get(result, "differ"), "{}", "the defaults, exactly")
	sameJSON(t, jsonv.Get(result, "minerSearch"), `["gotoXZ"]`, "nothing to mine: a walk, no tunnel")
	sameJSON(t, jsonv.Get(result, "minerCounters"), `["miner.nothing-to-mine","miner.search"]`, "minerCounters")
	sameJSON(t, jsonv.Get(result, "minerApproach"), `[["goto",9,63,0,2,15000]]`, "an ordinary route to the block")
	sameJSON(t, jsonv.Get(result, "builder"), `{"calls":[],"counters":["builder.no-blocks"]}`, "builder")
	sameJSON(t, jsonv.Get(result, "loadBuilder"), `["load","cobblestone",true]`, "loadBuilder")
	sameJSON(t, jsonv.Get(result, "wanderer"), `["gotoXZ"]`, "the wanderer gives a route up")
	sameJSON(t, jsonv.Get(result, "wandererMixed"), `["gotoXZ","walkStraight"]`, "wandererMixed")
}

// A scenario's after(report, bots) gets the run's live bot records and its report: a bot of the runtime is its record
// (archetype instance, player, joined; actions read through), a bot of another runtime its summary with archetypeId,
// and the report is the run's shared one.
func TestAfterGetsTheLiveBotRecords(t *testing.T) {
	skipWithoutPosixPaths(t)
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	file := filepath.Join(t.TempDir(), "test-after", "after.scenario.mjs")
	writeFile(t, file, `export default {
          bots: [],
          async after(report, bots) {
            globalThis.afterSaw = bots.map((bot) => ({
              name: bot.name,
              archetypeId: bot.archetypeId,
              instance: typeof bot.archetype === 'object',
              text: String(bot.archetype),
              actions: bot.actions,
              joined: bot.joined,
              live: bot === globalThis.liveRecord,
            }));
            globalThis.kinds = bots.map((bot) => bot.archetype).sort().join(',');
            report.count('after-ran');
          },
        };`)
	mustEval(t, host, 0, `
        const run = await import('azaleajs:run');
        const { Archetype } = await import('azaleajs:archetype');
        class Idle extends Archetype { static id = 'idle'; }
        const archetype = Object.create(Idle.prototype);
        archetype.actions = 3;
        archetype.errors = 0;
        const record = { name: 'here_0', archetypeId: 'idle', archetype, player: null, joined: true, loop: null, rejoining: false };
        run.bots.push(record);
        globalThis.liveRecord = record;
        return null;
	`)
	summaries := mustParse(t, `[
		{"name":"here_0","archetype":"idle","joined":true,"actions":3,"errors":0,"ended":"online"},
		{"name":"there_1","archetype":"wanderer","joined":true,"actions":5,"errors":0,"ended":"online"}]`)
	plan := jsonv.Obj("name", "after", "kind", "scenario", "file", file)
	if _, err := host.Call(0, "__azaleajs_after", jsonv.Obj("plan", plan, "bots", summaries), 60*time.Second); err != nil {
		t.Fatal("after:", err)
	}
	saw := mustEval(t, host, 0, "return { saw: globalThis.afterSaw, kinds: globalThis.kinds };")
	sameJSON(t, jsonv.Get(saw, "saw"), `[
		{"name":"here_0","archetypeId":"idle","instance":true,"text":"idle","actions":3,"joined":true,"live":true},
		{"name":"there_1","archetypeId":"wanderer","instance":false,"text":"wanderer","actions":5,"joined":true,"live":false}]`,
		"saw")
	sameJSON(t, jsonv.Get(saw, "kinds"), `"idle,wanderer"`, "kinds")
	var ran jsonv.Value
	host.Shared.WithReport(func(report *Report) {
		ran = jsonv.Path(report.ToJSON(nil), "counters", "after-ran")
	})
	sameJSON(t, ran, "1", "the report is the run's shared one")
}

// The set of fellow bots that perceive() hands over is made anew only when the run's names changed.
func TestFriendsAreTheRunsOtherBots(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := evalWithFakes(t, host, `
		const { Archetype } = await import('azaleajs:archetype');
		const { native } = await import('azaleajs:runtime');
		const known = { get botNames() { return JSON.parse(native.botNames()); }, get _namesVersion() { return native.botNamesVersion(); } };
		const friendsOf = (archetype) => {
		  let given = null;
		  archetype.player.senses.perceive = (friends) => { given = friends; return { at: 0 }; };
		  archetype.perceive();
		  return given;
		};
		const run = Object.defineProperties(fakeRun(), Object.getOwnPropertyDescriptors(known));
		const archetype = new Archetype(fakePlayer(), run);
		native.addBotName('me');
		native.addBotName('first');
		const before = friendsOf(archetype);
		const again = friendsOf(archetype);
		native.addBotName('second');
		const after = friendsOf(archetype);
		class Loner extends Archetype {
		  otherBots() { return new Set(['nobody']); }
		}
		const plain = new Archetype(fakePlayer(), fakeRun({}, { botNames: ['me', 'one'] }));
		const others = archetype.otherBots();
		others.add('stranger');
		return { before: [...before], same: before === again, after: [...after], own: [...friendsOf(new Loner(fakePlayer(), run))],
		  plain: [...friendsOf(plain)], fresh: [...friendsOf(archetype)] };`)
	want := `{"before":["first"],"same":true,"after":["first","second"],"own":["nobody"],"plain":["one"],"fresh":["first","second"]}`
	if got := jsonv.Marshal(result); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
