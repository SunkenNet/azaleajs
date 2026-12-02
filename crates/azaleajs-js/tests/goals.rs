//! The goal layer, the reflexes, the class table and the senses without a server (azaleajs:goals, azaleajs:obtain,
//! azaleajs:pursuit, azaleajs:reactions, azaleajs:classes, azaleajs:senses): the need-tree for sample targets, goal
//! parameters merged with the run's options, the weighted choice with `rest`, a reaction interrupting a goal that then
//! resumes with its needs looked at again, each bundled reaction's trigger and action, opportunity, the skill delay,
//! the class table (every entry classified, a reviewable snapshot of each class, tier spot checks), bounded memory, a
//! perception scene on a simulated bot, and the catalogue of facets with its pending and unreached lists.
//!
//! The parts that read the server jar's data (recipes, tags, loot) need it cached (`scripts/server.sh fetch`); without
//! it they say so and pass.

use std::time::{Duration, Instant};

use azalea::core::entity_id::MinecraftEntityId;
use azalea::core::position::{BlockPos, Vec3};
use azalea::protocol::packets::game::{ClientboundAddEntity, ClientboundBlockUpdate};
use azalea::registry::builtin::{BlockKind, EntityKind};
use azaleajs_engine::Engine;
use azaleajs_js::{Host, HostConfig};
use serde_json::{Value, json};

fn host() -> Host {
    let engine = Engine::start(None).expect("engine");
    Host::start(
        engine,
        HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "goals".to_owned() },
    )
    .expect("host")
}

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(120)).expect("eval")
}

/// Numbers as f64s (JS gives 1 where Rust's json! has 1.0).
fn numbers(value: &Value) -> Vec<f64> {
    value.as_array().unwrap().iter().map(|number| number.as_f64().unwrap()).collect()
}

fn game_data() -> bool {
    let available = azaleajs_engine::gamedata::available_offline();
    if !available {
        eprintln!("skipped: no cached server jar (scripts/server.sh fetch)");
    }
    available
}

/// A fake player, run and client for archetypes and reactions: it records what is done to it.
const FAKES: &str = r#"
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
"#;

fn eval_with_fakes(host: &Host, code: &str) -> Value {
    eval(host, &format!("{FAKES}\n{code}"))
}

/// The need-tree from nothing: an iron pickaxe comes from smelted raw iron, mined with a stone pickaxe made from
/// cobblestone mined with a wooden one made from logs; what it carries is used first, and the first step from nothing
/// is a log. Items the overworld cannot give (a nether star) have no plan.
#[test]
fn need_tree_for_sample_targets() {
    if !game_data() {
        return;
    }
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    let pickaxe: Vec<String> =
        result["pickaxe"].as_array().unwrap().iter().map(|line| line.as_str().unwrap().to_owned()).collect();
    let has = |prefix: &str| pickaxe.iter().any(|line| line.starts_with(prefix));
    assert!(result["finite"].as_bool().unwrap(), "{result}");
    assert_eq!(pickaxe[0], "craft iron_pickaxe", "{pickaxe:?}");
    assert!(has("smelt iron_ingot"), "iron from the furnace: {pickaxe:?}");
    assert!(
        pickaxe.iter().any(|line| line.starts_with("mine raw_iron") && line.contains("[stone_pickaxe]")),
        "{pickaxe:?}"
    );
    assert!(has("craft stone_pickaxe") && has("craft wooden_pickaxe") && has("craft furnace"), "{pickaxe:?}");
    assert!(pickaxe.iter().any(|line| line.starts_with("mine") && line.contains("_log")), "{pickaxe:?}");
    assert!(result["first"].as_str().unwrap().ends_with("_log"), "from nothing the first step is a log: {result}");
    // Carried items first: with the ingots, sticks and a table, it is one craft.
    assert_eq!(result["ready"][0], "craft iron_pickaxe");
    assert!(
        result["ready"].as_array().unwrap()[1..].iter().all(|line| line.as_str().unwrap().starts_with("have")),
        "{result}"
    );
    assert_eq!(result["readyNext"], "craft");
    // Two planks make four sticks: no more wood needed.
    assert_eq!(result["planks"], json!(["craft stick", "have oak_planks"]), "{result}");
    assert_eq!(result["star"], "none", "{result}");
}

/// A goal list expands with its facets and `rest`, and the run's options override weights and parameters:
/// `goalWeights`, `goalParams`, and flat `<id>.<param>` keys.
#[test]
fn goal_parameters_merge_with_the_runs_options() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["ids"], result["known"], "every goal is in the list (rest): {result}");
    assert_eq!(
        result["tools"],
        json!([
            { "weight": 10, "params": { "tier": "wooden", "stage": 2 }, "rest": false },
            { "weight": 10, "params": { "tier": "stone", "stage": 3 }, "rest": false },
            { "weight": 10, "params": { "tier": "iron", "kit": ["pickaxe"], "stage": 6 }, "rest": false }
        ])
    );
    assert_eq!(result["plainObtain"], json!([{ "weight": 0.05, "params": {}, "rest": true }]), "rest weight: {result}");
    assert_eq!(
        result["obtain"],
        json!([{ "weight": 0.2, "params": { "item": "bread", "count": 8, "tier": [1, 3] }, "rest": true }]),
        "flat options, numbers and lists parsed, the run's rest: {result}"
    );
    assert_eq!(result["hunt"][0]["weight"], 3);
    assert_eq!(result["explore"][0]["weight"], 0);
    assert_eq!(result["food"][0]["params"]["points"], 40);
    assert_eq!(result["food"][1]["params"]["points"], 40);
    assert_eq!(result["storyFacet"], json!(["bed", "furnace", "gear", "settle", "shelter", "tools"]));
    assert!(result["storyRest"].as_u64().unwrap() >= 4, "the rest of the goals get 0.02: {result}");
}

/// The next goal is drawn in proportion to weight x reachability x opportunity: 6, 3 and a rest of 1 come out about
/// 60/30/10; a done goal and an unreachable one never; a later story stage only once the earlier one is done.
#[test]
fn weighted_choice_with_rest_and_stages() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    let count = |id: &str| result["counts"][id].as_f64().unwrap_or(0.0) / 4000.0;
    assert!((count("a") - 0.6).abs() < 0.04, "{result}");
    assert!((count("b") - 0.3).abs() < 0.04, "{result}");
    assert!((count("c") - 0.1).abs() < 0.03, "rest gives C its weight: {result}");
    assert_eq!(count("never"), 0.0, "an unreachable goal is never drawn: {result}");
    assert_eq!(result["afterDone"], json!(["a", "b"]), "a done goal is not drawn: {result}");
    assert_eq!(result["before"], json!(["first"]), "stage 2 waits for stage 1: {result}");
    assert_eq!(result["after"], json!(["second"]));
}

/// Under a Brain, a reaction that fires stops the goal at once; the goal resumes afterwards (the same goal object,
/// its needs looked at again), and the reaction is counted.
#[test]
fn a_reaction_interrupts_a_goal_that_resumes() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    let log: Vec<&str> = result["log"].as_array().unwrap().iter().map(|line| line.as_str().unwrap()).collect();
    assert!(log.len() >= 4, "{result}");
    assert_eq!(&log[..4], ["run 1", "stopped", "reacted", "run 2"], "{result}");
    assert!(result["needsChecked"].as_u64().unwrap() >= 2, "needs looked at again on resume: {result}");
    assert_eq!(result["counters"]["tester.reaction.danger"], 1, "{result}");
    assert_eq!(result["counters"]["pursuit.goal.long"], 1, "the same goal resumed, not chosen again: {result}");
    assert_eq!(result["done"], json!(["long"]), "{result}");
}

/// Each bundled reaction from a fed perception or event: a fuse backs the bot off, lava breaking through stops the dig
/// and runs, low air swims up, fire, starving eats the most filling food, an edge crouches.
#[test]
fn reactions_trigger_and_act() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
        const { loadReactions } = await import('azaleajs:load');
        const { registry } = await import('azaleajs:registry');
        const { HAZARD } = await import('azaleajs:senses');
        const { ItemStack } = await import('azaleajs:item');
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
        const lavaState = registry().block('lava').defaultState;
        out.breakthrough = lava.trigger(base(), { name: 'blockUpdate', data: { position: { x: 1, y: 64, z: 2 }, stateId: lavaState } });
        out.farLava = make('lava').trigger(base(), { name: 'blockUpdate', data: { position: { x: 20, y: 64, z: 2 }, stateId: lavaState } });
        await lava.run(ctxFor(lava, base()));
        out.lavaActs = [lava.client.calls.some((call) => call[0] === 'stopMining'), lava.player.calls.some((call) => call[0] === 'walkStraight')];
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
        "#,
    );
    assert_eq!(result["fuseNear"].as_f64(), Some(1.0), "{result}");
    assert_eq!(result["fuseFar"].as_f64(), Some(0.0));
    // Away from z 3.5 is north (-z): azalea's yRot 180.
    assert_eq!(result["fled"][1].as_i64().unwrap().abs(), 180, "{result}");
    assert!(result["closing"].as_f64().unwrap() > 0.85, "{result}");
    assert_eq!(numbers(&result["lava"]), [1.0, 0.8, 0.0]);
    assert_eq!(result["breakthrough"].as_f64(), Some(0.9));
    assert_eq!(result["farLava"].as_f64(), Some(0.0));
    assert_eq!(result["lavaActs"], json!([true, true]), "stops the dig and runs");
    assert!(result["drowning"][0].as_f64().unwrap() > 0.6 && result["drowning"][1].as_f64() == Some(0.0), "{result}");
    assert_eq!(result["swam"], json!([true, false]), "jump held, then let go");
    assert_eq!(numbers(&result["fire"]), [0.7, 0.95, 0.8]);
    assert_eq!(result["toWater"], json!(["goto", 3.5, 64, 0.5]), "{result}");
    assert!(result["starving"][0].as_f64().unwrap() > 0.7, "{result}");
    assert_eq!(result["starving"][1].as_f64(), Some(0.6));
    assert_eq!(result["starving"][2].as_f64(), Some(0.0), "nothing to eat: nothing to do");
    assert_eq!(result["ate"], json!([["equip", "bread"], ["eat"]]));
    assert_eq!(result["edge"].as_f64(), Some(0.75));
    assert_eq!(result["edgePathing"].as_f64(), Some(0.0));
    assert_eq!(result["edgeBehind"].as_f64(), Some(0.0), "a cliff behind it is no matter");
    assert_eq!(result["crouched"], json!([true, false]));
}

/// What it perceives raises a goal: food when hungry and animals are in sight; the night only at night.
#[test]
fn opportunity_raises_a_goals_weight() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    let fed = result["fed"].as_f64().unwrap();
    let hungry = result["hungry"].as_f64().unwrap();
    assert!(fed > 0.0 && hungry > fed * 4.0, "hungry, with animals in sight: {result}");
    assert_eq!(result["day"].as_f64(), Some(0.0), "the night goal by day: {result}");
    assert!(result["night"].as_f64().unwrap() >= 10.0, "and at night: {result}");
}

/// The `skill` trait: the reaction delay (580 ms at 0, 80 at 1, give or take a quarter) and the miss rate (30 % at
/// 0, none at 1), as the reflexes apply them.
#[test]
fn skill_sets_the_reaction_delay_and_misses() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["delays"][0], 80);
    assert_eq!(result["delays"][1], 580);
    assert_eq!(result["delays"][2], 435);
    assert!((result["delays"][3].as_i64().unwrap() - 725).abs() <= 1, "{result}");
    assert_eq!(numbers(&result["misses"]), [0.3, 0.0, 0.15]);
    let sharp = result["sharp"].as_i64().unwrap();
    assert!((75..=85).contains(&sharp), "{result}");
    assert_eq!(result["clumsyMissed"], Value::Null, "a draw under the miss rate misses: {result}");
    let clumsy = result["clumsy"].as_i64().unwrap();
    assert!((570..=585).contains(&clumsy), "{result}");
}

/// The class table: every entity type, block and item gets a class from the bundled rules, the members of each class
/// match the reviewed snapshot (tests/snapshots/classes.txt; AZALEAJS_UPDATE_SNAPSHOTS=1 writes it), tiers and flags
/// where they matter, a rule file's later id replacing an earlier one, and the engine holding the same table.
#[test]
fn class_table_classifies_everything() {
    if !game_data() {
        return;
    }
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["unclassified"], json!({ "entity": [], "block": [], "item": [] }), "every entry has a class");
    let spot = &result["spot"];
    let is = |name: &str, class: &str, tier: i64| {
        assert_eq!(spot[name]["class"], class, "{name}: {}", spot[name]);
        assert_eq!(spot[name]["tier"], tier, "{name}: {}", spot[name]);
    };
    is("creeper", "hostile", 8);
    is("zombie", "hostile", 4);
    is("skeleton", "hostile", 6);
    is("enderman", "neutral", 7);
    is("cow", "friendly", 4);
    is("villager", "friendly", 6);
    is("warden", "boss", 14);
    is("item", "drop", 0);
    is("iron_ore", "resource", 4);
    is("deepslate_diamond_ore", "resource", 8);
    is("lava", "hazard", 9);
    is("torch", "light", 14);
    is("oak_log", "resource", 1);
    is("stone", "filler", 0);
    is("white_bed", "bed", 3);
    is("iron_pickaxe", "tool", 4);
    is("bread", "food", 5);
    is("cobblestone", "block", 0);
    is("coal", "fuel", 2);
    let flags = |name: &str| {
        spot[name]["flags"].as_array().unwrap().iter().map(|flag| flag.as_str().unwrap().to_owned()).collect::<Vec<_>>()
    };
    assert!(flags("creeper").contains(&"explodes".to_owned()));
    assert!(flags("skeleton").contains(&"ranged".to_owned()) && flags("skeleton").contains(&"undead".to_owned()));
    assert!(flags("enderman").contains(&"lookProvoked".to_owned()));
    assert!(flags("cow").contains(&"breeds".to_owned()) && flags("villager").contains(&"trades".to_owned()));
    assert_eq!(spot["iron_ore"]["toolTier"], 1, "iron needs a stone pickaxe");
    assert_eq!(spot["deepslate_diamond_ore"]["toolTier"], 2);
    assert!(flags("cobblestone").contains(&"placeable".to_owned()));
    assert_eq!(result["after"]["zombie"]["tier"], 9, "a later rule with the same id replaces it: {}", result["after"]);
    assert_eq!(result["after"]["pig"]["class"], "neutral", "a new rule before the bundled one wins");
    assert_eq!(result["after"]["creeper"]["class"], "other", "the replaced rule no longer names it: unclassified");
    assert_eq!(result["sharedBlocks"], result["registryBlocks"], "the engine holds one record per block");

    let path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/snapshots/classes.txt");
    let snapshot = result["snapshot"].as_str().unwrap();
    if std::env::var_os("AZALEAJS_UPDATE_SNAPSHOTS").is_some() || !path.exists() {
        std::fs::create_dir_all(path.parent().unwrap()).unwrap();
        std::fs::write(&path, snapshot).unwrap();
    }
    let expected = std::fs::read_to_string(&path).unwrap();
    if expected != snapshot {
        let changed: Vec<String> = snapshot
            .lines()
            .zip(expected.lines())
            .filter(|(now, was)| now != was)
            .map(|(now, _)| now.chars().take(160).collect())
            .collect();
        panic!("the class members changed (review, then AZALEAJS_UPDATE_SNAPSHOTS=1): {changed:#?}");
    }
}

/// Bounded memory: a full entity memory drops the lowest score (tier x recency x nearness), so a tier-9 threat far
/// off stays over a chicken underfoot; places keep the best K per class (a diamond displaces coal, a second coal seam
/// beside the first does not take a slot).
#[test]
fn memory_eviction_keeps_the_higher_score() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { EntityMemory, PlaceMemory } = await import('azaleajs:senses');
        const { pack, CLASS } = await import('azaleajs:classes');
        const { Vec3 } = await import('azaleajs:vec3');
        const here = new Vec3(0, 64, 0);
        // The memory first: a `now` before its base would be no time at all to it (stamps from the base on).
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
        "#,
    );
    assert_eq!(result["third"], -1, "a chicken beside it does not push out what scores higher: {result}");
    assert_eq!(
        result["ids"],
        json!([1, 4]),
        "the ravager far off stays; the chicken gave way to a nearer one: {result}"
    );
    assert_eq!(result["notes"], json!([true, false, true, false, true]), "{result}");
    assert_eq!(result["list"], json!([[2, 10], [8, 30]]), "the diamond took the far coal's slot: {result}");
    assert!(result["bytes"].as_u64().unwrap() < 100);
    assert!(result["placeBytes"].as_u64().unwrap() < 1200, "{result}");
}

/// Perception on a simulated bot in a built scene: an entity ahead is seen, one behind its head or behind a wall is
/// not; the world scan sees an exposed iron ore (not a buried diamond), lava near, the light, and stays in budget.
#[test]
fn perception_scene_on_a_simulated_bot() {
    let engine = Engine::start_simulated().expect("engine");
    let host = Host::start(
        engine.clone(),
        HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "senses".to_owned() },
    )
    .expect("host");
    let id = eval(
        &host,
        r#"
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
        "#,
    );
    let bot = engine.simulated_bot(id.as_u64().unwrap(), Duration::from_secs(10)).expect("bot");
    bot.join_world(0, 0).expect("join");
    wait_js(&host, "return globalThis.spawned && client.position().y < 64.1;", Duration::from_secs(10));
    eval(&host, "player.onFirstSpawn(client); return null;");
    let set = |x: i32, y: i32, z: i32, kind: BlockKind| {
        bot.receive(ClientboundBlockUpdate { pos: BlockPos::new(x, y, z), block_state: kind.into() }).unwrap();
    };
    // A wall at x 3 (z 2..5, y 64..66) between the bot and the husk; iron ore on the floor; diamond under the floor;
    // lava two blocks off.
    for z in 2..=5 {
        for y in 64..=66 {
            set(3, y, z, BlockKind::Stone);
        }
    }
    set(-3, 64, 2, BlockKind::IronOre);
    set(1, 62, 1, BlockKind::DiamondOre);
    set(1, 63, 1, BlockKind::Stone);
    set(-2, 63, -1, BlockKind::Lava);
    let mob = |id: i32, kind: EntityKind, x: f64, z: f64| {
        bot.receive(ClientboundAddEntity {
            id: MinecraftEntityId(id),
            uuid: uuid::Uuid::from_u128(id as u128),
            entity_type: kind,
            position: Vec3::new(x, 64.0, z),
            movement: Default::default(),
            x_rot: 0,
            y_rot: 0,
            y_head_rot: 0,
            data: 0,
        })
        .unwrap();
    };
    mob(700, EntityKind::Zombie, 0.5, 6.5);
    mob(701, EntityKind::Skeleton, 0.5, -10.5);
    mob(702, EntityKind::Husk, 5.5, 6.5);
    std::thread::sleep(Duration::from_millis(300));
    let result = wait_js(
        &host,
        r#"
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
        "#,
        Duration::from_secs(10),
    );
    assert_eq!(
        result["seen"],
        json!(["zombie"]),
        "the skeleton is behind its head, the husk behind the wall: {result}"
    );
    assert_eq!(result["threat"], "zombie", "the zombie is a threat; the remembered skeleton is not seen: {result}");
    assert_eq!(result["threatClass"], "hostile");
    assert_eq!(result["iron"], json!([-3, 64, 2, 4]), "the exposed ore is a place: {result}");
    assert_eq!(result["diamond"], Value::Null, "the buried diamond is not seen: {result}");
    assert_ne!(result["hazards"].as_i64().unwrap() & 2, 0, "lava within 3: {result}");
    assert_eq!(result["nearestHazard"]["tier"], 9);
    assert_eq!(result["sky"], true);
    assert_eq!(result["light"], 15, "open sky by day: {result}");
    assert_eq!(result["read"], 19 * 19 * 11, "the box with its margin: {result}");
    assert!(result["millis"].as_f64().unwrap() < 25.0, "a scan in budget even unoptimised: {result}");
    assert_eq!(result["rescanned"], 0, "nothing moved, nothing changed: {result}");
    assert!(result["skipped"].as_u64().unwrap() >= 1);
    assert!(result["bytes"].as_u64().unwrap() < 3000, "bounded perception state: {result}");
}

fn wait_js(host: &Host, code: &str, timeout: Duration) -> Value {
    let until = Instant::now() + timeout;
    loop {
        let value = eval(host, code);
        if value != Value::Null && value != Value::Bool(false) {
            return value;
        }
        assert!(Instant::now() < until, "timed out waiting for: {code}");
        std::thread::sleep(Duration::from_millis(50));
    }
}

/// The catalogue: every facet derived from the data (advancements, crafted and smelted items, mobs to kill, breed
/// and trade with, biomes, structures, dimensions) is covered by a goal or listed as unreached (never) or pending
/// (a later wave); none is in neither, and no listed one is covered. Prints the counts per facet.
#[test]
fn catalogue_covers_every_facet_or_lists_it() {
    if !game_data() {
        return;
    }
    let host = host();
    let report = eval(
        &host,
        r#"
        const { catalogue } = await import('azaleajs:goals/catalogue');
        return await catalogue();
        "#,
    );
    let facets = report["facets"].as_object().unwrap();
    for (facet, total) in facets {
        eprintln!(
            "{facet:12} {total:5} facets: {:5} covered, {:4} pending, {:3} unreached",
            report["covered"][facet], report["pending"][facet], report["unreached"][facet]
        );
    }
    let missing = report["missing"].as_array().unwrap();
    assert!(
        missing.is_empty(),
        "facets no goal covers and no list names (add a goal, or a line to js/goals/pending.txt or unreached.txt):\n{}",
        missing.iter().map(|key| key.as_str().unwrap()).collect::<Vec<_>>().join("\n")
    );
    let stale = report["stale"].as_array().unwrap();
    assert!(
        stale.is_empty(),
        "listed facets that a goal now covers or the data no longer has (take them out of the lists):\n{}",
        stale.iter().map(|key| key.as_str().unwrap()).collect::<Vec<_>>().join("\n")
    );
    for facet in ["advancement", "craft", "smelt", "kill", "breed", "trade", "biome", "structure", "dimension"] {
        assert!(facets.contains_key(facet), "{facet} facets: {report}");
    }
    assert!(report["covered"]["craft"].as_u64().unwrap() > 500, "{report}");
    assert!(report["covered"]["kill"].as_u64().unwrap() > 50, "{report}");
    assert!(report["covered"]["advancement"].as_u64().unwrap() >= 10, "{report}");
    let pending: u64 = report["pending"].as_object().unwrap().values().map(|count| count.as_u64().unwrap()).sum();
    assert!(pending > 0, "phase 2 leaves most facets for later waves, counted: {report}");
}

/// A block is never placed where the bot's own body is (the server refuses it): standing near a block's edge, its
/// 0.6-wide box crosses into the next cell, which is then no place for a block.
#[test]
fn placing_avoids_the_bots_body() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
        const { overlapsBody } = await import('azaleajs:skills');
        const at = (x, z) => fakePlayer(fakeClient(), { here: new Vec3(x, 64, z) });
        const cell = (x, y, z) => new Vec3(x, y, z);
        return {
          middle: [overlapsBody(at(0.5, 0.5), cell(0, 64, 0)), overlapsBody(at(0.5, 0.5), cell(1, 64, 0)), overlapsBody(at(0.5, 0.5), cell(0, 66, 0))],
          edge: [overlapsBody(at(0.9, 0.5), cell(1, 64, 0)), overlapsBody(at(0.9, 0.5), cell(1, 65, 0)), overlapsBody(at(0.9, 0.5), cell(-1, 64, 0))],
        };
        "#,
    );
    assert_eq!(result["middle"], json!([true, false, false]), "{result}");
    assert_eq!(result["edge"], json!([true, true, false]), "at x 0.9 the body reaches into x 1: {result}");
}

/// The chase: a cow that bolts is run down (steering by hand, sprinting), hit only with the swing charged, and its
/// death is a kill where it fell; one that outruns the bot and gets past `giveUpDistance` got away, and a blocked
/// straight line goes by the path finder. Prey: the calm one before a nearer one that runs.
#[test]
fn hunting_runs_the_prey_down() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["won"], true, "{result}");
    assert_eq!(result["hits"], 3, "{result}");
    assert_eq!(result["sprinted"], true, "it sprints after a cow that runs: {result}");
    assert!(result["minGap"].as_f64().unwrap() >= 600.0, "a sword swing charges 0.65 s between hits: {result}");
    assert_eq!(result["lost"], "got away", "{result}");
    assert_eq!(result["pathed"], true, "no straight line: the path finder: {result}");
    assert_eq!(result["picked"], 2, "the calm cow before the nearer one that runs: {result}");
}

/// The night is a need on a schedule: from the evening a bot with a shelter far off heads home, from dusk every bot
/// takes cover; by day it is no goal. Pursuit lets it break into the running goal (`urgent`), and the goal it broke
/// into goes on after it, the same goal object.
#[test]
fn night_is_scheduled_and_breaks_into_a_goal() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    let schedule = &result["schedule"];
    assert_eq!(schedule["noonFar"], 0, "{result}");
    assert_eq!(schedule["eveningFar"], 1, "evening, a shelter 60 blocks off: home while it is light: {result}");
    assert_eq!(schedule["eveningNone"], 0, "no shelter: nothing to walk to in the evening: {result}");
    assert_eq!(schedule["duskNone"], 1, "dusk: under cover, shelter or not: {result}");
    assert_eq!(schedule["midnight"], 1, "{result}");
    assert_eq!(schedule["nextDay"], 0, "{result}");
    assert_eq!(result["log"], json!(["long runs", "long stopped", "dusk", "long runs", "long finished"]), "{result}");
    assert_eq!(result["sameLong"], true, "{result}");
    assert_eq!(result["taken"], 1, "the long goal was taken up once and resumed: {result}");
}

/// The stuck detector: a behaviour that stays in one state without moving or its inventory changing is counted
/// (`stuck.<state>`) and asked to let go; one whose waiting is the point (idle) is not.
#[test]
fn the_stuck_detector_counts_and_lets_go() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    let busy = &result["busy"];
    assert!(busy["counters"]["tester.stuck"].as_u64().unwrap_or(0) >= 1, "{result}");
    assert!(
        busy["counters"]["tester.stuck.loop_tools:stone_mine:stone"].as_u64().unwrap_or(0) >= 1,
        "by state: {result}"
    );
    assert!(busy["unstuck"].as_u64().unwrap() >= 1, "and asked to let go: {result}");
    assert_eq!(result["idle"]["counters"]["tester.stuck"], Value::Null, "waiting is not stuck: {result}");
}

/// Walks: a goal the path finder finds no way to ends at the first empty search ('no path'), and a walk to it again
/// from about the same spot ends at once, with no search; from somewhere else it is tried again.
#[test]
fn unreachable_goals_are_not_searched_again() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["first"], "no path", "{result}");
    assert_eq!(result["searches"][0], false, "no retry of an empty search: {result}");
    assert_eq!(result["again"], "no path", "{result}");
    assert_eq!(result["countAfterAgain"], 1, "the second walk searched nothing: {result}");
    assert_eq!(result["elsewhere"], "no path", "{result}");
    assert_eq!(result["searches"].as_array().unwrap().len(), 2, "from 30 blocks off it is tried again: {result}");
}

/// A bed of any colour: the colour it has most wool of; the bed goal has no colour of its own unless given one.
#[test]
fn a_bed_of_any_colour() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
        const { woolColour, Bed } = await import('azaleajs:goals/story/bed');
        const have = (counts) => (kind) => counts[kind] ?? 0;
        return {
          none: woolColour(have({})),
          mixed: woolColour(have({ white_wool: 1, black_wool: 3, brown_wool: 2 })),
          label: new Bed({}).label,
          given: new Bed({ item: 'red_bed' }).label,
        };
        "#,
    );
    assert_eq!(result["none"], json!({ "colour": "white", "count": 0 }), "{result}");
    assert_eq!(result["mixed"], json!({ "colour": "black", "count": 3 }), "{result}");
    assert_eq!(result["label"], "bed");
    assert_eq!(result["given"], "bed:red_bed");
}

/// The report's facets: per goal facet what was attempted, achieved and never attempted, from the counters; with the
/// game data, the catalogue's facets achieved by the evidence (advancements, statistics).
#[test]
fn the_facets_report() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { facetsSection } = await import('azaleajs:facets');
        const none = await facetsSection({ 'drifter.mined': 3 });
        const section = await facetsSection({
          'pursuit.goal.tools': 3, 'pursuit.goal.settle': 2, 'pursuit.goal-done.tools:wooden': 2, 'pursuit.goal-done.settle': 2,
          'survival.advancement.story/mine_stone': 2, 'survival.stat.crafted.wooden_pickaxe': 2, 'survival.stat.killed.cow': 1,
        });
        return { none, story: section.goals.story, catalogue: section.catalogue, evidence: section.evidence };
        "#,
    );
    assert_eq!(result["none"], Value::Null, "no goal-pursuing bots, no section: {result}");
    let story = &result["story"];
    assert_eq!(story["attempted"], json!({ "settle": 2, "tools": 3 }), "{result}");
    assert_eq!(story["achieved"], json!({ "settle": 2, "tools:wooden": 2 }), "{result}");
    let never: Vec<&str> = story["neverAttempted"].as_array().unwrap().iter().map(|id| id.as_str().unwrap()).collect();
    assert!(never.contains(&"shelter") && never.contains(&"bed") && !never.contains(&"tools"), "{result}");
    assert_eq!(result["evidence"]["advancements"]["story/mine_stone"], 2, "{result}");
    if game_data() {
        let catalogue = &result["catalogue"];
        assert_eq!(catalogue["advancement"]["achieved"], 1, "{result}");
        assert_eq!(catalogue["craft"]["achieved"], 1, "{result}");
        assert_eq!(catalogue["kill"]["achieved"], 1, "{result}");
        assert!(catalogue["advancement"]["covered"].as_u64().unwrap() > 0, "{result}");
    }
}

/// Base keeping: a table put down away from home is picked up again when the obtain is done (dug, the drop walked
/// onto), one that is gone or far off is let be; near home is home, where the table stays.
#[test]
fn a_table_put_down_away_from_home_is_carried_on() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["here"], json!(["crafting_table"]), "{result}");
    assert_eq!(result["cleared"], Value::Null, "{result}");
    assert_eq!(result["gone"], json!([]), "{result}");
    assert_eq!(result["far"], json!([]), "a table left far behind is not walked back to: {result}");
    assert_eq!(result["away"], false);
    assert_eq!(result["home"], true);
}

/// The reflexes added for the first days: gravel in its head is dug out; a hostile hitting it at arm's length is
/// fought back when it is armed and not low, not when bare-handed, low, or the mob explodes.
#[test]
fn suffocation_and_counter_reflexes_trigger() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert!(result["buried"].as_f64().unwrap() > 0.9, "{result}");
    assert_eq!(result["clear"].as_f64(), Some(0.0));
    assert!(result["armed"].as_f64().unwrap() >= 0.5, "armed and hit at arm's length: fight back: {result}");
    assert_eq!(result["bare"].as_f64(), Some(0.0), "bare hands: {result}");
    assert_eq!(result["low"].as_f64(), Some(0.0), "low health: {result}");
    assert_eq!(result["far"].as_f64(), Some(0.0), "{result}");
    assert_eq!(result["creeper"].as_f64(), Some(0.0), "never a creeper: {result}");
}

/// The need-tree's use sources: a fish comes off a rod, honeycomb from shears on a full nest, a stripped
/// log from an axe on a log, concrete from its powder set in water, a water bucket from a bucket in water, milk from
/// a bucket on a cow, weathered copper from copper left out, wheat from grown crops in sight (and not otherwise from a
/// field's young crops), a trade it knows of; a cat is not hunted for string.
#[test]
fn use_sources_in_the_need_tree() {
    if !game_data() {
        return;
    }
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["cod"], "fish [fishing_rod] / fish cod", "{result}");
    assert_ne!(result["codFromNothing"], "no way", "{result}");
    assert_eq!(result["honeycomb"], "use [shears] / use honeycomb", "{result}");
    assert_eq!(result["stripped"], "use [stone_axe] / use stripped_oak_log", "{result}");
    assert_eq!(result["concrete"], "set [stone_pickaxe] / set white_concrete", "{result}");
    assert_eq!(result["bucket"], "fill [bucket] / fill water_bucket", "{result}");
    assert_eq!(result["milk"], "use [bucket] / use milk_bucket", "{result}");
    assert_eq!(result["copper"], "weather [stone_pickaxe] / weather exposed_copper", "{result}");
    assert_eq!(result["wheatGrown"], "harvest / harvest wheat", "{result}");
    assert_ne!(result["wheatYoung"], "mine", "a field's young wheat is not broken for its seed: {result}");
    assert_eq!(result["traded"], "trade / trade bread", "{result}");
    assert_ne!(result["string"], "cat", "{result}");
}

/// Lava the bot keeps firing at from one spot (walled in beside it) is covered with a block the second time, and
/// with nothing to cover it with, let be for a while instead of fled from three times a second.
#[test]
fn lava_beside_it_is_covered_then_let_be() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["ran"], 1, "{result}");
    assert_eq!(result["counts"], json!(["let-be"]), "{result}");
    assert_eq!(result["letBe"], 0, "let be from that spot: {result}");
    assert_eq!(result["inLava"], 1, "in it, it always gets out: {result}");
}

/// Landmarks: a structure is recognised by its template blocks (and its dwellers), its variant from the biome there,
/// once (a second look from near the same spot finds nothing new), with its containers to loot; the evidence counted.
#[test]
fn landmarks_are_recognised_once() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["first"], json!(["abandoned_camp_birch_forest"]), "{result}");
    assert_eq!(result["again"], 0, "{result}");
    assert_eq!(result["counts"], json!(["evidence.structure.abandoned_camp_birch_forest"]), "{result}");
    assert!(result["container"].is_array(), "its barrel is there to loot: {result}");
}

/// Every bundled goal is in `survival`'s list with a weight above zero (its own, or `rest`): with enough bots and time
/// every goal is tried.
#[test]
fn survival_reaches_every_goal() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { loadGoals } = await import('azaleajs:load');
        const { expandGoals } = await import('azaleajs:pursuit');
        const { Survival } = await import('azaleajs:archetypes/survival');
        const known = await loadGoals();
        const entries = expandGoals(Survival.goals, known, {});
        const weighted = new Set(entries.filter((entry) => entry.weight > 0).map((entry) => entry.id));
        return { missing: [...known.keys()].filter((id) => !weighted.has(id)), count: known.size };
        "#,
    );
    assert_eq!(result["missing"], json!([]), "{result}");
    assert!(result["count"].as_u64().unwrap() >= 25, "{result}");
}

/// A goal with `after` scores nothing until that many story stages are done.
#[test]
fn a_goal_waits_for_its_stage() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { scoreEntry } = await import('azaleajs:pursuit');
        const { Goal } = await import('azaleajs:goals');
        class Later extends Goal { static id = 'later'; }
        const entry = { weight: 2, instance: new Later({ after: 6 }), coolUntil: 0 };
        const perception = {};
        return [scoreEntry(entry, {}, perception, 5), scoreEntry(entry, {}, perception, 6)];
        "#,
    );
    assert_eq!(numbers(&result), vec![0.0, 1.0], "{result}");
}
