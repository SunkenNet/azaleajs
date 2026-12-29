package engine

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func goalsHost(t *testing.T) *js.Host {
	t.Helper()
	e := Start()
	t.Cleanup(e.Close)
	return startJSHost(t, e, "goals")
}

func goalsRequireGameData(t *testing.T) {
	t.Helper()
	if !GameDataAvailableOffline() {
		t.Skip("no cached server jar (scripts/server.sh fetch)")
	}
}

// goalsFakes is a fake player, run and client for archetypes and reactions: it records what is done to it.
const goalsFakes = `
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
function fakeClient(extra = {}) {
  const calls = [];
  return Object.assign(new EventEmitter(), {
    calls, time: { dayTime: 1000 }, thundering: false,
    stopPathfinding() { calls.push(['stopPathfinding']); },
    stopMining() { calls.push(['stopMining']); },
    setDirection(yRot, xRot) { calls.push(['look', Math.round(yRot), Math.round(xRot)]); },
    direction: () => ({ yRot: 0, xRot: 0 }),
    setJumping(on) { calls.push(['jump', on]); },
    setCrouching(on) { calls.push(['crouch', on]); },
    walk(direction) { calls.push(['walk', direction]); },
    stopMoving() { calls.push(['stopMoving']); },
    physics: () => ({ velocity: new Vec3(0, 0, 0.3), inWater: false, inLava: false, onGround: true }),
    pathfinderState: () => ({ hasGoal: false }),
    airSupply: () => 20,
    onFire: () => false,
    viewVector: () => new Vec3(0, 0, 1),
    inventory: () => ({ playerItems: () => extra.items ?? [] }),
    hunger: () => ({ food: 10 }),
    async equip(kind) { calls.push(['equip', kind]); },
    async consumeHeld() { calls.push(['eat']); },
    useItem() { calls.push(['use']); },
  }, extra);
}
function fakePlayer(client = fakeClient(), extra = {}) {
  const calls = [];
  return Object.assign(new EventEmitter(), {
    name: 'me', alive: true, calls, here: new Vec3(0.5, 64, 0.5), client,
    senses: { perceive: () => ({}), configure() {}, heard: () => null, refreshBody() {} },
    position() { return this.here.clone(); },
    distanceTo(point) { return this.here.distanceTo(new Vec3(point.x, point.y, point.z)); },
    stop() { calls.push(['stop']); },
    async walkStraight(yRot, millis, sprint) { calls.push(['walkStraight', Math.round(yRot), millis, sprint]); await sleepFor(5); return 1; },
    async goto(point, range, timeout) { calls.push(['goto', point.x, point.y, point.z]); return 'arrived'; },
    async lookAt() {},
    entities: () => [],
  }, extra);
}
`

func goalsEvalWithFakes(t *testing.T, host *js.Host, code string) jsonv.Value {
	t.Helper()
	return evalJS(t, host, goalsFakes+"\n"+code)
}

func goalsAt(value jsonv.Value, path ...any) jsonv.Value {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			value = jsonv.Get(value, key)
		case int:
			value = jsonv.At(value, key)
		}
	}
	return value
}

// goalsNum is NaN for anything but a number, so every comparison with it fails as Rust's unwrap would.
func goalsNum(value jsonv.Value) float64 {
	number, ok := jsonv.AsF64(value)
	if !ok {
		return math.NaN()
	}
	return number
}

func goalsNumbers(t *testing.T, value jsonv.Value) []float64 {
	t.Helper()
	list, ok := jsonv.AsArray(value)
	if !ok {
		t.Fatalf("not an array: %s", jsonv.Marshal(value))
	}
	numbers := make([]float64, 0, len(list))
	for _, entry := range list {
		number, ok := jsonv.AsF64(entry)
		if !ok {
			t.Fatalf("not a number: %s", jsonv.Marshal(entry))
		}
		numbers = append(numbers, number)
	}
	return numbers
}

func goalsStrings(t *testing.T, value jsonv.Value) []string {
	t.Helper()
	list, ok := jsonv.AsArray(value)
	if !ok {
		t.Fatalf("not an array: %s", jsonv.Marshal(value))
	}
	texts := make([]string, 0, len(list))
	for _, entry := range list {
		text, ok := jsonv.AsString(entry)
		if !ok {
			t.Fatalf("not a string: %s", jsonv.Marshal(entry))
		}
		texts = append(texts, text)
	}
	return texts
}

// goalsEqual is serde_json's Value equality: objects regardless of key order, numbers by value.
func goalsEqual(a, b jsonv.Value) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case jsonv.Number:
		y, ok := b.(jsonv.Number)
		return ok && x.Float64() == y.Float64()
	case []jsonv.Value:
		y, ok := b.([]jsonv.Value)
		if !ok || len(x) != len(y) {
			return false
		}
		for index := range x {
			if !goalsEqual(x[index], y[index]) {
				return false
			}
		}
		return true
	case *jsonv.Object:
		y, ok := b.(*jsonv.Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, key := range x.Keys() {
			left, _ := x.Get(key)
			right, found := y.Get(key)
			if !found || !goalsEqual(left, right) {
				return false
			}
		}
		return true
	}
	return false
}

func goalsSame(t *testing.T, got jsonv.Value, want string) bool {
	t.Helper()
	parsed, err := jsonv.Parse(want)
	if err != nil {
		t.Fatalf("bad expected JSON %s: %v", want, err)
	}
	return goalsEqual(got, parsed)
}

// From nothing an iron pickaxe comes from smelted raw iron, mined with stone from wood; carried items are used
// first; a nether star has no plan.
func TestGoalsNeedTreeForSampleTargets(t *testing.T) {
	goalsRequireGameData(t)
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { planObtain, worldFor, nextStep, describePlan } = await import('azaleajs:obtain');
        const { classes } = await import('azaleajs:classes');
        await classes();
        const flat = (node, out = []) => { out.push(node.how + ' ' + node.item + (node.block ? ' <' + node.block : '') + (node.tool ? ' [' + node.tool + ']' : '')); node.children.forEach((child) => flat(child, out)); return out; };
        const pickaxe = planObtain('iron_pickaxe', 1, worldFor());
        const ready = planObtain('iron_pickaxe', 1, worldFor({ have: new Map([['iron_ingot', 3], ['stick', 2], ['crafting_table', 1]]) }));
        const planks = planObtain('stick', 4, worldFor({ have: new Map([['oak_planks', 2]]) }));
        const star = planObtain('nether_star', 1, worldFor());
        return {
          pickaxe: flat(pickaxe), finite: Number.isFinite(pickaxe.cost), first: nextStep(pickaxe).how + ' ' + nextStep(pickaxe).item,
          ready: flat(ready), readyNext: nextStep(ready)?.how ?? null,
          planks: flat(planks), star: star.how, starCost: star.cost, lines: describePlan(pickaxe).length,
        };
        `)
	shown := jsonv.Marshal(result)
	pickaxe := goalsStrings(t, goalsAt(result, "pickaxe"))
	has := func(prefix string) bool {
		return slices.ContainsFunc(pickaxe, func(line string) bool { return strings.HasPrefix(line, prefix) })
	}
	if finite, _ := jsonv.AsBool(goalsAt(result, "finite")); !finite {
		t.Errorf("%s", shown)
	}
	if len(pickaxe) == 0 || pickaxe[0] != "craft iron_pickaxe" {
		t.Errorf("%q", pickaxe)
	}
	if !has("smelt iron_ingot") {
		t.Errorf("iron from the furnace: %q", pickaxe)
	}
	if !slices.ContainsFunc(pickaxe, func(line string) bool {
		return strings.HasPrefix(line, "mine raw_iron") && strings.Contains(line, "[stone_pickaxe]")
	}) {
		t.Errorf("%q", pickaxe)
	}
	if !(has("craft stone_pickaxe") && has("craft wooden_pickaxe") && has("craft furnace")) {
		t.Errorf("%q", pickaxe)
	}
	if !slices.ContainsFunc(pickaxe, func(line string) bool {
		return strings.HasPrefix(line, "mine") && strings.Contains(line, "_log")
	}) {
		t.Errorf("%q", pickaxe)
	}
	if first, _ := jsonv.AsString(goalsAt(result, "first")); !strings.HasSuffix(first, "_log") {
		t.Errorf("from nothing the first step is a log: %s", shown)
	}
	if goalsAt(result, "ready", 0) != "craft iron_pickaxe" {
		t.Errorf("%s", shown)
	}
	ready := goalsStrings(t, goalsAt(result, "ready"))
	for _, line := range ready[1:] {
		if !strings.HasPrefix(line, "have") {
			t.Errorf("%s", shown)
		}
	}
	if goalsAt(result, "readyNext") != "craft" {
		t.Errorf("%s", shown)
	}
	if !goalsSame(t, goalsAt(result, "planks"), `["craft stick", "have oak_planks"]`) {
		t.Errorf("%s", shown)
	}
	if goalsAt(result, "star") != "none" {
		t.Errorf("%s", shown)
	}
}

// A goal list expands with its facets and rest, and the run's options override weights and parameters.
func TestGoalsGoalParametersMergeWithTheRunsOptions(t *testing.T) {
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { expandGoals } = await import('azaleajs:pursuit');
        const { loadGoals } = await import('azaleajs:load');
        const { Survival } = await import('azaleajs:archetypes/survival');
        const known = await loadGoals();
        const plain = expandGoals(Survival.goals, known, {});
        const tuned = expandGoals(Survival.goals, known, { 'obtain.item': 'bread', 'obtain.count': '8', 'obtain.tier': '1,3',
          goalWeights: { hunt: 3 }, 'explore.weight': '0', goalParams: { food: { points: 40 } }, rest: 0.2 });
        const pick = (list, id) => list.filter((entry) => entry.id === id).map((entry) => ({ weight: entry.weight, params: entry.params, rest: entry.rest }));
        const facet = expandGoals([{ facet: 'story', weight: 4 }], known, {});
        return {
          ids: [...new Set(plain.map((entry) => entry.id))].sort(), known: [...known.keys()].sort(),
          tools: pick(plain, 'tools'), obtain: pick(tuned, 'obtain'), hunt: pick(tuned, 'hunt'), explore: pick(tuned, 'explore'),
          food: pick(tuned, 'food'), plainObtain: pick(plain, 'obtain'),
          storyFacet: facet.filter((entry) => !entry.rest).map((entry) => entry.id).sort(), storyRest: facet.filter((entry) => entry.rest).length,
        };
        `)
	shown := jsonv.Marshal(result)
	if !goalsEqual(goalsAt(result, "ids"), goalsAt(result, "known")) {
		t.Errorf("every goal is in the list (rest): %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "tools"), `[
		{ "weight": 10, "params": { "tier": "wooden", "stage": 2 }, "rest": false },
		{ "weight": 10, "params": { "tier": "stone", "stage": 3 }, "rest": false },
		{ "weight": 10, "params": { "tier": "iron", "kit": ["pickaxe"], "stage": 6 }, "rest": false }
	]`) {
		t.Errorf("tools: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "plainObtain"), `[{ "weight": 0.05, "params": {}, "rest": true }]`) {
		t.Errorf("rest weight: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "obtain"),
		`[{ "weight": 0.2, "params": { "item": "bread", "count": 8, "tier": [1, 3] }, "rest": true }]`) {
		t.Errorf("flat options, numbers and lists parsed, the run's rest: %s", shown)
	}
	if goalsNum(goalsAt(result, "hunt", 0, "weight")) != 3 {
		t.Errorf("hunt: %s", shown)
	}
	if goalsNum(goalsAt(result, "explore", 0, "weight")) != 0 {
		t.Errorf("explore: %s", shown)
	}
	if goalsNum(goalsAt(result, "food", 0, "params", "points")) != 40 {
		t.Errorf("food 0: %s", shown)
	}
	if goalsNum(goalsAt(result, "food", 1, "params", "points")) != 40 {
		t.Errorf("food 1: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "storyFacet"), `["bed", "furnace", "gear", "settle", "shelter", "tools"]`) {
		t.Errorf("story facet: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "storyRest")) >= 4) {
		t.Errorf("the rest of the goals get 0.02: %s", shown)
	}
}

// The next goal is drawn by weight x reachability x opportunity; a done or unreachable goal never; a later story
// stage only once the earlier one is done.
func TestGoalsWeightedChoiceWithRestAndStages(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { Pursuit, expandGoals } = await import('azaleajs:pursuit');
        const { Goal } = await import('azaleajs:goals');
        const flags = { doneC: false, firstDone: false };
        class A extends Goal { static id = 'a'; static facet = 'test'; }
        class B extends Goal { static id = 'b'; static facet = 'test'; }
        class C extends Goal { static id = 'c'; static facet = 'test'; done() { return flags.doneC; } }
        class Never extends Goal { static id = 'never'; static facet = 'test'; reachability() { return 0; } }
        class First extends Goal { static id = 'first'; static facet = 'story'; static stage = 1; done() { return flags.firstDone; } }
        class Second extends Goal { static id = 'second'; static facet = 'story'; static stage = 2; }
        const known = new Map([A, B, C, Never].map((goal) => [goal.id, goal]));
        let seed = 7;
        const random = () => { seed = (seed * 16807) % 2147483647; return seed / 2147483647; };
        const make = (list, knownGoals) => {
          const pursuit = new Pursuit(fakePlayer(), fakeRun({}, { random }));
          pursuit.progress = { done: new Set(), failures: new Map(), stations: {}, log: [] };
          pursuit.entries = expandGoals(list, knownGoals, {});
          for (const entry of pursuit.entries) { entry.instance = new entry.Goal(entry.params); entry.fails = 0; entry.coolUntil = 0; }
          pursuit.forced = null;
          pursuit.ctx = pursuit.makeContext();
          pursuit.perception = { animals: [], hostiles: [], food: 20 };
          pursuit.perceive = () => pursuit.perception;
          return pursuit;
        };
        const pursuit = make([{ goal: 'a', weight: 6 }, { goal: 'b', weight: 3 }, { rest: 1 }], known);
        const counts = {};
        for (let index = 0; index < 4000; index++) {
          const id = pursuit.choose()?.id ?? 'none';
          counts[id] = (counts[id] ?? 0) + 1;
        }
        flags.doneC = true;
        const afterDone = new Set();
        for (let index = 0; index < 500; index++) afterDone.add(pursuit.choose()?.id);
        const story = make([{ goal: 'first', weight: 1 }, { goal: 'second', weight: 1 }], new Map([[First.id, First], [Second.id, Second]]));
        const before = new Set();
        for (let index = 0; index < 200; index++) before.add(story.choose()?.id);
        flags.firstDone = true;
        const after = new Set();
        for (let index = 0; index < 200; index++) after.add(story.choose()?.id);
        return { counts, afterDone: [...afterDone].sort(), before: [...before], after: [...after] };
        `)
	shown := jsonv.Marshal(result)
	count := func(id string) float64 {
		number, ok := jsonv.AsF64(goalsAt(result, "counts", id))
		if !ok {
			return 0
		}
		return number / 4000
	}
	if math.Abs(count("a")-0.6) >= 0.04 {
		t.Errorf("a: %s", shown)
	}
	if math.Abs(count("b")-0.3) >= 0.04 {
		t.Errorf("b: %s", shown)
	}
	if math.Abs(count("c")-0.1) >= 0.03 {
		t.Errorf("rest gives C its weight: %s", shown)
	}
	if count("never") != 0 {
		t.Errorf("an unreachable goal is never drawn: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "afterDone"), `["a", "b"]`) {
		t.Errorf("a done goal is not drawn: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "before"), `["first"]`) {
		t.Errorf("stage 2 waits for stage 1: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "after"), `["second"]`) {
		t.Errorf("after: %s", shown)
	}
}

// Under a Brain a firing reaction stops the goal at once; the same goal resumes afterwards, its needs looked at again.
func TestGoalsAReactionInterruptsAGoalThatResumes(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { Brain } = await import('azaleajs:brain');
        const { Pursuit } = await import('azaleajs:pursuit');
        const { Goal } = await import('azaleajs:goals');
        const { Reaction } = await import('azaleajs:reactions');
        const log = [];
        const world = { danger: false, needsChecked: 0, runs: 0 };
        class Long extends Goal {
          static id = 'long';
          static facet = 'test';
          needs() { world.needsChecked++; return []; }
          done() { return world.runs >= 2 && !world.danger; }
          async run(ctx) {
            this.needs(ctx);
            world.runs++;
            log.push('run ' + world.runs);
            const until = Date.now() + 600;
            while (Date.now() < until) {
              if (ctx.stopping) { log.push('stopped'); return { ok: false, reason: 'stopped' }; }
              await sleepFor(10);
            }
            return { ok: true };
          }
        }
        class Danger extends Reaction {
          static id = 'danger';
          trigger(perception) { return perception.danger ? 0.9 : 0; }
          async run(ctx) { log.push('reacted'); world.danger = false; }
        }
        class Tester extends Brain {
          static id = 'tester';
          static goals = [{ goal: Long }, { rest: 0 }];
          static behaviours = [{ archetype: Pursuit }];
          static reactions = [Danger];
        }
        const client = fakeClient();
        const player = fakePlayer(client);
        player.senses = { configure() {}, perceive: () => ({ at: Date.now(), danger: world.danger, animals: [], hostiles: [], threat: null, health: 20 }), refreshBody() {} };
        const run = fakeRun({ traits: { skill: 1 }, jitter: 0 });
        const brain = new Tester(player, run);
        await brain.setup();
        const pursuit = brain.behaviours[0].archetype;
        const goalBefore = () => pursuit.current?.instance;
        const loop = (async () => { for (let index = 0; index < 12 && !pursuit.progress.done.has('long'); index++) await brain.step(); })();
        await sleepFor(250);
        const first = goalBefore();
        world.danger = true;
        await loop;
        return { log, needsChecked: world.needsChecked, sameGoal: first !== undefined, counters: run.counters, done: [...pursuit.progress.done] };
        `)
	shown := jsonv.Marshal(result)
	log := goalsStrings(t, goalsAt(result, "log"))
	if len(log) < 4 {
		t.Fatalf("%s", shown)
	}
	if !slices.Equal(log[:4], []string{"run 1", "stopped", "reacted", "run 2"}) {
		t.Errorf("%s", shown)
	}
	if !(goalsNum(goalsAt(result, "needsChecked")) >= 2) {
		t.Errorf("needs looked at again on resume: %s", shown)
	}
	if goalsNum(goalsAt(result, "counters", "tester.reaction.danger")) != 1 {
		t.Errorf("%s", shown)
	}
	if goalsNum(goalsAt(result, "counters", "pursuit.goal.long")) != 1 {
		t.Errorf("the same goal resumed, not chosen again: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "done"), `["long"]`) {
		t.Errorf("%s", shown)
	}
}

// Each bundled reaction from a fed perception or event: fuse, lava, drowning, fire, starving, edge.
func TestGoalsReactionsTriggerAndAct(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { loadReactions } = await import('azaleajs:load');
        const { registry } = await import('azaleajs:registry');
        const { HAZARD } = await import('azaleajs:senses');
        const { ItemStack } = await import('azaleajs:item');
        const { BlockState } = await import('azaleajs:block');
        const { PlaceMemory } = await import('azaleajs:senses');
        const known = await loadReactions();
        const base = (extra = {}) => ({ position: new Vec3(0.5, 64, 0.5), fuse: null, explosive: null, inLava: false, hazards: 0, edges: 0,
          air: 20, eyesInWater: false, inWater: false, onFire: false, health: 20, food: 20, foodItem: null, falling: false,
          hurtRecently: false, nearestHazard: { tier: 0, x: 0, y: 0, z: 0 }, places: new PlaceMemory(), ...extra });
        const make = (id, client = fakeClient(), heard = null) => {
          const player = fakePlayer(client);
          player.senses.heard = () => heard;
          const archetype = { player, traits: { skill: 1 }, senses: player.senses, count() {}, perception: null };
          return new (known.get(id))(archetype, {});
        };
        const ctxFor = (reaction, perception) => ({ archetype: reaction.archetype, player: reaction.player, client: reaction.client, perception,
          event: null, reaction, stopping: false, count() {} });
        const out = {};
        // A fuse 3 blocks off: run away from it (south of the bot: it heads north), 20 off: nothing.
        const fuse = { kind: 'fuse', at: Date.now(), record: 0, position: new Vec3(0.5, 64, 3.5) };
        const explosive = make('explosive', fakeClient(), fuse);
        out.fuseNear = explosive.trigger(base({ fuse }), { name: 'sound' });
        out.fuseFar = make('explosive', fakeClient(), null).trigger(base({ fuse: { ...fuse, position: new Vec3(0.5, 64, 30) } }), null);
        await explosive.run(ctxFor(explosive, base({ fuse })));
        out.fled = explosive.player.calls.find((call) => call[0] === 'walkStraight');
        // An exploding mob closing in.
        const creeper = make('explosive');
        creeper.trigger(base({ explosive: { distance: 3.5, gone: false } }), null);
        out.closing = creeper.trigger(base({ explosive: { distance: 3, gone: false } }), null);
        // Lava: in it; beside the feet; a block turning to lava where it digs.
        const lava = make('lava');
        out.lava = [lava.trigger(base({ inLava: true }), null), lava.trigger(base({ hazards: HAZARD.LAVA_NEAR }), null), lava.trigger(base(), null)];
        const update = (kind, x) => ({ name: 'blockUpdate', data: { position: new Vec3(x, 64, 2), state: BlockState.fromId(registry().block(kind).defaultState) } });
        out.breakthrough = lava.trigger(base(), update('lava', 1));
        out.notLava = [make('lava').trigger(base(), update('lava', 20)), make('lava').trigger(base(), update('stone', 1))];
        const heading = (reaction) => reaction.player.calls.find((call) => call[0] === 'walkStraight')?.[1];
        await lava.run({ ...ctxFor(lava, base()), event: update('lava', 1) });
        out.lavaActs = [lava.client.calls.some((call) => call[0] === 'stopMining'), heading(lava)];
        // One it missed is not what it runs from later: that is the lava it sees then, west of it.
        const later = make('lava');
        later.trigger(base(), update('lava', 1));
        await later.run(ctxFor(later, base({ nearestHazard: { tier: 9, x: -2, y: 64, z: 0 } })));
        out.lavaLater = heading(later);
        // Drowning: air 4 of 20 under water.
        const drowning = make('drowning');
        out.drowning = [drowning.trigger(base({ eyesInWater: true, air: 4 })), drowning.trigger(base({ eyesInWater: true, air: 15 }))];
        drowning.options.swimMillis = 50;
        await drowning.run(ctxFor(drowning, base()));
        out.swam = drowning.client.calls.filter((call) => call[0] === 'jump').map((call) => call[1]);
        // Fire: burning, burning when hurt, standing in fire; with water known it goes there.
        const fire = make('fire');
        out.fire = [fire.trigger(base({ onFire: true })), fire.trigger(base({ onFire: true, health: 5 })), fire.trigger(base({ hazards: HAZARD.FIRE }))];
        const places = new PlaceMemory();
        const { CLASS } = await import('azaleajs:classes');
        places.note(CLASS.block.liquid, 0, 3, 64, 0, new Vec3(0, 64, 0), Date.now());
        await fire.run(ctxFor(fire, base({ places })));
        out.toWater = fire.player.calls.find((call) => call[0] === 'goto');
        // Starving: food 4 with bread and beef: the bread (5 points) over the rotten flesh.
        const items = [new ItemStack('rotten_flesh', 3), new ItemStack('bread', 2), new ItemStack('cookie', 1)];
        const starving = make('starving', fakeClient({ items }));
        const bread = items[1];
        out.starving = [starving.trigger(base({ food: 4, foodItem: bread })), starving.trigger(base({ food: 15, health: 8, foodItem: bread })), starving.trigger(base({ food: 4 }))];
        await starving.run(ctxFor(starving, base({ food: 4, foodItem: bread })));
        out.ate = starving.client.calls.filter((call) => call[0] === 'equip' || call[0] === 'eat');
        // An edge: a cliff south (+z, bit 0) while moving south and not on a path; on a path, nothing.
        const edge = make('edge');
        out.edge = edge.trigger(base({ edges: 1 }));
        const pathing = make('edge', fakeClient({ pathfinderState: () => ({ hasGoal: true }) }));
        out.edgePathing = pathing.trigger(base({ edges: 1 }));
        out.edgeBehind = make('edge').trigger(base({ edges: 2 }));
        edge.options.crouchMillis = 10;
        await edge.run(ctxFor(edge, base({ edges: 1 })));
        out.crouched = edge.client.calls.filter((call) => call[0] === 'crouch').map((call) => call[1]);
        return out;
        `)
	shown := jsonv.Marshal(result)
	if goalsNum(goalsAt(result, "fuseNear")) != 1 {
		t.Errorf("fuseNear: %s", shown)
	}
	if goalsNum(goalsAt(result, "fuseFar")) != 0 {
		t.Errorf("fuseFar: %s", shown)
	}
	if math.Abs(goalsNum(goalsAt(result, "fled", 1))) != 180 {
		t.Errorf("away from z 3.5 is north (-z), yRot 180: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "closing")) > 0.85) {
		t.Errorf("closing: %s", shown)
	}
	if !slices.Equal(goalsNumbers(t, goalsAt(result, "lava")), []float64{1, 0.8, 0}) {
		t.Errorf("lava: %s", shown)
	}
	if goalsNum(goalsAt(result, "breakthrough")) != 0.9 {
		t.Errorf("breakthrough: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "notLava"), `[0, 0]`) {
		t.Errorf("lava far off, stone beside it: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "lavaActs"), `[true, 153]`) {
		t.Errorf("stops the dig and runs away from the lava, to the north-west: %s", shown)
	}
	if goalsNum(goalsAt(result, "lavaLater")) != -90 {
		t.Errorf("runs east, from the lava it sees: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "drowning", 0)) > 0.6 && goalsNum(goalsAt(result, "drowning", 1)) == 0) {
		t.Errorf("drowning: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "swam"), `[true, false]`) {
		t.Errorf("jump held, then let go: %s", shown)
	}
	if !slices.Equal(goalsNumbers(t, goalsAt(result, "fire")), []float64{0.7, 0.95, 0.8}) {
		t.Errorf("fire: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "toWater"), `["goto", 3.5, 64, 0.5]`) {
		t.Errorf("toWater: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "starving", 0)) > 0.7) {
		t.Errorf("starving: %s", shown)
	}
	if goalsNum(goalsAt(result, "starving", 1)) != 0.6 {
		t.Errorf("starving 1: %s", shown)
	}
	if goalsNum(goalsAt(result, "starving", 2)) != 0 {
		t.Errorf("nothing to eat: nothing to do: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "ate"), `[["equip", "bread"], ["eat"]]`) {
		t.Errorf("ate: %s", shown)
	}
	if goalsNum(goalsAt(result, "edge")) != 0.75 {
		t.Errorf("edge: %s", shown)
	}
	if goalsNum(goalsAt(result, "edgePathing")) != 0 {
		t.Errorf("edgePathing: %s", shown)
	}
	if goalsNum(goalsAt(result, "edgeBehind")) != 0 {
		t.Errorf("a cliff behind it is no matter: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "crouched"), `[true, false]`) {
		t.Errorf("crouched: %s", shown)
	}
}

// What it perceives raises a goal: food when hungry and animals are in sight; the night only at night.
func TestGoalsOpportunityRaisesAGoalsWeight(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { scoreEntry } = await import('azaleajs:pursuit');
        const { loadGoals } = await import('azaleajs:load');
        const known = await loadGoals();
        const Food = known.get('food');
        const Night = known.get('night');
        const client = fakeClient();
        const ctx = { client, player: fakePlayer(client), progress: { stations: {} } };
        const entry = (Goal, params = {}) => ({ weight: 1, instance: Object.assign(new Goal(params), { done: () => false }) });
        const fed = { food: 20, animals: [] };
        const hungry = { food: 6, animals: [{}] };
        const food = entry(Food);
        const night = entry(Night);
        const day = scoreEntry(night, ctx, fed, 0);
        client.time.dayTime = 15000;
        return { fed: scoreEntry(food, ctx, fed, 0), hungry: scoreEntry(food, ctx, hungry, 0), day, night: scoreEntry(night, ctx, fed, 0) };
        `)
	shown := jsonv.Marshal(result)
	fed := goalsNum(goalsAt(result, "fed"))
	hungry := goalsNum(goalsAt(result, "hungry"))
	if !(fed > 0 && hungry > fed*4) {
		t.Errorf("hungry, with animals in sight: %s", shown)
	}
	if goalsNum(goalsAt(result, "day")) != 0 {
		t.Errorf("the night goal by day: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "night")) >= 10) {
		t.Errorf("and at night: %s", shown)
	}
}

// The skill trait: the reaction delay (580 ms at 0, 80 at 1, give or take a quarter) and the miss rate.
func TestGoalsSkillSetsTheReactionDelayAndMisses(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { reactionDelay, missChance, Reflexes, Reaction } = await import('azaleajs:reactions');
        class Always extends Reaction { static id = 'always'; trigger() { return 1; } }
        const due = (skill, draw) => {
          const archetype = { options: {}, traits: { skill }, random: () => draw, count() {}, problem() {}, wake() {}, player: fakePlayer() };
          const reflexes = new Reflexes(archetype, []);
          reflexes.reactions = [new Always(archetype)];
          const pending = reflexes.check({}, null);
          return pending ? pending.dueAt - Date.now() : null;
        };
        return {
          delays: [reactionDelay(1, () => 0.5), reactionDelay(0, () => 0.5), reactionDelay(0, () => 0), reactionDelay(0, () => 0.999)],
          misses: [missChance(0), missChance(1), missChance(0.5)],
          sharp: due(1, 0.5), clumsyMissed: due(0, 0.1), clumsy: due(0, 0.5),
        };
        `)
	shown := jsonv.Marshal(result)
	if goalsNum(goalsAt(result, "delays", 0)) != 80 {
		t.Errorf("delays 0: %s", shown)
	}
	if goalsNum(goalsAt(result, "delays", 1)) != 580 {
		t.Errorf("delays 1: %s", shown)
	}
	if goalsNum(goalsAt(result, "delays", 2)) != 435 {
		t.Errorf("delays 2: %s", shown)
	}
	if !(math.Abs(goalsNum(goalsAt(result, "delays", 3))-725) <= 1) {
		t.Errorf("delays 3: %s", shown)
	}
	if !slices.Equal(goalsNumbers(t, goalsAt(result, "misses")), []float64{0.3, 0, 0.15}) {
		t.Errorf("misses: %s", shown)
	}
	if sharp := goalsNum(goalsAt(result, "sharp")); !(sharp >= 75 && sharp <= 85) {
		t.Errorf("sharp: %s", shown)
	}
	if goalsAt(result, "clumsyMissed") != nil {
		t.Errorf("a draw under the miss rate misses: %s", shown)
	}
	if clumsy := goalsNum(goalsAt(result, "clumsy")); !(clumsy >= 570 && clumsy <= 585) {
		t.Errorf("clumsy: %s", shown)
	}
}

// The class table: everything classified, the members of each class as in the reviewed snapshot the Rust tests
// kept (testdata/classes.txt), tier spot checks, rule replacement, the engine's copy.
func TestGoalsClassTableClassifiesEverything(t *testing.T) {
	goalsRequireGameData(t)
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { rebuild, loadRules, mergeRules, KINDS, describe } = await import('azaleajs:classes');
        const { native } = await import('azaleajs:runtime');
        const rules = await loadRules();
        const table = await rebuild(rules);
        const snapshot = [];
        for (const kind of Object.keys(KINDS)) {
          for (const name of KINDS[kind].classes) {
            const members = table.members(kind, name);
            snapshot.push(kind + ' ' + name + ' (' + members.length + '): ' + members.join(' '));
          }
        }
        const spot = {
          creeper: table.entity('creeper'), zombie: table.entity('zombie'), skeleton: table.entity('skeleton'), enderman: table.entity('enderman'),
          cow: table.entity('cow'), villager: table.entity('villager'), warden: table.entity('warden'), item: table.entity('item'),
          iron_ore: table.block('iron_ore'), deepslate_diamond_ore: table.block('deepslate_diamond_ore'), lava: table.block('lava'),
          torch: table.block('torch'), oak_log: table.block('oak_log'), stone: table.block('stone'), white_bed: table.block('white_bed'),
          iron_pickaxe: table.item('iron_pickaxe'), bread: table.item('bread'), cobblestone: table.item('cobblestone'), coal: table.item('coal'),
        };
        // A user rule with a bundled id replaces it in place; a new one goes before the rule it names.
        const changed = mergeRules([...rules], [{ id: 'entity.hostile', kind: 'entity', tiers: { zombie: 9 }, class: 'hostile' },
          { id: 'mine.pigs', kind: 'entity', names: ['pig'], class: 'neutral', tier: 3, before: 'entity.friendly' }]);
        const custom = await rebuild(changed);
        const after = { zombie: custom.entity('zombie'), pig: custom.entity('pig'), creeper: custom.entity('creeper') };
        const shared = JSON.parse(native.classTableGet());
        await rebuild(rules);
        return { unclassified: table.unclassified, snapshot: snapshot.join('\n') + '\n', spot, after, sharedBlocks: shared.blocks.length, registryBlocks: (await import('azaleajs:registry')).registry().blocks.length };
        `)
	if !goalsSame(t, goalsAt(result, "unclassified"), `{ "entity": [], "block": [], "item": [] }`) {
		t.Errorf("every entry has a class: %s", jsonv.Marshal(goalsAt(result, "unclassified")))
	}
	spot := goalsAt(result, "spot")
	is := func(name, class string, tier int) {
		t.Helper()
		if goalsAt(spot, name, "class") != class {
			t.Errorf("%s: %s", name, jsonv.Marshal(goalsAt(spot, name)))
		}
		if goalsNum(goalsAt(spot, name, "tier")) != float64(tier) {
			t.Errorf("%s: %s", name, jsonv.Marshal(goalsAt(spot, name)))
		}
	}
	is("creeper", "hostile", 8)
	is("zombie", "hostile", 4)
	is("skeleton", "hostile", 6)
	is("enderman", "neutral", 7)
	is("cow", "friendly", 4)
	is("villager", "friendly", 6)
	is("warden", "boss", 14)
	is("item", "drop", 0)
	is("iron_ore", "resource", 4)
	is("deepslate_diamond_ore", "resource", 8)
	is("lava", "hazard", 9)
	is("torch", "light", 14)
	is("oak_log", "resource", 1)
	is("stone", "filler", 0)
	is("white_bed", "bed", 3)
	is("iron_pickaxe", "tool", 4)
	is("bread", "food", 5)
	is("cobblestone", "block", 0)
	is("coal", "fuel", 2)
	flags := func(name string) []string { return goalsStrings(t, goalsAt(spot, name, "flags")) }
	if !slices.Contains(flags("creeper"), "explodes") {
		t.Errorf("creeper flags %q", flags("creeper"))
	}
	if !(slices.Contains(flags("skeleton"), "ranged") && slices.Contains(flags("skeleton"), "undead")) {
		t.Errorf("skeleton flags %q", flags("skeleton"))
	}
	if !slices.Contains(flags("enderman"), "lookProvoked") {
		t.Errorf("enderman flags %q", flags("enderman"))
	}
	if !(slices.Contains(flags("cow"), "breeds") && slices.Contains(flags("villager"), "trades")) {
		t.Errorf("cow %q villager %q", flags("cow"), flags("villager"))
	}
	if goalsNum(goalsAt(spot, "iron_ore", "toolTier")) != 1 {
		t.Errorf("iron needs a stone pickaxe: %s", jsonv.Marshal(goalsAt(spot, "iron_ore")))
	}
	if goalsNum(goalsAt(spot, "deepslate_diamond_ore", "toolTier")) != 2 {
		t.Errorf("%s", jsonv.Marshal(goalsAt(spot, "deepslate_diamond_ore")))
	}
	if !slices.Contains(flags("cobblestone"), "placeable") {
		t.Errorf("cobblestone flags %q", flags("cobblestone"))
	}
	after := goalsAt(result, "after")
	if goalsNum(goalsAt(after, "zombie", "tier")) != 9 {
		t.Errorf("a later rule with the same id replaces it: %s", jsonv.Marshal(after))
	}
	if goalsAt(after, "pig", "class") != "neutral" {
		t.Errorf("a new rule before the bundled one wins: %s", jsonv.Marshal(after))
	}
	if goalsAt(after, "creeper", "class") != "other" {
		t.Errorf("the replaced rule no longer names it: unclassified: %s", jsonv.Marshal(after))
	}
	if !goalsEqual(goalsAt(result, "sharedBlocks"), goalsAt(result, "registryBlocks")) {
		t.Errorf("the engine holds one record per block: %s %s",
			jsonv.Marshal(goalsAt(result, "sharedBlocks")), jsonv.Marshal(goalsAt(result, "registryBlocks")))
	}

	snapshot, _ := jsonv.AsString(goalsAt(result, "snapshot"))
	if os.Getenv("AZALEAJS_UPDATE_SNAPSHOTS") == "1" {
		if err := os.WriteFile(filepath.Join("testdata", "classes.txt"), []byte(snapshot), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expectedBytes, err := os.ReadFile(filepath.Join("testdata", "classes.txt"))
	if err != nil {
		t.Fatalf("the reviewed class snapshot: %v", err)
	}
	// A Windows checkout gives the snapshot CRLF line ends; it is LF in git.
	expected := strings.ReplaceAll(string(expectedBytes), "\r\n", "\n")
	if expected != snapshot {
		nowLines := strings.Split(snapshot, "\n")
		wasLines := strings.Split(expected, "\n")
		var changed []string
		for index := 0; index < min(len(nowLines), len(wasLines)); index++ {
			if nowLines[index] != wasLines[index] {
				line := []rune(nowLines[index])
				changed = append(changed, string(line[:min(len(line), 160)]))
			}
		}
		t.Fatalf("the class members changed (run with AZALEAJS_UPDATE_SNAPSHOTS=1 and review the difference): %q", changed)
	}
}

// Bounded memory: a full entity memory drops the lowest score; places keep the best K per class.
func TestGoalsMemoryEvictionKeepsTheHigherScore(t *testing.T) {
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { EntityMemory, PlaceMemory } = await import('azaleajs:senses');
        const { pack, CLASS } = await import('azaleajs:classes');
        const { Vec3 } = await import('azaleajs:vec3');
        const here = new Vec3(0, 64, 0);
        // The memory first: a `+"`now`"+` before its base would be no time at all to it (stamps from the base on).
        const memory = new EntityMemory(2);
        const now = Date.now();
        const ravager = pack(CLASS.entity.hostile, 10, 0);
        const chicken = pack(CLASS.entity.friendly, 3, 0);
        const claim = (id, record, x) => {
          const slot = memory.claim(id, record, now, here, x, 64, 0);
          if (slot >= 0) { memory.setPosition(slot, x, 64, 0); memory.views[slot].seenAt = now; }
          return slot;
        };
        claim(1, ravager, 40);
        claim(2, chicken, 1);
        const third = claim(3, chicken, 2);
        const fourth = claim(4, ravager, 3);
        const ids = memory.values().map((view) => view.id).sort();
        const places = new PlaceMemory(2);
        const coal = 2;
        const notes = [
          places.note(CLASS.block.resource, coal, 10, 60, 0, here, now),
          places.note(CLASS.block.resource, coal, 11, 60, 1, here, now),
          places.note(CLASS.block.resource, coal, -20, 50, 0, here, now),
          places.note(CLASS.block.resource, coal, 5, 60, 5, here, now),
          places.note(CLASS.block.resource, 8, 30, 12, 0, here, now),
        ];
        const list = places.list('resource', here).map((place) => [place.tier, place.x]);
        return { ids, third, fourth, notes, list, bytes: memory.bytes, placeBytes: new PlaceMemory().bytes };
        `)
	shown := jsonv.Marshal(result)
	if goalsNum(goalsAt(result, "third")) != -1 {
		t.Errorf("a chicken beside it does not push out what scores higher: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "ids"), `[1, 4]`) {
		t.Errorf("the ravager far off stays; the chicken gave way to a nearer one: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "notes"), `[true, false, true, false, true]`) {
		t.Errorf("notes: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "list"), `[[2, 10], [8, 30]]`) {
		t.Errorf("the diamond took the far coal's slot: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "bytes")) < 100) {
		t.Errorf("bytes: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "placeBytes")) < 1200) {
		t.Errorf("placeBytes: %s", shown)
	}
}

// Perception on a simulated bot: an entity ahead is seen, one behind its head or a wall is not; the scan sees an
// exposed ore (not a buried one), lava near, the light, and stays in budget.
func TestGoalsPerceptionSceneOnASimulatedBot(t *testing.T) {
	// The ores are places by their class, which the server jar's data gives.
	goalsRequireGameData(t)
	e := StartSimulated()
	t.Cleanup(e.Close)
	host := startJSHost(t, e, "senses")
	bot := jsSimBot(t, e, host, `
        const { Client } = await import('azaleajs:client');
        const { Player } = await import('azaleajs:player');
        const { classes } = await import('azaleajs:classes');
        await classes();
        const client = Client.join({ username: 'sim_senses', simulated: true });
        globalThis.client = client;
        globalThis.spawned = false;
        client.on('spawn', () => { globalThis.spawned = true; });
        const player = new Player({ name: 'sim_senses' });
        player.client = client;
        globalThis.player = player;
        return client._id;
        `, 0, 0)
	waitJS(t, host, "return globalThis.spawned && client.position().y < 64.1;", 10*time.Second)
	evalJS(t, host, "player.onFirstSpawn(client); return null;")
	set := func(x, y, z int32, kind registry.BlockKind) {
		t.Helper()
		if err := bot.Receive(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: x, Y: y, Z: z}, BlockState: block.Default(kind)}); err != nil {
			t.Fatal(err)
		}
	}
	for z := int32(2); z <= 5; z++ {
		for y := int32(64); y <= 66; y++ {
			set(3, y, z, registry.BlockKindStone)
		}
	}
	set(-3, 64, 2, registry.BlockKindIronOre)
	set(1, 62, 1, registry.BlockKindDiamondOre)
	set(1, 63, 1, registry.BlockKindStone)
	set(-2, 63, -1, registry.BlockKindLava)
	mob := func(id int32, kind registry.EntityKind, x, z float64) {
		t.Helper()
		if err := bot.Receive(&game.ClientboundAddEntity{
			EntityID:   core.MinecraftEntityID(id),
			UUID:       simtest.UUID(uint64(id)),
			EntityType: kind,
			Position:   core.Vec3{X: x, Y: 64, Z: z},
		}); err != nil {
			t.Fatal(err)
		}
	}
	mob(700, registry.EntityKindZombie, 0.5, 6.5)
	mob(701, registry.EntityKindSkeleton, 0.5, -10.5)
	mob(702, registry.EntityKindHusk, 5.5, 6.5)
	time.Sleep(300 * time.Millisecond)
	result := waitJS(t, host, `
        if (client.entities().length < 3) return null;
        const senses = player.senses;
        senses.lastScanAt = 0;
        const perception = senses.perceive(new Set());
        const seen = perception.seen.map((memory) => memory.name).sort();
        const iron = perception.places.nearest('resource', perception.position);
        const diamond = perception.places.nearest('resource', perception.position, { minTier: 8 });
        // Budget: how long a scan takes here, and how many blocks it read.
        const out = new Int32Array(senses.scanOut.length);
        const params = [8, 4, 4, 2, 24, 5];
        const started = Date.now();
        for (let index = 0; index < 20; index++) client.scanInto(params, out);
        const millis = (Date.now() - started) / 20;
        // Nothing moved: the next think does not scan again.
        const scans = senses.scans;
        senses.lastScanAt = 0;
        senses.perceive(new Set());
        return { seen, threat: perception.threat?.name ?? null, threatClass: perception.threat?.class ?? null,
          iron: iron ? [iron.x, iron.y, iron.z, iron.tier] : null, diamond, hazards: perception.hazards,
          nearestHazard: perception.nearestHazard, light: perception.light, sky: perception.sky,
          read: out[27], millis, rescanned: senses.scans - scans, skipped: senses.scansSkipped, bytes: senses.bytes };
        `, 10*time.Second)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "seen"), `["zombie"]`) {
		t.Errorf("the skeleton is behind its head, the husk behind the wall: %s", shown)
	}
	if goalsAt(result, "threat") != "zombie" {
		t.Errorf("the zombie is a threat; the remembered skeleton is not seen: %s", shown)
	}
	if goalsAt(result, "threatClass") != "hostile" {
		t.Errorf("threatClass: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "iron"), `[-3, 64, 2, 4]`) {
		t.Errorf("the exposed ore is a place: %s", shown)
	}
	if goalsAt(result, "diamond") != nil {
		t.Errorf("the buried diamond is not seen: %s", shown)
	}
	if int64(goalsNum(goalsAt(result, "hazards")))&2 == 0 {
		t.Errorf("lava within 3: %s", shown)
	}
	if goalsNum(goalsAt(result, "nearestHazard", "tier")) != 9 {
		t.Errorf("nearestHazard: %s", shown)
	}
	if goalsAt(result, "sky") != true {
		t.Errorf("sky: %s", shown)
	}
	if goalsNum(goalsAt(result, "light")) != 15 {
		t.Errorf("open sky by day: %s", shown)
	}
	if goalsNum(goalsAt(result, "read")) != 19*19*11 {
		t.Errorf("the box with its margin: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "millis")) < 25) {
		t.Errorf("a scan in budget even unoptimised: %s", shown)
	}
	if goalsNum(goalsAt(result, "rescanned")) != 0 {
		t.Errorf("nothing moved, nothing changed: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "skipped")) >= 1) {
		t.Errorf("skipped: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "bytes")) < 3000) {
		t.Errorf("bounded perception state: %s", shown)
	}
}

// The catalogue: every facet derived from the data is covered by a goal or listed as unreached or pending.
func TestGoalsCatalogueCoversEveryFacetOrListsIt(t *testing.T) {
	goalsRequireGameData(t)
	host := goalsHost(t)
	report := evalJS(t, host, `
        const { catalogue } = await import('azaleajs:goals/catalogue');
        return await catalogue();
        `)
	shown := jsonv.Marshal(report)
	facets, ok := jsonv.AsObject(goalsAt(report, "facets"))
	if !ok {
		t.Fatalf("no facets: %s", shown)
	}
	for _, facet := range facets.Keys() {
		total, _ := facets.Get(facet)
		t.Logf("%-12s %5s facets: %5s covered, %4s pending, %3s unreached", facet, jsonv.Marshal(total),
			jsonv.Marshal(goalsAt(report, "covered", facet)), jsonv.Marshal(goalsAt(report, "pending", facet)),
			jsonv.Marshal(goalsAt(report, "unreached", facet)))
	}
	if missing := goalsStrings(t, goalsAt(report, "missing")); len(missing) > 0 {
		t.Errorf("facets no goal covers and no list names (add a goal, or a line to js/goals/pending.txt or unreached.txt):\n%s",
			strings.Join(missing, "\n"))
	}
	if stale := goalsStrings(t, goalsAt(report, "stale")); len(stale) > 0 {
		t.Errorf("listed facets that a goal now covers or the data no longer has (take them out of the lists):\n%s",
			strings.Join(stale, "\n"))
	}
	for _, facet := range []string{"advancement", "craft", "smelt", "kill", "breed", "trade", "biome", "structure", "dimension"} {
		if _, found := facets.Get(facet); !found {
			t.Errorf("%s facets: %s", facet, shown)
		}
	}
	if !(goalsNum(goalsAt(report, "covered", "craft")) > 500) {
		t.Errorf("covered craft: %s", shown)
	}
	if !(goalsNum(goalsAt(report, "covered", "kill")) > 50) {
		t.Errorf("covered kill: %s", shown)
	}
	if !(goalsNum(goalsAt(report, "covered", "advancement")) >= 10) {
		t.Errorf("covered advancement: %s", shown)
	}
	pendingObject, ok := jsonv.AsObject(goalsAt(report, "pending"))
	if !ok {
		t.Fatalf("no pending: %s", shown)
	}
	var pending uint64
	for _, key := range pendingObject.Keys() {
		value, _ := pendingObject.Get(key)
		count, ok := jsonv.AsU64(value)
		if !ok {
			t.Fatalf("pending %s: %s", key, jsonv.Marshal(value))
		}
		pending += count
	}
	if pending == 0 {
		t.Errorf("phase 2 leaves most facets for later waves, counted: %s", shown)
	}
}

// A block is never placed where the bot's own body is: near a block's edge its 0.6-wide box crosses into the next cell.
func TestGoalsPlacingAvoidsTheBotsBody(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { overlapsBody } = await import('azaleajs:skills');
        const at = (x, z) => fakePlayer(fakeClient(), { here: new Vec3(x, 64, z) });
        const cell = (x, y, z) => new Vec3(x, y, z);
        return {
          middle: [overlapsBody(at(0.5, 0.5), cell(0, 64, 0)), overlapsBody(at(0.5, 0.5), cell(1, 64, 0)), overlapsBody(at(0.5, 0.5), cell(0, 66, 0))],
          edge: [overlapsBody(at(0.9, 0.5), cell(1, 64, 0)), overlapsBody(at(0.9, 0.5), cell(1, 65, 0)), overlapsBody(at(0.9, 0.5), cell(-1, 64, 0))],
        };
        `)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "middle"), `[true, false, false]`) {
		t.Errorf("%s", shown)
	}
	if !goalsSame(t, goalsAt(result, "edge"), `[true, true, false]`) {
		t.Errorf("at x 0.9 the body reaches into x 1: %s", shown)
	}
}

// The chase: a bolting cow is run down and hit only with the swing charged; one that outruns the bot got away, a
// blocked line goes by the path finder; the calm prey before a nearer one that runs.
func TestGoalsHuntingRunsThePreyDown(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { chase, pickPrey } = await import('azaleajs:skills');
        const scene = ({ preySpeed, botSpeed, sight, hitsToKill }) => {
          const prey = { id: 7, kind: 'cow', alive: true, position: new Vec3(6.5, 64, 0.5), velocity: new Vec3(0, 0, 0), height: 1.4,
            aimPoint() { return this.position.offset(0, 1.1, 0); } };
          const log = { hits: [], sprints: 0, gotos: 0 };
          let speed = 0;
          let yaw = 0;
          const client = fakeClient({
            entity(id) {
              if (!prey.alive) return null;
              prey.position.x += preySpeed;
              const dx = prey.position.x - player.here.x;
              const dz = prey.position.z - player.here.z;
              const length = Math.hypot(dx, dz);
              if (length > 1.2) {
                const step = Math.min(speed, length - 1.2);
                player.here.x += (-Math.sin(yaw * Math.PI / 180)) * step;
                player.here.z += Math.cos(yaw * Math.PI / 180) * step;
              }
              return prey;
            },
            eyePosition: () => player.here.offset(0, 1.62, 0),
            async lookAt() {},
            attack(entity) { log.hits.push(Date.now()); if (log.hits.length >= hitsToKill) entity.alive = false; return true; },
            setDirection(yRot) { yaw = yRot; },
            sprint() { log.sprints++; speed = botSpeed; },
            walk(direction) { speed = direction === 'none' ? 0 : botSpeed * 0.75; },
            startGoto() { log.gotos++; },
            hunger: () => ({ food: 20 }),
            physics: () => ({ velocity: new Vec3(0, 0, 0), inWater: false, inLava: false, onGround: true, horizontalCollision: false }),
            world: () => ({ lineOfSight: (pairs) => pairs.map(() => sight) }),
          });
          const player = fakePlayer(client, {
            heldItem: () => 'wooden_sword',
            blockAt: (at) => ({ kind: at.y < 64 ? 'grass_block' : 'air', fullCube: at.y < 64, shape: at.y < 64 ? 'block' : 'empty', liquid: false }),
          });
          return { prey, player, log };
        };
        const caught = scene({ preySpeed: 0.15, botSpeed: 0.28, sight: true, hitsToKill: 3 });
        const won = await chase(caught.player, caught.prey, { timeoutMillis: 8000 });
        const gaps = caught.log.hits.slice(1).map((at, index) => at - caught.log.hits[index]);
        const fast = scene({ preySpeed: 0.6, botSpeed: 0.1, sight: false, hitsToKill: 99 });
        const lost = await chase(fast.player, fast.prey, { timeoutMillis: 8000, giveUpDistance: 12 });
        const herd = [
          { id: 1, kind: 'cow', alive: true, position: new Vec3(3, 64, 0), velocity: new Vec3(0.3, 0, 0) },
          { id: 2, kind: 'cow', alive: true, position: new Vec3(7, 64, 0), velocity: new Vec3(0, 0, 0) },
          { id: 3, kind: 'pig', alive: true, position: new Vec3(2, 64, 0), velocity: new Vec3(0, 0, 0) },
        ];
        const picker = fakePlayer(fakeClient({ entities: () => herd }));
        return {
          won: won.ok, hits: won.hits, sprinted: caught.log.sprints > 0, minGap: Math.min(...gaps),
          lost: lost.reason, pathed: fast.log.gotos > 0,
          picked: pickPrey(picker, (entity) => entity.kind === 'cow')?.id,
        };
        `)
	shown := jsonv.Marshal(result)
	if goalsAt(result, "won") != true {
		t.Errorf("won: %s", shown)
	}
	if goalsNum(goalsAt(result, "hits")) != 3 {
		t.Errorf("hits: %s", shown)
	}
	if goalsAt(result, "sprinted") != true {
		t.Errorf("it sprints after a cow that runs: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "minGap")) >= 600) {
		t.Errorf("a sword swing charges 0.65 s between hits: %s", shown)
	}
	if goalsAt(result, "lost") != "got away" {
		t.Errorf("lost: %s", shown)
	}
	if goalsAt(result, "pathed") != true {
		t.Errorf("no straight line: the path finder: %s", shown)
	}
	if goalsNum(goalsAt(result, "picked")) != 2 {
		t.Errorf("the calm cow before the nearer one that runs: %s", shown)
	}
}

// The night is a need on a schedule; Pursuit lets it break into the running goal (urgent), which goes on after it.
func TestGoalsNightIsScheduledAndBreaksIntoAGoal(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { loadGoals } = await import('azaleajs:load');
        const { Pursuit, expandGoals } = await import('azaleajs:pursuit');
        const { Goal } = await import('azaleajs:goals');
        const known = await loadGoals();
        const Night = known.get('night');
        const client = fakeClient();
        const player = fakePlayer(client);
        const night = new Night({});
        const ctxWith = (shelter) => ({ client, player, progress: { shelter, stations: {} } });
        const far = ctxWith({ position: { x: 60, y: 64, z: 0 }, door: [], bed: [0, 0, 0] });
        const none = ctxWith(null);
        const at = (time, ctx) => { client.time.dayTime = time; return night.reachability(ctx); };
        const schedule = { noonFar: at(6000, far), eveningFar: at(11000, far), eveningNone: at(11000, none), duskNone: at(12400, none),
          midnight: at(18000, none), nextDay: at(24000 + 1000, none) };

        const log = [];
        const flags = { evening: false };
        class Long extends Goal {
          static id = 'long'; static facet = 'test';
          done() { return log.includes('long finished'); }
          async run(ctx) {
            log.push('long runs');
            const until = Date.now() + 400;
            while (Date.now() < until) { if (ctx.stopping) { log.push('long stopped'); return { ok: false, reason: 'stopped' }; } await sleepFor(10); }
            log.push('long finished');
            return { ok: true };
          }
        }
        class Dusk extends Goal {
          static id = 'dusk'; static facet = 'test'; static urgent = true;
          reachability() { return flags.evening ? 1 : 0; }
          done() { return !flags.evening; }
          async run() { log.push('dusk'); flags.evening = false; return { ok: true }; }
        }
        const pursuit = new Pursuit(player, fakeRun({}));
        pursuit.options = { goalMillis: 60000, utility: 0.35 };
        pursuit.progress = { done: new Set(), failures: new Map(), stations: {}, log: [], furthest: 0, startedAt: Date.now(), stageAt: {} };
        pursuit.entries = expandGoals([{ goal: Long, weight: 1 }, { goal: Dusk, weight: 1 }], new Map([[Long.id, Long], [Dusk.id, Dusk]]), {});
        for (const entry of pursuit.entries) { entry.instance = new entry.Goal(entry.params); entry.fails = 0; entry.coolUntil = 0; }
        pursuit.current = null; pursuit.forced = null; pursuit.preempted = null; pursuit.resumeAfter = null;
        pursuit.ctx = pursuit.makeContext();
        const perception = { animals: [], hostiles: [], food: 20 };
        pursuit.perceive = () => perception;
        const first = pursuit.step();
        await sleepFor(100);
        const longBefore = pursuit.current.instance;
        flags.evening = true;
        pursuit.utility(perception);
        await first;
        pursuit.interrupted = false;
        for (let index = 0; index < 4 && !log.includes('long finished'); index++) {
          await pursuit.step();
          pursuit.interrupted = false;
        }
        return { schedule, log, sameLong: pursuit.entries[0].instance === longBefore, taken: pursuit.run.counters['pursuit.goal.long'] };
        `)
	shown := jsonv.Marshal(result)
	schedule := goalsAt(result, "schedule")
	if goalsNum(goalsAt(schedule, "noonFar")) != 0 {
		t.Errorf("noonFar: %s", shown)
	}
	if goalsNum(goalsAt(schedule, "eveningFar")) != 1 {
		t.Errorf("evening, a shelter 60 blocks off: home while it is light: %s", shown)
	}
	if goalsNum(goalsAt(schedule, "eveningNone")) != 0 {
		t.Errorf("no shelter: nothing to walk to in the evening: %s", shown)
	}
	if goalsNum(goalsAt(schedule, "duskNone")) != 1 {
		t.Errorf("dusk: under cover, shelter or not: %s", shown)
	}
	if goalsNum(goalsAt(schedule, "midnight")) != 1 {
		t.Errorf("midnight: %s", shown)
	}
	if goalsNum(goalsAt(schedule, "nextDay")) != 0 {
		t.Errorf("nextDay: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "log"), `["long runs", "long stopped", "dusk", "long runs", "long finished"]`) {
		t.Errorf("log: %s", shown)
	}
	if goalsAt(result, "sameLong") != true {
		t.Errorf("sameLong: %s", shown)
	}
	if goalsNum(goalsAt(result, "taken")) != 1 {
		t.Errorf("the long goal was taken up once and resumed: %s", shown)
	}
}

// The stuck detector counts a behaviour that stays in one state without progress and asks it to let go; idle is not stuck.
func TestGoalsTheStuckDetectorCountsAndLetsGo(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { Brain } = await import('azaleajs:brain');
        const { Archetype } = await import('azaleajs:archetype');
        const outcome = {};
        for (const idle of [false, true]) {
          let unstuck = 0;
          class Loop extends Archetype {
            static id = 'loop';
            utility() { return 0.5; }
            describeState() { return { key: 'tools:stone mine:stone', idle }; }
            unstick() { unstuck++; this.interrupt(); }
            async step() { await this.pause(20); }
          }
          class Tester extends Brain { static id = 'tester'; static behaviours = [{ archetype: Loop }]; }
          const player = fakePlayer(fakeClient());
          player.senses = { configure() {}, perceive: () => ({ at: Date.now(), position: new Vec3(0.5, 64, 0.5), animals: [], hostiles: [], threat: null, health: 20 }), refreshBody() {} };
          const run = fakeRun({ jitter: 0, stuckMillis: 150, stuckCheckMillis: 10 });
          const brain = new Tester(player, run);
          await brain.setup();
          const until = Date.now() + 600;
          while (Date.now() < until) await brain.step();
          outcome[idle ? 'idle' : 'busy'] = { counters: run.counters, unstuck };
        }
        return outcome;
        `)
	shown := jsonv.Marshal(result)
	busy := goalsAt(result, "busy")
	if !(goalsNum(goalsAt(busy, "counters", "tester.stuck")) >= 1) {
		t.Errorf("stuck: %s", shown)
	}
	if !(goalsNum(goalsAt(busy, "counters", "tester.stuck.loop_tools:stone_mine:stone")) >= 1) {
		t.Errorf("by state: %s", shown)
	}
	if !(goalsNum(goalsAt(busy, "unstuck")) >= 1) {
		t.Errorf("and asked to let go: %s", shown)
	}
	if goalsAt(result, "idle", "counters", "tester.stuck") != nil {
		t.Errorf("waiting is not stuck: %s", shown)
	}
}

// A goal the path finder finds no way to ends at the first empty search, and is not searched again from the same spot.
func TestGoalsUnreachableGoalsAreNotSearchedAgain(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { Player } = await import('azaleajs:player');
        const { RadiusGoal } = await import('azaleajs:client');
        const searches = [];
        let at = new Vec3(0.5, 64, 0.5);
        const player = new Player({ name: 'me' });
        player.client = fakeClient({
          position: () => at,
          async goto(goal, options) { searches.push(options.retryOnNoPath); await sleepFor(1700); return { reached: false, position: at }; },
        });
        player.noPathMillis = 1000;
        const goal = new RadiusGoal(new Vec3(40, 64, 40), 2);
        const first = await player.walkTo(goal, 10000);
        const again = await player.walkTo(goal, 10000);
        const countAfterAgain = searches.length;
        at = new Vec3(30.5, 64, 0.5);
        const elsewhere = await player.walkTo(goal, 10000);
        return { first, again, countAfterAgain, searches, elsewhere };
        `)
	shown := jsonv.Marshal(result)
	if goalsAt(result, "first") != "no path" {
		t.Errorf("first: %s", shown)
	}
	if goalsAt(result, "searches", 0) != false {
		t.Errorf("no retry of an empty search: %s", shown)
	}
	if goalsAt(result, "again") != "no path" {
		t.Errorf("again: %s", shown)
	}
	if goalsNum(goalsAt(result, "countAfterAgain")) != 1 {
		t.Errorf("the second walk searched nothing: %s", shown)
	}
	if goalsAt(result, "elsewhere") != "no path" {
		t.Errorf("elsewhere: %s", shown)
	}
	if searches, _ := jsonv.AsArray(goalsAt(result, "searches")); len(searches) != 2 {
		t.Errorf("from 30 blocks off it is tried again: %s", shown)
	}
}

// A bed of any colour: the colour it has most wool of; the bed goal has no colour of its own unless given one.
func TestGoalsABedOfAnyColour(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { woolColour, Bed } = await import('azaleajs:goals/story/bed');
        const have = (counts) => (kind) => counts[kind] ?? 0;
        return {
          none: woolColour(have({})),
          mixed: woolColour(have({ white_wool: 1, black_wool: 3, brown_wool: 2 })),
          label: new Bed({}).label,
          given: new Bed({ item: 'red_bed' }).label,
        };
        `)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "none"), `{ "colour": "white", "count": 0 }`) {
		t.Errorf("none: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "mixed"), `{ "colour": "black", "count": 3 }`) {
		t.Errorf("mixed: %s", shown)
	}
	if goalsAt(result, "label") != "bed" {
		t.Errorf("label: %s", shown)
	}
	if goalsAt(result, "given") != "bed:red_bed" {
		t.Errorf("given: %s", shown)
	}
}

// The report's facets: per goal facet what was attempted, achieved and never attempted; with the game data, the
// catalogue's facets achieved by the evidence.
func TestGoalsTheFacetsReport(t *testing.T) {
	offline := GameDataAvailableOffline()
	if !offline {
		// The catalogue reads the server jar's data: with none cached, the engine must not download the jar mid-test.
		t.Setenv("AZALEAJS_SERVER_DATA", filepath.Join(t.TempDir(), "no-server-data.json"))
	}
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { facetsSection } = await import('azaleajs:facets');
        const none = await facetsSection({ 'drifter.mined': 3 });
        const section = await facetsSection({
          'pursuit.goal.tools': 3, 'pursuit.goal.settle': 2, 'pursuit.goal-done.tools:wooden': 2, 'pursuit.goal-done.settle': 2,
          'survival.advancement.story/mine_stone': 2, 'survival.stat.crafted.wooden_pickaxe': 2, 'survival.stat.killed.cow': 1,
        });
        return { none, story: section.goals.story, catalogue: section.catalogue, evidence: section.evidence };
        `)
	shown := jsonv.Marshal(result)
	if goalsAt(result, "none") != nil {
		t.Errorf("no goal-pursuing bots, no section: %s", shown)
	}
	story := goalsAt(result, "story")
	if !goalsSame(t, goalsAt(story, "attempted"), `{ "settle": 2, "tools": 3 }`) {
		t.Errorf("attempted: %s", shown)
	}
	if !goalsSame(t, goalsAt(story, "achieved"), `{ "settle": 2, "tools:wooden": 2 }`) {
		t.Errorf("achieved: %s", shown)
	}
	never := goalsStrings(t, goalsAt(story, "neverAttempted"))
	if !(slices.Contains(never, "shelter") && slices.Contains(never, "bed") && !slices.Contains(never, "tools")) {
		t.Errorf("neverAttempted: %s", shown)
	}
	if goalsNum(goalsAt(result, "evidence", "advancements", "story/mine_stone")) != 2 {
		t.Errorf("evidence: %s", shown)
	}
	t.Run("Catalogue", func(t *testing.T) {
		if !offline {
			t.Skip("no cached server jar (scripts/server.sh fetch)")
		}
		catalogue := goalsAt(result, "catalogue")
		if goalsNum(goalsAt(catalogue, "advancement", "achieved")) != 1 {
			t.Errorf("advancement achieved: %s", shown)
		}
		if goalsNum(goalsAt(catalogue, "craft", "achieved")) != 1 {
			t.Errorf("craft achieved: %s", shown)
		}
		if goalsNum(goalsAt(catalogue, "kill", "achieved")) != 1 {
			t.Errorf("kill achieved: %s", shown)
		}
		if !(goalsNum(goalsAt(catalogue, "advancement", "covered")) > 0) {
			t.Errorf("advancement covered: %s", shown)
		}
	})
}

// A table put down away from home is picked up again when the obtain is done; one gone or far off is let be.
func TestGoalsATablePutDownAwayFromHomeIsCarriedOn(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { retrieveTable, nearHome } = await import('azaleajs:goals');
        const scene = (table, lentAt) => {
          const dug = [];
          const client = fakeClient({ eyePosition: () => new Vec3(0.5, 65.62, 0.5), async waitTicks() {}, entities: () => [], nearestEntity: () => null,
            inventory: () => ({ slots: [], playerItems: () => [] }), openedContainer: () => null, heldItem: () => null });
          const player = fakePlayer(client, {
            blockAt: (at) => (at.x === lentAt.x && at.y === lentAt.y && at.z === lentAt.z ? { kind: table, position: new Vec3(at.x, at.y, at.z), fullCube: true } : null),
            async dig(block) { dug.push(block.kind); return true; },
            nearestEntity: () => null,
            heldItem: () => null,
          });
          const progress = { home: new Vec3(100, 64, 100), lentTable: lentAt, stations: {} };
          const ctx = { player, client, progress, stopping: false, count() {} };
          return { ctx, dug };
        };
        const here = scene('crafting_table', { x: 1, y: 64, z: 0 });
        await retrieveTable(here.ctx);
        const gone = scene('air', { x: 1, y: 64, z: 0 });
        await retrieveTable(gone.ctx);
        const far = scene('crafting_table', { x: 30, y: 64, z: 0 });
        await retrieveTable(far.ctx);
        const atHome = scene('crafting_table', { x: 1, y: 64, z: 0 });
        atHome.ctx.progress.home = new Vec3(3, 64, 3);
        return { here: here.dug, cleared: here.ctx.progress.lentTable, gone: gone.dug, far: far.dug, away: nearHome(here.ctx), home: nearHome(atHome.ctx) };
        `)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "here"), `["crafting_table"]`) {
		t.Errorf("here: %s", shown)
	}
	if goalsAt(result, "cleared") != nil {
		t.Errorf("cleared: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "gone"), `[]`) {
		t.Errorf("gone: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "far"), `[]`) {
		t.Errorf("a table left far behind is not walked back to: %s", shown)
	}
	if goalsAt(result, "away") != false {
		t.Errorf("away: %s", shown)
	}
	if goalsAt(result, "home") != true {
		t.Errorf("home: %s", shown)
	}
}

// Gravel in its head is dug out; a hostile hitting it at arm's length is fought back only when armed, not low, not a creeper.
func TestGoalsSuffocationAndCounterReflexesTrigger(t *testing.T) {
	// A stone sword is a weapon by its class, which the server jar's data gives.
	goalsRequireGameData(t)
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { loadReactions } = await import('azaleajs:load');
        const { HAZARD } = await import('azaleajs:senses');
        const { classes } = await import('azaleajs:classes');
        await classes();
        const known = await loadReactions();
        const Suffocation = known.get('suffocation');
        const Counter = known.get('counter');
        const armed = { items: [{ kind: 'stone_sword', count: 1 }] };
        const archetype = (items) => ({ player: fakePlayer(fakeClient({ inventory: () => ({ playerItems: () => items }) })), traits: { skill: 1 }, count() {} });
        const suffocation = new Suffocation(archetype([]));
        const zombie = { kind: 'zombie', category: 'hostile' };
        const creeper = { kind: 'creeper', category: 'hostile' };
        const hit = (entity, extra = {}) => ({ attacker: { entity, kind: 'hostile', distance: 2 }, hurtRecently: true, health: 18, ...extra });
        const counterArmed = new Counter(archetype(armed.items));
        const counterBare = new Counter(archetype([]));
        return {
          buried: suffocation.trigger({ hazards: HAZARD.SUFFOCATING }), clear: suffocation.trigger({ hazards: 0 }),
          armed: counterArmed.trigger(hit(zombie)), bare: counterBare.trigger(hit(zombie)),
          low: counterArmed.trigger(hit(zombie, { health: 4 })), far: counterArmed.trigger({ ...hit(zombie), attacker: { entity: zombie, kind: 'hostile', distance: 9 } }),
          creeper: counterArmed.trigger(hit(creeper)),
        };
        `)
	shown := jsonv.Marshal(result)
	if !(goalsNum(goalsAt(result, "buried")) > 0.9) {
		t.Errorf("buried: %s", shown)
	}
	if goalsNum(goalsAt(result, "clear")) != 0 {
		t.Errorf("clear: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "armed")) >= 0.5) {
		t.Errorf("armed and hit at arm's length: fight back: %s", shown)
	}
	if goalsNum(goalsAt(result, "bare")) != 0 {
		t.Errorf("bare hands: %s", shown)
	}
	if goalsNum(goalsAt(result, "low")) != 0 {
		t.Errorf("low health: %s", shown)
	}
	if goalsNum(goalsAt(result, "far")) != 0 {
		t.Errorf("far: %s", shown)
	}
	if goalsNum(goalsAt(result, "creeper")) != 0 {
		t.Errorf("never a creeper: %s", shown)
	}
}

// The need-tree's use sources: fishing, shears, an axe, concrete set in water, buckets, weathering, harvest, trade;
// a cat is not hunted for string.
func TestGoalsUseSourcesInTheNeedTree(t *testing.T) {
	goalsRequireGameData(t)
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { planObtain, worldFor, nextStep } = await import('azaleajs:obtain');
        const { classes } = await import('azaleajs:classes');
        await classes();
        const first = (item, input = {}) => {
          const plan = planObtain(item, 1, worldFor(input));
          const step = nextStep(plan);
          return Number.isFinite(plan.cost) ? plan.how + (plan.tool ? ' [' + plan.tool + ']' : '') + ' / ' + (step ? step.how + ' ' + step.item : 'none') : 'no way';
        };
        const water = { seen: (block) => block === 'water' || block === 'bee_nest' };
        return {
          cod: first('cod', { ...water, have: new Map([['fishing_rod', 1]]) }),
          codFromNothing: first('cod', water),
          honeycomb: first('honeycomb', { ...water, have: new Map([['shears', 1]]) }),
          stripped: first('stripped_oak_log', { have: new Map([['stone_axe', 1]]), seen: (block) => block === 'oak_log' }),
          concrete: first('white_concrete', { ...water, have: new Map([['white_concrete_powder', 1], ['stone_pickaxe', 1]]) }),
          bucket: first('water_bucket', { ...water, have: new Map([['bucket', 1]]) }),
          milk: first('milk_bucket', { have: new Map([['bucket', 1]]), mobsSeen: new Set(['cow']) }),
          copper: first('exposed_copper', { have: new Map([['copper_block', 1], ['stone_pickaxe', 1]]) }),
          wheatGrown: first('wheat', { cropsReady: (block) => (block === 'wheat' ? 4 : 0) }),
          wheatYoung: planObtain('wheat', 1, worldFor({ cropsReady: () => 0, without: new Set(['craft:wheat']) })).how,
          traded: first('bread', { have: new Map([['emerald', 2]]), offers: [{ result: { item: 'bread', count: 6 }, costA: { item: 'emerald', count: 1 },
            merchant: 7, index: 0, position: { x: 0, y: 64, z: 0 } }] }),
          string: planObtain('string', 1, worldFor({ mobsSeen: new Set(['cat']) })).mob ?? null,
        };
        `)
	shown := jsonv.Marshal(result)
	expect := map[string]string{
		"cod":        "fish [fishing_rod] / fish cod",
		"honeycomb":  "use [shears] / use honeycomb",
		"stripped":   "use [stone_axe] / use stripped_oak_log",
		"concrete":   "set [stone_pickaxe] / set white_concrete",
		"bucket":     "fill [bucket] / fill water_bucket",
		"milk":       "use [bucket] / use milk_bucket",
		"copper":     "weather [stone_pickaxe] / weather exposed_copper",
		"wheatGrown": "harvest / harvest wheat",
		"traded":     "trade / trade bread",
	}
	for _, key := range []string{"cod", "honeycomb", "stripped", "concrete", "bucket", "milk", "copper", "wheatGrown", "traded"} {
		if goalsAt(result, key) != expect[key] {
			t.Errorf("%s: want %q: %s", key, expect[key], shown)
		}
	}
	if goalsAt(result, "codFromNothing") == "no way" {
		t.Errorf("codFromNothing: %s", shown)
	}
	if goalsAt(result, "wheatYoung") == "mine" {
		t.Errorf("a field's young wheat is not broken for its seed: %s", shown)
	}
	if goalsAt(result, "string") == "cat" {
		t.Errorf("string: %s", shown)
	}
}

// The cheapest plans of wide needs, with the first step of each: what trying every way without a bound finds.
func TestGoalsPlansAreTheCheapest(t *testing.T) {
	goalsRequireGameData(t)
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { planObtain, worldFor, nextStep } = await import('azaleajs:obtain');
        const { classes } = await import('azaleajs:classes');
        await classes();
        const inSight = new Set(['oak_log', 'stone', 'grass_block', 'short_grass']);
        const have = [['oak_log', 3], ['oak_planks', 5], ['stick', 6], ['cobblestone', 24], ['stone_pickaxe', 1], ['stone_sword', 1], ['stone_axe', 1],
          ['dirt', 14], ['oak_sapling', 2], ['wheat_seeds', 4]];
        const worlds = {
          nothing: () => worldFor(),
          stone: () => worldFor({ have: new Map(have), stations: { crafting_table: 'near' }, seen: (block) => inSight.has(block) }),
        };
        const wrong = [];
        const lines = [];
        for (const [name, make] of Object.entries(worlds)) {
          for (const item of ['white_bed', 'red_bed', 'iron_pickaxe', 'shield', 'cooked_cod', 'stripped_oak_log', 'white_concrete', 'water_bucket',
            'milk_bucket', 'exposed_copper', 'egg', 'torch']) {
            const world = make();
            const plan = planObtain(item, 2, world);
            const step = nextStep(plan);
            lines.push([name, item, plan.cost, step.how, step.item, step.count].join(' '));
            // Nothing it carries is touched, and a limit gives the same plan or none.
            const within = JSON.stringify(planObtain(item, 2, make(), plan.cost + 0.5));
            const without = planObtain(item, 2, make(), plan.cost);
            if (world.have.size !== make().have.size || within !== JSON.stringify(plan) || without.how !== 'none' || without.cost !== Infinity) {
              wrong.push(name + ' ' + item);
            }
          }
        }
        return { lines, wrong };
        `)
	if wrong := goalsStrings(t, goalsAt(result, "wrong")); len(wrong) > 0 {
		t.Errorf("a limit changes the plan, or a plan what is carried: %q", wrong)
	}
	want := []string{
		"nothing white_bed 151 hunt white_wool 6",
		"nothing red_bed 222.5 mine rose_bush 1",
		"nothing iron_pickaxe 352.5 mine oak_log 1",
		"nothing shield 327.5 mine oak_log 3",
		"nothing cooked_cod 204.5 hunt cod 2",
		"nothing stripped_oak_log 205 mine oak_log 1",
		"nothing white_concrete 334 mine lily_of_the_valley 1",
		"nothing water_bucket 397 mine oak_log 1",
		"nothing milk_bucket 435 mine oak_log 1",
		"nothing exposed_copper 802 mine oak_log 1",
		"nothing egg 240 wait egg 2",
		"nothing torch 125.5 mine oak_log 1",
		"stone white_bed 112.5 hunt white_wool 6",
		"stone red_bed 184 mine rose_bush 1",
		"stone iron_pickaxe 161.5 mine raw_iron 6",
		"stone shield 125.5 craft oak_planks 7",
		"stone cooked_cod 170.5 hunt cod 2",
		"stone stripped_oak_log 64 use stripped_oak_log 2",
		"stone white_concrete 211 mine lily_of_the_valley 1",
		"stone water_bucket 209.5 mine raw_iron 6",
		"stone milk_bucket 247.5 mine raw_iron 6",
		"stone exposed_copper 606 mine raw_copper 18",
		"stone egg 240 wait egg 2",
		"stone torch 23 craft furnace 1",
	}
	if got := goalsStrings(t, goalsAt(result, "lines")); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Lava fired at from one spot is covered with a block the second time, or with nothing to cover it with, let be.
func TestGoalsLavaBesideItIsCoveredThenLetBe(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { Lava } = await import('azaleajs:reactions/lava');
        const { HAZARD } = await import('azaleajs:senses');
        const placed = [];
        const client = fakeClient({ openedContainer: () => null, _op: (name, args) => (name === 'blocksAt' ? args.positions.map((p) => (p.x === 1 && p.y === 64 && p.z === 0 ? { name: 'lava' } : { name: 'stone' })) : null) });
        const player = fakePlayer(client);
        const archetype = { player, traits: { skill: 1 }, options: {} };
        const lava = new Lava(archetype);
        const perception = { inLava: false, hazards: HAZARD.LAVA_NEAR, position: player.here, nearestHazard: { tier: 9, x: 1, y: 64, z: 0 } };
        const counts = [];
        const ctx = { player, client, perception, stopping: false, count: (name) => counts.push(name) };
        const build = await import('azaleajs:skills/build');
        // No blocks to cover it with: the first fire runs, the second (same spot) lets it be.
        await lava.run(ctx);
        const ran = player.calls.filter((call) => call[0] === 'walkStraight').length;
        await lava.run(ctx);
        const letBe = lava.trigger(perception, null);
        return { ran, counts, letBe, inLava: lava.trigger({ ...perception, inLava: true }, null) };
        `)
	shown := jsonv.Marshal(result)
	if goalsNum(goalsAt(result, "ran")) != 1 {
		t.Errorf("ran: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "counts"), `["let-be"]`) {
		t.Errorf("counts: %s", shown)
	}
	if goalsNum(goalsAt(result, "letBe")) != 0 {
		t.Errorf("let be from that spot: %s", shown)
	}
	if goalsNum(goalsAt(result, "inLava")) != 1 {
		t.Errorf("in it, it always gets out: %s", shown)
	}
}

// Landmarks: a structure is recognised by its template blocks, its variant from the biome, once, with containers to loot.
func TestGoalsLandmarksAreRecognisedOnce(t *testing.T) {
	host := goalsHost(t)
	result := goalsEvalWithFakes(t, host, `
        const { recognise, lootable } = await import('azaleajs:landmarks');
        const blocks = { straw_bed: new Vec3(10, 64, 4), campfire: new Vec3(11, 64, 5), barrel: new Vec3(12, 64, 4), obsidian: new Vec3(40, 63, 0) };
        const world = { findBlocks: (kinds, options) => kinds.filter((kind) => blocks[kind]).map((kind) => blocks[kind]).slice(0, options.count ?? 1) };
        const client = fakeClient({ world: () => world, entities: () => [], biomesAt: (points) => points.map(() => 'birch_forest'), biome: () => 'birch_forest' });
        const player = fakePlayer(client);
        const counts = [];
        const ctx = { player, client, progress: {}, count: (name) => counts.push(name), log() {}, shared: { increment() {} } };
        const first = recognise(ctx).map((landmark) => landmark.structure);
        const again = recognise(ctx).length;
        const target = lootable(ctx);
        return { first, again, counts, container: target && [target.container.x, target.container.z] };
        `)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "first"), `["abandoned_camp_birch_forest"]`) {
		t.Errorf("first: %s", shown)
	}
	if goalsNum(goalsAt(result, "again")) != 0 {
		t.Errorf("again: %s", shown)
	}
	if !goalsSame(t, goalsAt(result, "counts"), `["evidence.structure.abandoned_camp_birch_forest"]`) {
		t.Errorf("counts: %s", shown)
	}
	if _, ok := jsonv.AsArray(goalsAt(result, "container")); !ok {
		t.Errorf("its barrel is there to loot: %s", shown)
	}
}

// Every bundled goal is in survival's list with a weight above zero (its own, or rest).
func TestGoalsSurvivalReachesEveryGoal(t *testing.T) {
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { loadGoals } = await import('azaleajs:load');
        const { expandGoals } = await import('azaleajs:pursuit');
        const { Survival } = await import('azaleajs:archetypes/survival');
        const known = await loadGoals();
        const entries = expandGoals(Survival.goals, known, {});
        const weighted = new Set(entries.filter((entry) => entry.weight > 0).map((entry) => entry.id));
        return { missing: [...known.keys()].filter((id) => !weighted.has(id)), count: known.size };
        `)
	shown := jsonv.Marshal(result)
	if !goalsSame(t, goalsAt(result, "missing"), `[]`) {
		t.Errorf("missing: %s", shown)
	}
	if !(goalsNum(goalsAt(result, "count")) >= 25) {
		t.Errorf("count: %s", shown)
	}
}

// A goal with after scores nothing until that many story stages are done.
func TestGoalsAGoalWaitsForItsStage(t *testing.T) {
	host := goalsHost(t)
	result := evalJS(t, host, `
        const { scoreEntry } = await import('azaleajs:pursuit');
        const { Goal } = await import('azaleajs:goals');
        class Later extends Goal { static id = 'later'; }
        const entry = { weight: 2, instance: new Later({ after: 6 }), coolUntil: 0 };
        const perception = {};
        return [scoreEntry(entry, {}, perception, 5), scoreEntry(entry, {}, perception, 6)];
        `)
	if got := goalsNumbers(t, result); !slices.Equal(got, []float64{0, 1}) {
		t.Errorf("%s", jsonv.Marshal(result))
	}
}
