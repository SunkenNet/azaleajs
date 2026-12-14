//! The bot framework without a server: the archetype loop (setup, steps padded to 250 ms, the 1 s backoff after an
//! error, teardown), mix assignment, the Brain's choice between behaviours (azaleajs:brain), what the Senses report
//! from the client's events (azaleajs:senses), the personality traits a bot rolls, the --seed streams, hashed homes,
//! archetypes driven by a fake player (their defaults, their load flavour, the options that fix their targets), and
//! runs against local sockets (join pacing, when a run ends, rejoins, a script's Run and its settings).

use std::time::Duration;

use azaleajs_engine::Engine;
use azaleajs_js::run::RunSpec;
use azaleajs_js::{Host, HostConfig};
use serde_json::{Value, json};

fn host() -> Host {
    let engine = Engine::start(None).expect("engine");
    Host::start(
        engine,
        HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "framework".to_owned() },
    )
    .expect("host")
}

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(60)).expect("eval")
}

/// Writes a file for one test under the target's scratch folder; the test removes it.
fn scratch_file(name: &str, content: &str) -> std::path::PathBuf {
    let folder = std::path::PathBuf::from(env!("CARGO_TARGET_TMPDIR")).join("framework");
    std::fs::create_dir_all(&folder).unwrap();
    let file = folder.join(format!("{}-{name}", std::process::id()));
    std::fs::write(&file, content).unwrap();
    file
}

#[test]
fn archetype_loop_pads_steps_and_backs_off_after_errors() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    let kinds: Vec<&str> = result["kinds"].as_array().unwrap().iter().map(|kind| kind.as_str().unwrap()).collect();
    assert_eq!(kinds.first(), Some(&"setup"));
    assert_eq!(kinds.last(), Some(&"teardown"));
    let gaps: Vec<f64> = result["gaps"].as_array().unwrap().iter().map(|gap| gap.as_f64().unwrap()).collect();
    assert!(gaps.iter().all(|gap| *gap >= 245.0), "steps are padded to 250 ms: {gaps:?}");
    // The step after the failing one waits the 1 s error backoff (plus the padding).
    assert!(gaps[1] >= 990.0, "the error backoff: {gaps:?}");
    assert_eq!(result["errors"], 1);
    assert_eq!(result["problems"][0][0], "error");
    assert!(result["problems"][0][1].as_str().unwrap().contains("step: boom"));
    assert_eq!(result["home"], "(1, 2, 3)");
    assert!(result["counters"]["tester.noop"].as_f64().unwrap() >= 2.0);
}

/// `--mix`: each bot's archetype comes from a golden-ratio sequence over the weights in the order written, so
/// any number of bots is very close to the mix's proportions.
#[test]
fn mix_proportions_follow_the_weights() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    let miners = result["counts"]["miner"].as_f64().unwrap();
    assert!((98.0..=102.0).contains(&miners), "miners within 2 of 100: {miners}");
    assert_eq!(result["short"], true, "{result}");
    assert_eq!(result["long"], true, "{result}");
    // index 0: fraction 0.5 of 2 -> 1 -> the second written; index 1: 0.118 -> 0 -> the first.
    assert_eq!(result["written"], "idle,casual");
    assert_eq!(result["swapped"], "casual,idle", "the order written decides");
    assert_eq!(result["zeroSkipped"], json!(["b"]), "a weight of 0 gets no bots");
    assert!(result["refused"].as_str().unwrap().contains("at least one weight"));
    assert_eq!(result["merged"], json!([{ "id": "a", "weight": 3 }, { "id": "b", "weight": 1 }]));
}

/// `teleportToHome`: a drifter's home is a spot hashed from its name within `worldBorder` blocks of 0,0, the
/// same for the same name.
#[test]
fn drifter_homes_are_hashed_from_the_name() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { hashedHome } = await import('azaleajs:archetypes/drifter');
        const golden = [["Bot_1",2500,935,-969],["Bot_1",300,193,194],["Bot_2",2500,1669,2497],["Bot_2",300,214,31],
          ["Bot_17",2500,-962,832],["Bot_17",300,40,250],["zz",2500,-2476,-820],["zz",300,43,287],
          ["Notch",2500,-2055,-703],["Notch",300,35,37]];
        return golden.filter(([name, border, x, z]) => {
          const home = hashedHome(name, border);
          return home.x !== x || home.z !== z;
        }).map(([name, border]) => [name, border, hashedHome(name, border)]);
        "#,
    );
    assert_eq!(result, json!([]), "homes that differ from the golden ones");
}

/// `--seed`: each bot its own stream from seed * 0x9e3779b97f4a7c15 + index + session * 0x2545f4914f6cdd1d, read by
/// every random choice an archetype makes.
#[test]
fn seed_gives_every_bot_its_own_stream() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    let golden: u64 = 0x9e37_79b9_7f4a_7c15;
    let session: u64 = 0x2545_f491_4f6c_dd1d;
    assert_eq!(result["plain"], json!(golden.to_string()));
    assert_eq!(
        result["withSession"],
        json!(7u64.wrapping_mul(golden).wrapping_add(3).wrapping_add(session).to_string())
    );
    for key in ["same", "otherIndex", "otherSeed", "inRange", "archetypeSame", "archetypeDiffers", "noSeedIsMathRandom"]
    {
        assert_eq!(result[key], true, "{key}: {result}");
    }
    let mean = result["mean"].as_f64().unwrap();
    assert!((0.49..0.51).contains(&mean), "mean {mean}");
}

fn close(value: &Value, expected: f64) -> bool {
    value.as_f64().is_some_and(|value| (value - expected).abs() < 1e-9)
}

#[test]
fn brain_chooses_by_utility_times_weight_and_switches() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(
        result["traits"],
        json!({ "aggression": 0.5, "courage": 0.9, "curiosity": 0.5, "sociability": 0.5, "greed": 0.5, "patience": 0.5, "skill": 0.5 })
    );
    assert_eq!(result["shared"], true, "every behaviour reads the brain's traits");
    assert_eq!(result["behaviourOptions"], 40, "run options reach the behaviours");
    assert_eq!(result["configured"], json!({ "sightRange": 10 }), "the senses option configures the senses");
    assert_eq!(result["friends"], json!(["friend"]), "the run's other bots are friends");
    // score = clamp(utility) × weight (+ noise, 0 here); a utility that throws scores 0 and is a problem.
    assert!(
        close(&result["scores"]["walker"], 0.8)
            && close(&result["scores"]["fleer"], 0.2)
            && close(&result["scores"]["broken"], 0.0),
        "{}",
        result["scores"]
    );
    assert_eq!(result["problems"], json!(["broken utility: no utility"]));
    assert_eq!(result["first"], "walker");
    assert_eq!(result["stillWalking"], "walker", "a behaviour less than switchMargin better does not interrupt");
    assert_eq!(result["second"], "fleer");
    assert_eq!(result["sticky"], "fleer", "the running behaviour keeps the bot on a tie");
    assert_eq!(result["kept"]["id"], "fleer", "the running behaviour keeps the bot when nothing wants it");
    assert!(close(&result["kept"]["score"], 0.1), "on its stickiness alone: {}", result["kept"]);
    assert_eq!(result["none"], Value::Null, "nothing running and nothing wanted: no choice");
    assert!(close(&result["clamped"], 1.0), "utility is clamped to 1: {}", result["clamped"]);
    assert_eq!(
        result["log"],
        json!(["enter walker", "step walker", "walker interrupted true", "leave walker", "enter fleer", "step fleer"])
    );
    assert_eq!(result["counters"]["tester.chose.walker"], 1);
    assert_eq!(result["counters"]["tester.chose.fleer"], 1);
    assert_eq!(result["counters"]["tester.interrupted.walker"], 1);
    assert_eq!(result["times"], json!(["tester.walker", "tester.fleer"]), "time in each behaviour is reported");
    assert_eq!(result["actions"], 2, "the brain's actions are its behaviours'");
    assert!(
        result["stops"].as_u64().unwrap() >= 3,
        "each switch and the interruption stop the player: {}",
        result["stops"]
    );
}

#[test]
fn traits_roll_around_the_personality_within_range() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["keys"], result["traits"]);
    assert_eq!(
        result["traits"],
        json!(["aggression", "courage", "curiosity", "sociability", "greed", "patience", "skill"])
    );
    let range = |name: &str| (result["range"][name][0].as_f64().unwrap(), result["range"][name][1].as_f64().unwrap());
    // personality ± jitter, clamped to 0..1; an untouched trait rolls around 0.5.
    let (low, high) = range("aggression");
    assert!(low >= 0.8 - 1e-9 && high == 1.0, "aggression {low}..{high}: clamped at 1");
    let (low, high) = range("courage");
    assert!(low == 0.0 && high <= 0.2 + 1e-9, "courage {low}..{high}: clamped at 0");
    let (low, high) = range("curiosity");
    assert!(low >= 0.55 - 1e-9 && high <= 0.85 + 1e-9 && high - low > 0.25, "curiosity {low}..{high}");
    for name in ["sociability", "greed", "patience", "skill"] {
        let (low, high) = range(name);
        assert!(low >= 0.35 - 1e-9 && high <= 0.65 + 1e-9 && high - low > 0.25, "{name} {low}..{high}");
    }
    assert!(result["distinct"].as_u64().unwrap() > 1990, "every bot rolls its own: {}", result["distinct"]);
    // The same random draws give the same personality: value = base + (draw × 2 − 1) × jitter.
    assert_eq!(result["fixedA"], result["fixedB"]);
    let fixed = &result["fixedA"];
    for (name, expected) in [
        ("aggression", 0.75),
        ("courage", 0.25),
        ("curiosity", 0.7),
        ("sociability", 0.4),
        ("greed", 0.6),
        ("patience", 0.66),
    ] {
        assert!(close(&fixed[name], expected), "{name}: {} (expected {expected})", fixed[name]);
    }
    // No jitter: exactly the personality over neutral 0.5.
    let still = json!({ "aggression": 0.95, "courage": 0.05, "curiosity": 0.7, "sociability": 0.5, "greed": 0.5, "patience": 0.5, "skill": 0.5 });
    assert_eq!(result["still"], json!([still, still]));
    // Exact traits win, clamped.
    assert_eq!(result["exact"]["patience"], 1);
    assert_eq!(result["exact"]["greed"], 0);
    assert_eq!(result["exact"]["courage"], 0.33);
    assert_eq!(
        result["neutral"],
        json!({ "aggression": 0.5, "courage": 0.5, "curiosity": 0.5, "sociability": 0.5, "greed": 0.5, "patience": 0.5, "skill": 0.5 })
    );
}

#[test]
fn senses_report_sight_pain_sound_chat_and_body() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const { Senses } = await import('azaleajs:senses');
        const { EventEmitter } = await import('azaleajs:events');
        const { Vec3 } = await import('azaleajs:vec3');
        const { ItemStack } = await import('azaleajs:item');
        const entity = (id, kind, category, x, z, extra = {}) => ({ id, kind, category, position: new Vec3(x, 64, z), height: 1.8, username: null, ...extra });
        const entities = new Map();
        const add = (...list) => { for (const e of list) entities.set(e.id, e); };
        add(
          entity(10, 'zombie', 'hostile', 0.5, 6),                      // ahead: seen
          entity(11, 'skeleton', 'hostile', 0.5, -10),                  // behind, far: not seen
          entity(12, 'spider', 'hostile', 0.5, -3),                     // behind, within feelRange: felt
          entity(13, 'husk', 'hostile', 0.5, 20),                       // ahead, behind a wall
          entity(14, 'zombie', 'hostile', 0.5, 60),                     // beyond sightRange
          entity(20, 'player', 'player', 3, 8, { username: 'friend' }),
          entity(21, 'player', 'player', -3, 12, { username: 'griefer' }),
          entity(22, 'villager', 'passive', 1, 9),
          entity(23, 'item', 'object', -1, 5),
          entity(24, 'cow', 'animal', 2, 7),
        );
        const blocked = new Set([13]);
        const client = Object.assign(new EventEmitter(), {
          entityId: () => 1,
          entity: (id) => entities.get(id) ?? null,
          position: () => new Vec3(0.5, 64, 0.5),
          viewVector: () => new Vec3(0, 0, 1),
          health: () => 20,
          hunger: () => ({ food: 15 }),
          airSupply: () => 280,
          physics: () => ({ inWater: true }),
          time: { dayTime: 1000 },
          inventory: () => ({ playerItems: () => [new ItemStack('stone', 3), new ItemStack('bread', 2)] }),
          world: () => ({ raycast: () => null }),
          // The engine's line-of-sight check: a wall hides the blocked entities.
          _op: (name, args) => args.targets.map((target) => ![...blocked].some((id) => {
            const at = entities.get(id)?.position;
            return at && Math.abs(at.x - target.x) < 0.01 && Math.abs(at.z - target.z) < 0.01;
          })),
        });
        const player = { name: 'sim_bot', entities: () => [...entities.values()] };
        const senses = new Senses(player);
        senses.attach(client);
        const names = (list) => list.map((memory) => memory.name).sort();
        const summary = (p) => ({
          seen: p.seen.map((m) => m.id).sort((a, b) => a - b), hostiles: names(p.hostiles), friends: names(p.friends),
          strangers: names(p.strangers), npcs: names(p.npcs), drops: names(p.drops),
          threats: p.threats.map((m) => [m.name, m.danger]), threat: p.threat?.name ?? null,
          threatDistance: Number.isFinite(p.threatDistance) ? Math.round(p.threatDistance * 100) / 100 : null,
          attacker: p.attacker?.name ?? null, hurtRecently: p.hurtRecently,
          disturbance: p.disturbance ? { kind: p.disturbance.kind, source: p.disturbance.source } : null,
          mention: p.mention?.speaker ?? null,
        });
        const friends = new Set(['friend']);
        const out = {};
        const first = senses.perceive(friends);
        out.first = summary(first);
        out.body = { health: first.health, healthFraction: first.healthFraction, food: first.food, air: first.air, inWater: first.inWater, isDay: first.isDay, foodItem: first.foodItem?.kind ?? null };

        // Pain: a hit from a player makes it the attacker, the worst threat, and a disturbance where it stood.
        client.emit('damageEvent', { id: 2, sourceId: 21 });            // someone else was hurt: ignored
        out.otherHurt = summary(senses.perceive(friends)).attacker;
        client.emit('damageEvent', { id: 1, sourceId: 21 });
        out.hurt = summary(senses.perceive(friends));
        // A health drop with no damage event (a fall) still hurts.
        senses.hurtAt = 0;
        client.emit('setHealth', { health: 20 });
        out.noDrop = senses.perceive(friends).hurtRecently;
        client.emit('setHealth', { health: 15 });
        out.fell = senses.perceive(friends).hurtRecently;

        // Hearing: a sound worth a look; ambient sounds, ones too near (felt) or too far are not.
        senses.disturbances = [];
        client.emit('sound', { name: 'ambient.cave', position: { x: 10, y: 64, z: 0 }, volume: 1 });
        client.emit('sound', { name: 'block.chest.open', position: { x: 2, y: 64, z: 1 }, volume: 1 });
        client.emit('sound', { name: 'block.chest.open', position: { x: 90, y: 64, z: 0 }, volume: 1 });
        out.quiet = senses.disturbances.length;
        client.emit('sound', { name: 'block.chest.open', position: { x: 12, y: 64, z: 0 }, volume: 1 });
        out.sound = summary(senses.perceive(friends)).disturbance;
        await new Promise((resolve) => setTimeout(resolve, 5));
        // A player's arm swing nearby is heard; a mob's is not.
        client.emit('animate', { id: 24 });
        client.emit('animate', { id: 20 });
        out.swing = summary(senses.perceive(friends)).disturbance;
        senses.dismiss(senses.perceive(friends).disturbance);
        out.afterDismiss = summary(senses.perceive(friends)).disturbance;

        // Chat: a line another player said with the bot's name in it; not its own, not a system line.
        senses.onMessage('<sim_bot> I am sim_bot');
        senses.onMessage('sim_bot joined the game');
        out.noMention = summary(senses.perceive(friends)).mention;
        senses.onMessage('<alex> hey sim_bot, over here');
        out.mention = summary(senses.perceive(friends)).mention;

        // Gone: a removed entity is no threat any more.
        client.emit('removeEntities', { ids: [10, 12] });
        entities.delete(10);
        entities.delete(12);
        out.gone = summary(senses.perceive(friends)).threats;

        // Memory fades: what is no longer seen is forgotten after memoryMillis.
        senses.configure({ memoryMillis: 30, grudgeMillis: 30 });
        entities.delete(20);
        entities.delete(21);
        await new Promise((resolve) => setTimeout(resolve, 80));
        out.faded = summary(senses.perceive(friends));
        // Night, and death forgets everything.
        client.time.dayTime = 14000;
        out.night = senses.perceive(friends).isDay;
        client.emit('death');
        out.dead = { memory: senses.memory.size, disturbances: senses.disturbances.length, attacker: senses.lastAttackerId };
        return out;
        "#,
    );
    let first = &result["first"];
    // Sight: ahead in range and in the clear; behind only within feelRange; not through walls or beyond 48 blocks.
    assert_eq!(first["seen"], json!([10, 12, 20, 21, 22, 23, 24]), "{first}");
    assert_eq!(first["hostiles"], json!(["spider", "zombie"]));
    assert_eq!(first["friends"], json!(["friend"]));
    assert_eq!(first["strangers"], json!(["griefer"]));
    assert_eq!(first["npcs"], json!(["villager"]));
    assert_eq!(first["drops"], json!(["item"]));
    assert_eq!(first["threats"], json!([["spider", 0.5], ["zombie", 0.5]]), "hostiles are threats, nearest first");
    assert_eq!(first["threat"], "spider");
    assert_eq!(first["threatDistance"], 3.5);
    assert_eq!(first["attacker"], Value::Null);
    assert_eq!(first["hurtRecently"], false);
    assert_eq!(
        result["body"],
        json!({ "health": 20, "healthFraction": 1, "food": 15, "air": 280, "inWater": true, "isDay": true, "foodItem": "bread" })
    );

    assert_eq!(result["otherHurt"], Value::Null);
    let hurt = &result["hurt"];
    assert_eq!(hurt["attacker"], "griefer");
    assert_eq!(hurt["threat"], "griefer", "whoever hurt it is the worst threat, however far");
    assert_eq!(hurt["threats"][0], json!(["griefer", 1]));
    assert_eq!(hurt["hurtRecently"], true);
    assert_eq!(hurt["disturbance"], json!({ "kind": "hurt", "source": "griefer" }));
    assert_eq!(result["noDrop"], false);
    assert_eq!(result["fell"], true);

    assert_eq!(result["quiet"], 0, "ambient, felt and far sounds are not disturbances");
    assert_eq!(result["sound"], json!({ "kind": "sound", "source": "block.chest.open" }));
    assert_eq!(result["swing"], json!({ "kind": "swing", "source": "friend" }));
    assert_eq!(
        result["afterDismiss"],
        json!({ "kind": "sound", "source": "block.chest.open" }),
        "a checked disturbance gives way to the next freshest"
    );

    assert_eq!(result["noMention"], Value::Null);
    assert_eq!(result["mention"], "alex");

    let gone: Vec<&str> = result["gone"].as_array().unwrap().iter().map(|threat| threat[0].as_str().unwrap()).collect();
    assert_eq!(gone, ["griefer"], "removed hostiles are no threat: {}", result["gone"]);
    let faded = &result["faded"];
    assert_eq!(faded["threats"], json!([]), "{faded}");
    assert_eq!(faded["attacker"], Value::Null, "the grudge ran out");
    assert_eq!(faded["seen"], json!([22, 23, 24]), "{faded}");
    assert_eq!(result["night"], false);
    assert_eq!(result["dead"], json!({ "memory": 0, "disturbances": 0, "attacker": null }));
}

/// A fake run and player for driving one archetype without a server: the player records the verbs it is asked for.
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
"#;

fn eval_with_fakes(host: &Host, code: &str) -> Value {
    eval(host, &format!("{FAKES}\n{code}"))
}

/// The fighter fights the run's bots only; in a load run (its loadDefaults) it hunts monsters, players only with `pvp`,
/// then animals. A scenario's `load: true` makes a load run; a --mix plan does not.
#[test]
fn fighter_targets_follow_its_flavour() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["plain"], "bot_1", "the fighter takes a bot of the run, never a stranger: {result}");
    assert_eq!(result["plainNoBots"], Value::Null, "outside a load run it has no mobs: {result}");
    assert_eq!(result["load"], "zombie", "a load-run fighter takes the monster before any player: {result}");
    assert_eq!(result["loadPvpNoMonster"], "alex");
    assert_eq!(result["loadNoPvpNoMonster"], Value::Null, "{result}");
    // The defaults have no bots or mobs switch: left out, it fights the run's bots and no mobs.
    assert_eq!(result["optionsPlain"], json!([null, null, "bots", false]));
    assert_eq!(result["optionsLoad"], json!([false, true, "all", true]));
    assert_eq!(result["optionsOff"], json!([null, null, "bots", false]));
    assert_eq!(result["optionsOn"], json!([false, true, "all", true]));
    assert_eq!(result["optionsGiven"], json!([true, true, "all", true]));

    // A --mix plan is not a load run; a scenario with load: true is.
    eval(&host, "await import('azaleajs:run'); return null;");
    let mix = host
        .call(0, "__azaleajs_plan", json!({ "mix": "fighter:1", "count": 2 }), Duration::from_secs(60))
        .expect("plan");
    assert_eq!(mix["load"], false);
    let scenario =
        scratch_file("load.scenario.mjs", "export default { bots: [{ archetype: 'fighter', count: 2 }], load: true };");
    let load = host.call(0, "__azaleajs_plan", json!({ "spec": scenario.to_string_lossy() }), Duration::from_secs(60));
    let _ = std::fs::remove_file(&scenario);
    let load = load.expect("plan");
    assert_eq!(load["load"], true, "{load}");
    assert_eq!(load["entries"].as_array().unwrap().len(), 2, "{load}");
}

/// With `chatEvery` every bot but chatters says one of CHAT_LINES now and then, never a command. A chatter says a
/// line a step and runs no commands by default; in a load run it walks about and talks on its own clock, running one of
/// its `commands` (CHAT_COMMANDS unless given) half the time.
#[test]
fn chat_every_and_chatter_commands() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert!(result["wanderSays"].as_u64().unwrap() >= 5, "{result}");
    assert_eq!(result["wanderCommands"], 0, "chatEvery bots never run commands: {result}");
    assert_eq!(result["wanderLinesAreChatLines"], true);
    assert_eq!(result["chatterExtra"], 0, "chatters talk at their own pace: {result}");
    assert_eq!(result["loadDefault"], json!(["/list", "/help", "/me waves", "/seed", "/time query daytime"]));
    let commands = result["loadCommands"].as_array().unwrap();
    assert!(commands.len() >= 8 && result["loadSays"].as_u64().unwrap() >= 8, "about half and half: {result}");
    assert!(commands.iter().all(|command| result["defaults"].as_array().unwrap().contains(command)), "{result}");
    assert_eq!(result["loadWalks"], true, "a load-run chatter walks about: {result}");
    assert_eq!(result["plainCommands"], 0);
    assert_eq!(result["plainWalks"], 0);
    assert_eq!(result["givenCommands"], json!(["/spawn"]));
}

/// The explorer walks 32-block legs and turns back past 256 blocks (maxDistance 0: never); in a load run its legs are
/// 48-128 blocks with no limit unless maxDistance gives one. A follower with `leading` picks a leader by archetype and
/// join order, not by name; without it, the nearest bot.
#[test]
fn explorer_legs_and_follower_leaders() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        // Without `leading`: the nearest other bot, whatever it plays.
        const nearestLeader = new Follower(player, fakeRun({}, { botNames: names, botInfo: run.botInfo })).findLeader()?.username;
        const leader = follower.findLeader()?.username;
        const leaders = [...follower.leaderNames()].sort();
        // Without bot_0 in sight, the nearest leader that is not idle or a follower.
        delete entities.bot_0;
        const fallback = follower.findLeader()?.username;
        return { load, unbounded, bounded, plain, plainZero, leader, leaders, fallback, nearestLeader };
        "#,
    );
    let lengths = |key: &str| -> Vec<f64> {
        result[key]["lengths"].as_array().unwrap().iter().map(|v| v.as_f64().unwrap()).collect()
    };
    let load = lengths("load");
    assert!(load.iter().all(|leg| (47.9..=128.1).contains(leg)), "load-run legs are 48-128 blocks: {load:?}");
    assert!(load.iter().any(|leg| *leg > 64.0), "{load:?}");
    assert_eq!(result["load"]["turned"], 0, "a load-run explorer has no limit by default");
    assert_eq!(result["unbounded"]["turned"], 0, "maxDistance 0 is no limit");
    assert!(result["bounded"]["turned"].as_u64().unwrap() > 0, "maxDistance 300 turns back at 1000 out");
    assert!(lengths("plain").iter().all(|leg| (leg - 32.0).abs() < 0.01), "the explorer keeps 32-block legs");
    assert!(result["plain"]["turned"].as_u64().unwrap() > 0, "the explorer turns back past 256");
    assert_eq!(result["plainZero"]["turned"], 0, "maxDistance 0 is no limit outside a load run too");
    assert_eq!(result["nearestLeader"], "bot_1", "without leading a follower takes the nearest bot: {result}");
    assert_eq!(result["leader"], "bot_0", "with leading, the nearest earlier bot that leads, by archetype: {result}");
    assert_eq!(result["leaders"], json!(["bot_0", "bot_4"]));
    assert_eq!(result["fallback"], "bot_4", "{result}");
}

/// A failed session rejoin is tried again after the rejoin delay instead of failing the run; a bot still out at the end
/// shows in its summary and the 'rejoins-unfinished' counter.
#[test]
fn a_failed_session_rejoin_is_retried() {
    let host = host();
    // Nothing listens on port 1: every join is refused at once.
    host.shared.connection.write().address = "127.0.0.1:1".to_owned();
    *host.shared.settings.write() =
        json!({ "session": { "seconds": 0, "rejoinSeconds": 0.3 }, "joinTimeoutMillis": 3000 });
    let result = eval(
        &host,
        r#"
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        const { report } = await import('azaleajs:report');
        const bot = { name: 'retry_bot', planName: 'retry', archetypeId: 'idle', archetype: null, player: null, joined: true, loop: null, rejoining: false, sessionEnding: false };
        run.bots.push(bot);
        run.scheduleRejoin(bot, 10);
        const until = Date.now() + 20000;
        while (native.counter('rejoin-failures') < 3 && Date.now() < until) {
          await new Promise((resolve) => setTimeout(resolve, 100));
        }
        const rejoiningMeanwhile = bot.rejoining;
        native.setStopping(true);
        await new Promise((resolve) => setTimeout(resolve, 2500));
        await run.stopBots();
        return {
          unfinished: native.counter('rejoins-unfinished'),
          failures: native.counter('rejoin-failures'),
          rejoiningMeanwhile,
          problems: Object.keys(report.toJson().problems),
          summary: run.summaries().find((entry) => entry.name === 'retry_bot').ended,
        };
        "#,
    );
    assert!(result["failures"].as_f64().unwrap() >= 3.0, "retried: {result}");
    assert_eq!(result["rejoiningMeanwhile"], true, "the archetype keeps waiting for the bot: {result}");
    assert_eq!(result["problems"], json!([]), "a failed rejoin is not a problem: {result}");
    assert!(result["summary"].as_str().unwrap().starts_with("rejoin failed"), "{result}");
    assert_eq!(result["unfinished"], 1.0, "{result}");
}

/// Fixed targets from options, in the forms a command line gives them: roam and goap with `target`, squad with
/// `anchor`.
#[test]
fn fixed_targets_from_options() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert!(result["malformed"].as_str().unwrap().contains("not a point"), "{result}");
    assert_eq!(
        result["parsed"],
        json!([{ "x": 10, "y": 70, "z": -20 }, { "x": 10, "y": null, "z": -20 }, { "x": 1, "y": 2, "z": 3 }, { "x": 5, "y": null, "z": 6 }, null])
    );
    assert_eq!(
        result["roam"],
        json!([["goto", 10, 70, -20, 1.5, 30000]]),
        "roam walks there once, then stays: {result}"
    );
    assert_eq!(result["roamCounters"]["roam.reached-target"], 1);
    assert_eq!(result["flat"], json!([["gotoXZ", 7, 8, 1.5, 30000]]));
    // Squads of four: the first at the anchor, the second 8 blocks east.
    assert_eq!(result["anchors"][0], json!({ "x": 100, "y": 64, "z": 200 }));
    assert_eq!(result["anchors"][3], json!({ "x": 100, "y": 64, "z": 200 }));
    assert_eq!(result["anchors"][4], json!({ "x": 108, "y": 64, "z": 200 }));
    assert_eq!(result["goap"], json!([40, 64, -12]), "goap's objective, at the bot's height: {result}");
    assert_eq!(result["goapKept"], true, "the fixed objective stays once reached");
}

/// AZALEAJS_BOTS_DEBUG=1 prints each brain's traits and every change of mind; without it a brain prints nothing.
#[test]
fn brain_debug_lines_follow_azaleajs_bots_debug() {
    let host = host();
    let code = r#"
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
    "#;
    let quiet = eval_with_fakes(&host, code);
    assert_eq!(quiet, json!([]), "no debug lines without AZALEAJS_BOTS_DEBUG");
    // SAFETY: this test's process reads the variable only through the runtime's process.env, on the line below.
    unsafe { std::env::set_var("AZALEAJS_BOTS_DEBUG", "1") };
    let lines = eval_with_fakes(&host, code);
    unsafe { std::env::remove_var("AZALEAJS_BOTS_DEBUG") };
    let lines: Vec<&str> = lines.as_array().unwrap().iter().map(|line| line.as_str().unwrap()).collect();
    assert!(lines.iter().any(|line| line.starts_with("[brain] me is aggression ")), "{lines:?}");
    assert!(lines.iter().any(|line| line.starts_with("[brain] me: nothing -> busy (")), "{lines:?}");
}

/// Every plan names its bots `<prefix><index>` from 0: the given prefix, else the scenario's `namePrefix`, else
/// `bot_`; a name is at most 16 characters.
#[test]
fn bots_are_named_by_prefix_and_index() {
    let host = host();
    *host.shared.settings.write() = json!({ "options": {} });
    let names = |spec: RunSpec| -> Vec<String> {
        let plan = azaleajs_js::run::plan(&host, &spec).expect("plan");
        plan["entries"].as_array().unwrap().iter().map(|entry| entry["name"].as_str().unwrap().to_owned()).collect()
    };
    let mix = |prefix: Option<&str>| RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(3),
        name_prefix: prefix.map(str::to_owned),
        ..Default::default()
    };
    assert_eq!(names(mix(None)), ["bot_0", "bot_1", "bot_2"]);
    assert_eq!(names(mix(Some("load_"))), ["load_0", "load_1", "load_2"]);
    assert_eq!(names(mix(Some("abcdefghijklmno"))), ["abcdefghijklmno0", "abcdefghijklmno1", "abcdefghijklmno2"]);
    assert_eq!(
        names(RunSpec { spec: Some("idle:2,wanderer".to_owned()), ..Default::default() }),
        ["bot_0", "bot_1", "bot_2"]
    );
    let scenario = scratch_file(
        "named.scenario.mjs",
        "export default { namePrefix: 'tester_', bots: [{ archetype: 'idle', count: 2 }] };",
    );
    let spec = |prefix: Option<&str>| RunSpec {
        spec: Some(scenario.to_string_lossy().into_owned()),
        name_prefix: prefix.map(str::to_owned),
        ..Default::default()
    };
    let (own, given) = (names(spec(None)), names(spec(Some("cli_"))));
    let _ = std::fs::remove_file(&scenario);
    assert_eq!(own, ["tester_0", "tester_1"]);
    assert_eq!(given, ["cli_0", "cli_1"]);
}

/// The random walk targets every archetype uses (Player.randomPointNear) are places a player can stand: not inside a
/// tree canopy or a hill, not in water, and on the surface rather than in a cave below it.
#[test]
fn random_points_are_on_the_ground() {
    let host = host();
    let result = eval(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["canopy"], Value::Null, "nowhere to stand inside leaves");
    assert_eq!(result["water"], Value::Null, "not in water");
    assert_eq!(result["hill"]["y"], 70, "the hill's top, not its cave: {}", result["hill"]);
    assert_eq!(result["grass"], 64);
    assert_eq!(result["pickedHill"], json!([1, 70]));
    assert_eq!(result["pickedGrass"], json!([20, 64]));
    assert_eq!(result["fallback"], json!([-10, 64]), "with no ground found, the last point at around's height");
}

/// A fake azalea client for the tick-paced routines (azaleajs:routines): it records the keys, looks and routes, and
/// reads blocks from `world(x, y, z)` (a block name) through the `stateIds` op.
const FAKE_CLIENT: &str = r#"
const { registry } = await import('azaleajs:registry');
function fakeClient(world = () => 'air', extra = {}) {
  const calls = [];
  const direction = { yRot: 0, xRot: 0 };
  const id = (name) => registry().block(name).defaultState;
  return Object.assign({
    calls, physicsNow: { inWater: false, inLava: false, horizontalCollision: false, onGround: true },
    direction: () => ({ ...direction }),
    setDirection(yRot, xRot) { direction.yRot = yRot; direction.xRot = xRot; calls.push(['look', Math.round(yRot), Math.round(xRot)]); },
    physics() { return this.physicsNow; },
    stopMoving() { calls.push(['stop']); },
    walk(to) { calls.push(['walk', to]); },
    sprint(to) { calls.push(['sprint', to]); },
    setJumping(jumping) { calls.push(['jump', jumping]); },
    gameMode: () => 'survival',
    eyePosition() { return null; },
    startGoto(goal) { calls.push(['startGoto', goal.toJson()]); },
    pathfinderState: () => ({ hasGoal: true }),
    stopPathfinding() { calls.push(['stopPathfinding']); },
    async lookAt() {},
    async goto(goal) { calls.push(['goto', goal.toJson()]); return { reached: true }; },
    on() {}, off() {},
    _op(name, args) {
      if (name !== 'stateIds') throw new Error('no op ' + name);
      const out = [];
      for (let y = args.y0; y <= args.y1; y++) for (let z = args.z0; z <= args.z1; z++) for (let x = args.x0; x <= args.x1; x++) out.push(id(world(x, y, z)));
      return out;
    },
  }, extra);
}
"#;

/// The archetypes' load flavour (their loadDefaults): the wanderer on the keys (no routes), idle glancing round, the
/// chatter on its own clock (not at once, no answers, silent with chatterEvery 0), the miner and lumberjack with no cap
/// and findDig's choice, the builder's site (a ring and a pillar, left standing), the follower's leader on its own
/// thread, and the crowd's rally from the process's first bot.
#[test]
fn load_flavour_archetypes() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        &format!(
            "{FAKE_CLIENT}\n{}",
            r#"
        const routines = await import('azaleajs:routines');
        const { Wanderer } = await import('azaleajs:archetypes/wanderer');
        const { Idle } = await import('azaleajs:archetypes/idle');
        const { Chatter } = await import('azaleajs:archetypes/chatter');
        const { Miner } = await import('azaleajs:archetypes/miner');
        const { Lumberjack } = await import('azaleajs:archetypes/lumberjack');
        const { Builder } = await import('azaleajs:archetypes/builder');
        const { Crowd } = await import('azaleajs:archetypes/crowd');
        const { Follower } = await import('azaleajs:archetypes/follower');
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        const fixed = (value) => () => value;
        const make = (Class, options, load, client, extra = {}) =>
          new Class(fakePlayer({ client, ...extra }), fakeRun(options, { load, random: fixed(0.2) }));
        const out = {};

        // The wanderer: random 0.2 draws a heading of -108 held 72 ticks and a stand of 32 ticks after its first tick,
        // sprinting (0.2 < sprintiness 0.22) but for its last 20; at tick 104 the next.
        const wanderClient = fakeClient();
        const wanderer = make(Wanderer, {}, true, wanderClient);
        out.wanderStyle = [wanderer.options.style, make(Wanderer, {}, false, fakeClient()).options.style];
        await routines.wanderTicks(wanderer, 110);
        const keys = wanderClient.calls.filter((c) => ['stop', 'walk', 'sprint'].includes(c[0])).map((c) => c[0]);
        out.wanderKeys = keys.filter((key, index) => index === 0 || keys[index - 1] !== key);
        out.wanderYaw = Math.round(wanderClient.direction().yRot);
        out.wanderRoutes = wanderClient.calls.filter((c) => c[0] === 'goto' || c[0] === 'startGoto').length;
        wanderClient.physicsNow = { ...wanderClient.physicsNow, horizontalCollision: true };
        wanderer.mind.pauseTicks = 0;
        wanderClient.calls.length = 0;
        await routines.wanderTicks(wanderer, 6);
        out.wanderJumps = wanderClient.calls.some((c) => c[0] === 'jump' && c[1] === true);

        // idle: glances round in a load run (one tick in 80), never otherwise.
        const looks = async (load) => {
          const client = fakeClient();
          const idle = make(Idle, {}, load, client);
          await routines.idleTicks(idle, 60, { look: idle.options.lookRound });
          return client.calls.filter((c) => c[0] === 'look').length;
        };
        out.idleLooks = [await looks(true), await looks(false)];

        // The chatter: nothing on its first tick, then on its clock; chatterEvery 0 never; no answer to a mention.
        const chatter = (options, load) => {
          const player = fakePlayer({ client: fakeClient() });
          player.senses.mention = { at: Date.now(), text: 'me?', speaker: 'alex', answered: false };
          return [player, new Chatter(player, fakeRun({ everyMillis: 20, ...options }, { load }))];
        };
        const [talker, loadChatter] = chatter({}, true);
        loadChatter.chatTick();
        out.firstTick = talker.calls.length;
        for (const until = Date.now() + 400; Date.now() < until;) { loadChatter.chatTick(); await sleepFor(5); }
        out.talked = talker.calls.length;
        out.answered = talker.calls.some((c) => c[1] === 'yes?');
        const [mute, muteChatter] = chatter({ chatterEvery: 0, everyMillis: 0 }, true);
        for (const until = Date.now() + 300; Date.now() < until;) { muteChatter.chatTick(); await sleepFor(5); }
        out.mute = mute.calls.length;
        const [plainTalker, plainChatter] = chatter({ everyMillis: 1 }, false);
        await plainChatter.step();
        out.plainAnswers = plainTalker.calls[0];

        // Caps: a load-run miner and lumberjack have none.
        const miner = make(Miner, {}, true, fakeClient());
        await miner.setup();
        miner.broken = 1000;
        const lumberjack = make(Lumberjack, {}, true, fakeClient());
        await lumberjack.setup();
        lumberjack.felled = 1000;
        const plainMiner = make(Miner, {}, false, fakeClient());
        out.caps = { miner: [miner.options.rules, miner.options.maxBlocks, miner.done], lumberjack: [lumberjack.options.rules, lumberjack.options.maxLogs, lumberjack.done], plain: [plainMiner.options.rules, plainMiner.options.maxBlocks] };

        // findDig on a stone floor at 63 (the bot stands at 0,64,0): coal ore at 2,63,0 (too slow by hand), dirt at
        // 0,63,3, an oak log at -2,64,0.
        const world = (x, y, z) => {
          if (x === -2 && y === 64 && z === 0) return 'oak_log';
          if (y > 63) return 'air';
          if (x === 2 && y === 63 && z === 0) return 'coal_ore';
          if (x === 0 && y === 63 && z === 3) return 'dirt';
          return 'stone';
        };
        const digger = make(Miner, {}, true, fakeClient(world), { here: new Vec3(0.5, 64, 0.5) });
        const creativeDigger = make(Miner, {}, true, fakeClient(world, { gameMode: () => 'creative' }), { here: new Vec3(0.5, 64, 0.5) });
        const at = (position) => (position ? [position.x, position.y, position.z] : null);
        out.dig = { any: at(routines.findDig(digger, 4, 'any')), creative: at(routines.findDig(creativeDigger, 4, 'any')),
          log: at(routines.findDig(digger, 12, 'log')), ground: at(routines.findDig(digger, 5, 'ground')) };

        // findPlace: a site at 0,64,0 on that floor, the bot 5 blocks east: the lowest course, nearest the middle, in reach.
        const placer = make(Builder, {}, true, fakeClient(world, { eyePosition: () => new Vec3(5.5, 65.62, 0.5) }), { here: new Vec3(5.5, 64, 0.5) });
        const place = routines.findPlace(placer, new Vec3(0, 64, 0));
        out.place = { target: at(place.target), against: at(place.against), face: place.face };
        const near = make(Builder, {}, true, fakeClient(world, { eyePosition: () => new Vec3(0.5, 65.62, 2.5) }), { here: new Vec3(0.5, 64, 2.5) });
        out.nearPick = at(routines.findPlace(near, new Vec3(0, 64, 0)).target);
        out.builderRules = [placer.options.rules, make(Builder, {}, false, fakeClient()).options.rules];
        let dug = 0;
        placer.player.dig = async () => { dug++; return true; };
        placer.placed = [new Vec3(1, 64, 1)];
        await placer.teardown();
        out.builderLeavesItStanding = dug;

        // The follower's leader: the nearest earlier bot of its thread in play that leads.
        const bot = (name, archetypeId, alive = true) => ({ name, archetypeId, player: { alive } });
        const me = bot('me', 'follower');
        run.bots.push(bot('a', 'wanderer'), bot('b', 'idle'), bot('c', 'miner', false), bot('d', 'follower'), me);
        out.leader = run.threadLeader(me)?.name ?? null;
        const late = bot('late', 'follower');
        for (let index = 0; index < 32; index++) run.bots.push(bot('i' + index, 'afk'));
        run.bots.push(late);
        out.tooFar = run.threadLeader(late);
        const followClient = fakeClient();
        const follower = make(Follower, {}, true, followClient);
        await follower.followTask({ name: 'a', player: { alive: true, position: () => new Vec3(10.5, 64, 0.5) } }, 6);
        out.followRoute = followClient.calls.find((c) => c[0] === 'startGoto')?.[1] ?? null;

        // The crowd's rally: where the process's first bot stood (run.js offers every bot's), not its own position.
        native.kvSet('crowd.rally', JSON.stringify({ x: 100, y: 64, z: -5 }));
        const crowd = make(Crowd, {}, true, fakeClient(), { here: new Vec3(7, 70, 7), sharedSetIfAbsent: (key, value) => JSON.parse(native.kvSetIfAbsent(key, JSON.stringify(value))) });
        await crowd.setup();
        out.rally = crowd.rally;
        return out;
        "#
        ),
    );
    assert_eq!(result["wanderStyle"], json!(["load", null]));
    assert_eq!(
        result["wanderKeys"],
        json!(["sprint", "stop", "sprint", "walk", "sprint", "stop"]),
        "a tick, the stand, a sprint, its last second walked, the next heading, the keys let go: {result}"
    );
    assert_eq!(result["wanderYaw"], -108, "{result}");
    assert_eq!(result["wanderRoutes"], 0, "a load-run wanderer uses no routes");
    assert_eq!(result["wanderJumps"], true, "it jumps what blocks it");
    let looks = result["idleLooks"].as_array().unwrap();
    assert!(looks[0].as_u64().unwrap() > 0 && looks[1] == 0, "{result}");
    assert_eq!(result["firstTick"], 0, "a load-run chatter does not talk on its first tick");
    assert!(result["talked"].as_u64().unwrap() >= 5, "{result}");
    assert_eq!(result["answered"], false, "a load-run chatter answers no mention");
    assert_eq!(result["mute"], 0, "chatterEvery 0 never talks");
    assert_eq!(result["plainAnswers"], json!(["say", "yes?"]), "a plain chatter answers its name first");
    assert_eq!(
        result["caps"],
        json!({ "miner": ["load", 0, false], "lumberjack": ["load", 0, false], "plain": [null, 32] })
    );
    assert_eq!(result["dig"]["any"], json!([0, 63, 3]), "ground before stone, the ore too slow by hand: {result}");
    assert_eq!(result["dig"]["creative"], json!([2, 63, 0]), "in creative the ore comes first: {result}");
    assert_eq!(result["dig"]["log"], json!([-2, 64, 0]));
    assert_eq!(result["dig"]["ground"], json!([0, 63, 3]), "quick ground only: {result}");
    assert_eq!(result["place"], json!({ "target": [2, 64, 0], "against": [2, 63, 0], "face": "up" }), "{result}");
    assert_eq!(
        result["nearPick"],
        json!([0, 64, 0]),
        "the pillar in the middle first when it is in reach (the ring next to it is left open)"
    );
    assert_eq!(result["builderRules"], json!(["load", null]));
    assert_eq!(result["builderLeavesItStanding"], 0);
    assert_eq!(result["leader"], "a", "{result}");
    assert_eq!(result["tooFar"], Value::Null, "only the 32 before it on its thread");
    assert_eq!(result["followRoute"]["range"], 3.0, "within 2.5 blocks (+ 0.5 in the goal's range): {result}");
    assert_eq!(result["followRoute"]["x"], 10.5);
    assert_eq!(result["rally"], json!({ "x": 100, "y": 64, "z": -5 }));
}

/// The drifter, roam, autonomous and squad archetypes: the drifter rolls its mine and eat chances once a tick (not ×20 a
/// step) and roams its whole homeRadius (max(8, r/4) at night); roam's targets are round where the bot stands;
/// autonomous is homed within worldBorder; a squad without an anchor builds within anchorRadius of its first bot.
#[test]
fn drifter_roam_autonomous_and_squad() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        &format!(
            "{FAKE_CLIENT}\n{}",
            r#"
        const { Drifter, hashedHome } = await import('azaleajs:archetypes/drifter');
        const { Roam } = await import('azaleajs:archetypes/roam');
        const { Autonomous } = await import('azaleajs:goap');
        const { SquadMember } = await import('azaleajs:archetypes/squad');
        const out = {};
        const bread = { kind: 'bread', count: 4, food: 5 };
        const surviving = (options, { food = 10, night = false, random = Math.random } = {}) => {
          const client = fakeClient(() => 'stone', {
            time: { dayTime: night ? 18000 : 1000, gameTime: 0 },
            inventory: () => ({ slots: Object.assign(new Array(46).fill(null), { 38: bread }) }),
            selectedHotbarSlot: () => 0,
            setSelectedHotbarSlot(slot) { this.calls.push(['slot', slot]); },
          });
          const op = client._op.bind(client);
          client._op = (name, args) => {
            if (name === 'playerAction') { client.calls.push(['dig', args.action]); return { seq: 1 }; }
            if (name === 'rawUseItem') { client.calls.push(['use']); return { seq: 1 }; }
            return op(name, args);
          };
          const player = fakePlayer({ client, food: () => food, groundNear: () => null });
          return new Drifter(player, fakeRun(options, { random }));
        };
        // One roll a tick: about 5% of 4000 ticks break a block (START and FINISH), about 2% eat when hungry.
        const ticking = surviving({});
        for (let index = 0; index < 4000; index++) ticking.tick();
        out.mines = ticking.client.calls.filter((c) => c[0] === 'dig' && c[1] === 'start').length;
        out.eats = ticking.client.calls.filter((c) => c[0] === 'use').length;
        out.ateFromHotbar = ticking.client.calls.find((c) => c[0] === 'slot')?.[1] ?? null;
        const full = surviving({}, { food: 20 });
        for (let index = 0; index < 4000; index++) full.tick();
        out.fullEats = full.client.calls.filter((c) => c[0] === 'use').length;
        // By day a roll under 0.05 mines, under 0.07 eats; at night mine 0.3x (under 0.015), eat 1.5x (up to 0.045).
        const rolled = (roll, night) => {
          const bot = surviving({}, { night, random: () => roll });
          bot.tick();
          return bot.client.calls.map((c) => c[0]).filter((c) => c === 'dig' || c === 'use')[0] ?? 'roam';
        };
        out.rolls = [rolled(0.04, false), rolled(0.06, false), rolled(0.08, false), rolled(0.02, true), rolled(0.014, true), rolled(0.05, true)];
        // Roam targets: the whole homeRadius (128), max(8, r / 4) at night.
        const spread = async (options, night) => {
          const bot = surviving(options, { night });
          bot.home = new Vec3(0, 64, 0);
          let widest = 0;
          for (let index = 0; index < 60; index++) {
            await bot.step();
            const call = bot.player.calls.filter((c) => c[0] === 'gotoXZ').at(-1);
            widest = Math.max(widest, Math.abs(Math.floor(call[1])), Math.abs(Math.floor(call[2])));
          }
          return widest;
        };
        out.day = await spread({}, false);
        out.night = await spread({ homeRadius: 16 }, true);
        out.nightWide = await spread({ homeRadius: 200 }, true);

        // roam: round where the bot stands now, not its spawn.
        const roamer = new Roam(fakePlayer({ groundNear: () => null, here: new Vec3(1000.5, 64, -999.5) }), fakeRun({ radius: 8 }));
        roamer.home = new Vec3(0, 64, 0);
        await roamer.setup();
        let roamFar = 0;
        for (let index = 0; index < 30; index++) {
          await roamer.step();
          const call = roamer.player.calls.filter((c) => c[0] === 'gotoXZ').at(-1);
          roamFar = Math.max(roamFar, Math.abs(call[1] - 1000.5), Math.abs(call[2] + 999.5));
        }
        out.roamFar = roamFar;

        // autonomous: its home hashed within worldBorder, its wander objectives within homeRadius (128) of it.
        const brain = new Autonomous(fakePlayer({ name: 'Bot_7', client: fakeClient(), groundNear: () => null }), fakeRun({ worldBorder: 300 }));
        brain.home = new Vec3(0, 64, 0);
        await brain.setup();
        brain.domain.sensors = [];
        brain.perceive = () => ({});
        brain.sense();
        const home = hashedHome('Bot_7', 300);
        out.autonomousHome = [brain.home.x - 0.5, brain.home.z - 0.5, home.x, home.z];
        out.objectiveNearHome = Math.abs(brain.intent.objective.x - brain.home.x) <= 129 && Math.abs(brain.intent.objective.z - brain.home.z) <= 129;
        out.autonomousRadius = brain.options.homeRadius;
        brain.client.off('tick', brain.onTick);

        // Squads without an anchor (squadSize 1: every bot its own squad): within anchorRadius (12) of where the first
        // member stood, on the ground there.
        const anchors = (options) => {
          const shared = new Map();
          let members = 0;
          const list = [];
          for (let index = 0; index < 12; index++) {
            const member = new SquadMember(fakePlayer({
              here: new Vec3(5000, 70, 5000),
              // No world loaded: the anchor's ground search falls back to the first member's height.
              blockAt: () => null,
              sharedIncrement: () => ++members,
              sharedSetIfAbsent: (key, value) => { if (!shared.has(key)) shared.set(key, value); return shared.get(key); },
            }), fakeRun({ squadSize: 1, ...options }));
            member.setup();
            list.push(member.anchor);
          }
          return list;
        };
        const near = anchors({});
        out.nearAnchors = near.every((a) => Math.abs(a.x - 5000) <= 12 && Math.abs(a.z - 5000) <= 12 && a.y === 70);
        const wide = anchors({ anchorRadius: 40 });
        out.wideAnchors = [wide.every((a) => Math.abs(a.x - 5000) <= 40 && Math.abs(a.z - 5000) <= 40), wide.some((a) => Math.abs(a.x - 5000) > 12 || Math.abs(a.z - 5000) > 12)];
        return out;
        "#
        ),
    );
    let mines = result["mines"].as_u64().unwrap();
    assert!((140..=260).contains(&mines), "5% of 4000 ticks: {result}");
    let eats = result["eats"].as_u64().unwrap();
    assert!((40..=130).contains(&eats), "2% of 4000 ticks when hungry: {result}");
    assert_eq!(result["ateFromHotbar"], 2, "the hotbar's food (slot 38) selected first: {result}");
    assert_eq!(result["fullEats"], 0, "not when food is 18 or more");
    assert_eq!(result["rolls"], json!(["dig", "use", "roam", "use", "dig", "roam"]), "{result}");
    let (day, night, wide) =
        (result["day"].as_i64().unwrap(), result["night"].as_i64().unwrap(), result["nightWide"].as_i64().unwrap());
    assert!(day > 64 && day <= 128, "the whole home radius, no cap at 32: {result}");
    assert!(night <= 8 && night > 4, "max(8, 16 / 4) at night: {result}");
    assert!(wide > 8 && wide <= 50, "200 / 4 at night: {result}");
    assert!(result["roamFar"].as_f64().unwrap() <= 8.5, "roam's targets are round where it stands: {result}");
    let home = result["autonomousHome"].as_array().unwrap();
    assert_eq!((home[0].clone(), home[1].clone()), (home[2].clone(), home[3].clone()), "{result}");
    assert_eq!(result["objectiveNearHome"], true);
    assert_eq!(result["autonomousRadius"], 128);
    assert_eq!(result["nearAnchors"], true, "{result}");
    assert_eq!(result["wideAnchors"], json!([true, true]), "{result}");
}

/// Fixed targets end when they are done: roam with `target` once there, goap with `target` once its objective is
/// reached, squad with `anchor` once the shelter stands (the bot leaves, its summary says why, and a run whose bots all
/// finished ends), or when `timeoutMillis` runs out; `finish: false` keeps them playing. A squad with goal 'idle'
/// does not end.
#[test]
fn fixed_targets_end_when_done() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(result["roamArrived"], json!(["arrived"]), "{result}");
    assert_eq!(result["timedOut"], json!(["timed out"]));
    assert_eq!(result["stays"], json!([]));
    assert_eq!(result["roams"], json!([]));
    assert!(result["planDelay"].as_f64().unwrap() >= 1990.0, "{result}");
    assert_eq!(result["goapArrived"], json!(["arrived"]), "{result}");
    assert_eq!(result["squadBuilt"], json!(["shelter built"]));
    assert_eq!(result["squadIdle"], json!([]));
    assert_eq!(result["unanchored"], json!([]));
}

/// A server that takes connections and never answers (a join waits out its timeout); when each came in.
fn silent_server() -> (String, std::sync::Arc<parking_lot::Mutex<Vec<std::time::Instant>>>) {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("bind");
    let address = listener.local_addr().unwrap().to_string();
    let accepted = std::sync::Arc::new(parking_lot::Mutex::new(Vec::new()));
    let seen = accepted.clone();
    std::thread::spawn(move || {
        let mut held = Vec::new();
        for stream in listener.incoming().flatten() {
            seen.lock().push(std::time::Instant::now());
            held.push(stream);
        }
    });
    (address, accepted)
}

/// A run against `address` with `settings`; how long it took and its outcome.
fn timed_run(
    address: &str,
    settings: Value,
    spec: azaleajs_js::run::RunSpec,
) -> (Duration, azaleajs_js::run::RunOutcome) {
    let host = host();
    host.shared.connection.write().address = address.to_owned();
    *host.shared.settings.write() = settings;
    let started = std::time::Instant::now();
    let outcome = azaleajs_js::run::run(&host, &spec, |_| {}).expect("run");
    (started.elapsed(), outcome)
}

/// Joins: bot n starts the join gap after bot n - 1 started (1 / --join-rate, else the scenario's, else 100 ms),
/// whatever the joins before it do; with --max-logins only while fewer logins than that are under way. The run plays
/// its duration after the last join started, and ends sooner when nobody is online, joining or rejoining (unless a
/// session rejoin is configured).
#[test]
fn joins_are_paced_and_a_run_ends_when_nobody_is_left() {
    let settings = json!({ "options": {}, "joinTimeoutMillis": 1200 });
    let gaps = |times: &[std::time::Instant]| -> Vec<Duration> {
        times.windows(2).map(|pair| pair[1].duration_since(pair[0])).collect()
    };
    // Three bots whose joins each wait out 1.2 s, at the default 100 ms: they all start while the first one waits.
    let (address, accepted) = silent_server();
    let spec =
        RunSpec { spec: Some("idle:3".to_owned()), duration: Some(Duration::from_secs(60)), ..Default::default() };
    let (took, outcome) = timed_run(&address, settings.clone(), spec);
    let times = accepted.lock().clone();
    assert_eq!(times.len(), 3, "{times:?}");
    for gap in gaps(&times) {
        assert!(
            gap >= Duration::from_millis(80) && gap < Duration::from_millis(600),
            "100 ms apart, the joins not awaited: {gap:?}"
        );
    }
    // Nobody got in: it ends once the joins gave up, well before its 60 s.
    assert!(took < Duration::from_secs(8), "a run ends when nobody is online: {took:?}");
    assert!(!outcome.passed);

    // --join-rate 2: 500 ms apart.
    let (address, accepted) = silent_server();
    let spec = RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(3),
        join_rate: Some(2.0),
        duration: Some(Duration::from_secs(60)),
        ..Default::default()
    };
    timed_run(&address, settings.clone(), spec);
    let times = accepted.lock().clone();
    assert_eq!(times.len(), 3, "{times:?}");
    for gap in gaps(&times) {
        assert!(gap >= Duration::from_millis(480) && gap < Duration::from_millis(1100), "--join-rate 2: {gap:?}");
    }

    // --max-logins 1: the next login waits for the one under way (its 1.2 s join timeout here), whatever the rate.
    let (address, accepted) = silent_server();
    let spec = RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(3),
        join_rate: Some(20.0),
        duration: Some(Duration::from_secs(60)),
        max_logins: Some(1),
        ..Default::default()
    };
    timed_run(&address, settings, spec);
    let times = accepted.lock().clone();
    assert_eq!(times.len(), 3, "{times:?}");
    for gap in gaps(&times) {
        assert!(gap >= Duration::from_millis(1150), "one login at a time: {gap:?}");
    }

    // With a session rejoin configured nobody online does not end the run: three bots 250 ms apart, then 1.5 s.
    let settings =
        json!({ "options": {}, "joinTimeoutMillis": 1200, "session": { "seconds": 0, "rejoinSeconds": 0.3 } });
    let spec = RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(3),
        join_rate: Some(4.0),
        duration: Some(Duration::from_millis(1500)),
        ..Default::default()
    };
    let (took, _) = timed_run("127.0.0.1:1", settings, spec);
    assert!(took >= Duration::from_millis(1950), "the duration after the last join started: {took:?}");
    assert!(took < Duration::from_millis(4500), "{took:?}");
}

/// A ramp: the bots join in steps on the clock (2 more every 1.5 s), the join gap pacing the logins within a step; the
/// report has the ramp and a curve sample per interval, each with its step.
#[test]
fn a_ramp_joins_in_steps_on_the_clock() {
    let settings = json!({ "options": {}, "joinTimeoutMillis": 1200 });
    let (address, accepted) = silent_server();
    let spec = RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(5),
        join_rate: Some(20.0),
        ramp: Some(azaleajs_js::ramp::Ramp { bots: 2, every: Duration::from_millis(1500) }),
        curve_every: Duration::from_millis(500),
        ..Default::default()
    };
    let (took, outcome) = timed_run(&address, settings, spec);
    let times = accepted.lock().clone();
    assert_eq!(times.len(), 5, "{times:?}");
    let at: Vec<f64> = times.iter().map(|time| time.duration_since(times[0]).as_secs_f64()).collect();
    assert!(at[1] >= 0.02 && at[1] < 0.6, "a join gap (50 ms) within the first step: {at:?}");
    assert!(at[2] >= 1.45 && at[2] < 2.0, "the second step at 1.5 s: {at:?}");
    assert!(at[3] - at[2] >= 0.02 && at[3] - at[2] < 0.6, "{at:?}");
    assert!(at[4] >= 2.95 && at[4] < 3.6, "the third (short) step at 3 s: {at:?}");
    assert!(took < Duration::from_secs(10), "nobody got in: it ends once the joins gave up: {took:?}");
    let ramp = &outcome.report["ramp"];
    assert_eq!(
        (ramp["bots"].as_u64(), ramp["steps"].as_u64(), ramp["stepsStarted"].as_u64()),
        (Some(2), Some(3), Some(3))
    );
    assert_eq!(ramp["holdSeconds"], 1.5, "one step when nothing says: {ramp}");
    let curve = outcome.report["curve"].as_array().expect("a curve");
    assert!(curve.len() >= 6, "a sample every 500 ms: {curve:?}");
    assert_eq!(curve.len(), outcome.curve.len());
    let steps: Vec<u64> = curve.iter().map(|sample| sample["step"].as_u64().unwrap()).collect();
    assert!(steps.windows(2).all(|pair| pair[0] <= pair[1]) && steps.contains(&2), "{steps:?}");
    assert_eq!(steps.last(), Some(&3), "{steps:?}");
    let targets: Vec<u64> = curve.iter().map(|sample| sample["target"].as_u64().unwrap()).collect();
    assert_eq!(targets.last(), Some(&5), "{targets:?}");
}

/// A scenario's `ramp` ('BOTS:EVERY' or { bots, every, hold }) plans like --ramp, which wins over it; with a ramp the
/// duration is the run's limit (none unless given); --hold without any ramp is an error.
#[test]
fn a_scenario_ramp_plans_like_the_flag() {
    let host = host();
    *host.shared.settings.write() = json!({ "options": {} });
    let plan_of = |spec: RunSpec| azaleajs_js::run::plan(&host, &spec);
    let file = scratch_file(
        "ramp.scenario.mjs",
        "export default { ramp: { bots: 2, every: '1500ms', hold: '1s' }, bots: [{ archetype: 'idle', count: 4 }] };",
    );
    let scenario = RunSpec { spec: Some(file.to_string_lossy().into_owned()), ..Default::default() };
    let plan = plan_of(scenario.clone()).expect("plan");
    assert_eq!(plan["ramp"], json!({ "bots": 2, "everyMillis": 1500, "holdMillis": 1000 }));
    assert!(plan["durationMillis"].is_null(), "no limit: {plan}");
    let flag = RunSpec {
        ramp: Some(azaleajs_js::ramp::Ramp { bots: 3, every: Duration::from_secs(20) }),
        duration: Some(Duration::from_secs(600)),
        ..scenario
    };
    let plan = plan_of(flag).expect("plan");
    assert_eq!(
        plan["ramp"],
        json!({ "bots": 3, "everyMillis": 20000, "holdMillis": 1000 }),
        "the scenario's hold stays"
    );
    assert_eq!(plan["durationMillis"], 600_000);
    let short =
        scratch_file("short-ramp.scenario.mjs", "export default { ramp: '5:2m', bots: [{ archetype: 'idle' }] };");
    let plan = plan_of(RunSpec { spec: Some(short.to_string_lossy().into_owned()), ..Default::default() }).unwrap();
    assert_eq!(plan["ramp"], json!({ "bots": 5, "everyMillis": 120_000, "holdMillis": 120_000 }));
    let crowd = RunSpec { spec: Some("idle:2".to_owned()), ..Default::default() };
    assert!(plan_of(crowd.clone()).unwrap()["ramp"].is_null());
    assert_eq!(plan_of(crowd.clone()).unwrap()["durationMillis"], 60_000);
    let error = plan_of(RunSpec { hold: Some(Duration::from_secs(5)), ..crowd }).unwrap_err();
    assert!(format!("{error:#}").contains("a hold needs a ramp"), "{error:#}");
}

/// With a session rejoin configured (--rejoin) a first join that fails is tried again after the jittered rejoin delay
/// until the run ends, and only a bot that never got in fails the run; without it the failure is a join-failed at once.
#[test]
fn a_failed_first_join_is_retried_with_rejoin() {
    let settings =
        json!({ "options": {}, "joinTimeoutMillis": 2000, "session": { "seconds": 0, "rejoinSeconds": 0.3 } });
    let spec = RunSpec {
        mix: Some("idle:1".to_owned()),
        count: Some(1),
        join_rate: Some(20.0),
        duration: Some(Duration::from_millis(3000)),
        ..Default::default()
    };
    let (_, outcome) = timed_run("127.0.0.1:1", settings, spec);
    let retries = outcome.report["counters"]["join-retries"].as_f64().unwrap_or(0.0);
    assert!(retries >= 2.0, "tried again 0.15-0.45 s after each failure: {}", outcome.report);
    let failed = &outcome.report["problems"]["join-failed"];
    assert_eq!(failed["count"], 1, "one join-failed, at the end, for the bot that never got in: {}", outcome.report);
    assert!(failed["examples"][0]["detail"].as_str().unwrap().contains("never joined"), "{}", outcome.report);

    // Without a rejoin there is no retry: the failure is a join-failed at once.
    let settings = json!({ "options": {}, "joinTimeoutMillis": 2000 });
    let crowd =
        RunSpec { spec: Some("idle:1".to_owned()), duration: Some(Duration::from_secs(2)), ..Default::default() };
    let (_, outcome) = timed_run("127.0.0.1:1", settings, crowd);
    assert!(outcome.report["counters"]["join-retries"].is_null(), "{}", outcome.report);
    assert!(
        !outcome.report["problems"]["join-failed"]["examples"][0]["detail"].as_str().unwrap().contains("never joined"),
        "{}",
        outcome.report
    );
}

/// A server that takes each connection and hangs up at once (a join fails "could not join"); when each came in.
fn closing_server() -> (String, std::sync::Arc<parking_lot::Mutex<Vec<std::time::Instant>>>) {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("bind");
    let address = listener.local_addr().unwrap().to_string();
    let accepted = std::sync::Arc::new(parking_lot::Mutex::new(Vec::new()));
    let seen = accepted.clone();
    std::thread::spawn(move || {
        for stream in listener.incoming().flatten() {
            seen.lock().push(std::time::Instant::now());
            drop(stream);
        }
    });
    (address, accepted)
}

/// A dropped bot with a session rejoin comes back after the rejoin delay × (0.5..1.5) (the bot's own random draw), with
/// no wait beyond it; a session rejoin that fails is tried again after the rejoin delay itself. An archetype's own
/// rejoin (`context.rejoin()`) waits a second after the quit.
#[test]
fn a_session_rejoin_comes_when_due_and_an_archetype_rejoin_a_second_after() {
    let host = host();
    let (address, accepted) = closing_server();
    host.shared.connection.write().address = address;
    *host.shared.settings.write() =
        json!({ "options": {}, "joinTimeoutMillis": 2000, "session": { "seconds": 0, "rejoinSeconds": 0.6 } });
    eval(&host, "await import('azaleajs:run'); return null;");
    let dropped = std::time::Instant::now();
    eval_with_fakes(
        &host,
        r#"
        const run = await import('azaleajs:run');
        const { native } = await import('azaleajs:runtime');
        // random() 0: the least of the jitter, half the rejoin delay (0.3 s).
        const bot = { name: 'bot_0', planName: 'rejoin', archetypeId: 'idle', archetype: null, player: null,
          joined: true, loop: null, rejoining: false, sessionEnding: false, finished: null, random: () => 0 };
        run.bots.push(bot);
        const player = fakePlayer({ name: 'bot_0', quit() {} });
        bot.player = player;
        run.onEnded(bot, player, 'disconnected: gone');
        await sleepFor(1400);
        native.setStopping(true);
        await sleepFor(300);
        return null;
        "#,
    );
    let times = accepted.lock().clone();
    assert!(times.len() >= 2, "the rejoin connected, failed and came back: {times:?}");
    let first = times[0].duration_since(dropped);
    assert!(
        first >= Duration::from_millis(290) && first < Duration::from_millis(800),
        "half the delay and no more: {first:?}"
    );
    let again = times[1].duration_since(times[0]);
    assert!(
        again >= Duration::from_millis(590) && again < Duration::from_millis(1100),
        "a failed rejoin waits the delay itself: {again:?}"
    );

    // An archetype's own rejoin: quit, a second, then join again.
    let host = self::host();
    let (address, accepted) = closing_server();
    host.shared.connection.write().address = address;
    *host.shared.settings.write() = json!({ "options": {}, "joinTimeoutMillis": 2000 });
    eval(&host, "await import('azaleajs:run'); return null;");
    let asked = std::time::Instant::now();
    eval_with_fakes(
        &host,
        r#"
        const { BotContext } = await import('azaleajs:run');
        const bot = { name: 'bot_1', planName: 'hop', archetypeId: 'hopper', archetype: null, player: null,
          joined: true, loop: null, rejoining: false, sessionEnding: false, finished: null, random: Math.random };
        bot.player = fakePlayer({ name: 'bot_1', quit() {} });
        const context = new BotContext(bot, {}, false);
        await context.rejoin().catch(() => null);
        return null;
        "#,
    );
    let times = accepted.lock().clone();
    assert!(!times.is_empty(), "the rejoin connected");
    let first = times[0].duration_since(asked);
    assert!(first >= Duration::from_millis(990), "an archetype's rejoin waits a second after the quit: {first:?}");
}

/// Idle with `keepaliveMillis` only stands: every period, at a fixed rate, a move with no keys held, none in the first
/// half second after spawning. It never glances round nor swims (it never holds jump); without the option idle swims up
/// in water.
#[test]
fn idle_keepalive_moves_on_its_period() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        &format!(
            "{FAKE_CLIENT}\n{}",
            r#"
        const { Idle } = await import('azaleajs:archetypes/idle');
        const moves = async (options, seconds) => {
          const client = fakeClient();
          client.physicsNow = { ...client.physicsNow, inWater: true };
          const idle = new Idle(fakePlayer({ client }), fakeRun(options));
          await idle.setup();
          const started = Date.now();
          for (let step = 0; step < seconds; step++) {
            await idle.step();
          }
          return {
            keepalives: idle.run.counters['idle.keepalive'] ?? 0,
            millis: Date.now() - started,
            jumped: client.calls.some((c) => c[0] === 'jump' && c[1] === true),
            looked: client.calls.some((c) => c[0] === 'look'),
          };
        };
        return { fast: await moves({ keepaliveMillis: 200 }, 2), slow: await moves({ keepaliveMillis: 1000 }, 2), standing: await moves({}, 1) };
        "#
        ),
    );
    // A move on every period that falls after the first half second, over the time the steps really took (a busy
    // machine stretches them): give or take one for a period that falls on either edge.
    let moves_in = |run: &serde_json::Value, period: u64| {
        let expected = run["millis"].as_u64().unwrap() / period - 499 / period;
        (expected.saturating_sub(1)..=expected + 1).contains(&run["keepalives"].as_u64().unwrap())
    };
    let fast = &result["fast"];
    // 200 ms: the periods at 200 and 400 ms fall in the half second after spawning; 600 ms on, one every 200 ms.
    assert!(moves_in(fast, 200), "a move every 200 ms after the first half second: {result}");
    assert!(fast["keepalives"].as_u64().unwrap() >= 7, "{result}");
    let slow = &result["slow"];
    assert!(moves_in(slow, 1000), "a move a second: {result}");
    assert!(slow["millis"].as_u64().unwrap() >= 1950, "{result}");
    for run in [fast, slow] {
        assert_eq!(run["jumped"], false, "a keepalive idle never jumps, in water too: {result}");
        assert_eq!(run["looked"], false, "nor glances round: {result}");
    }
    let standing = &result["standing"];
    assert_eq!(standing["keepalives"], 0, "{result}");
    assert_eq!(standing["jumped"], true, "without keepaliveMillis it swims up: {result}");
    assert_eq!(standing["looked"], false, "and glances round only with lookRound: {result}");
}

/// The AFK players: the idler stands where it spawned, looks round every lookEveryMillis give or take half, and stands
/// about only when nothing hurts or threatens it; afk stands 200-1199 ticks at a time, each stand beginning with a look
/// within 60 degrees aside and 20 up or down (turned to as a mouse turns) and a jump one time in three, with no glances
/// otherwise, and swims up in water.
#[test]
fn idler_and_afk_players() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        &format!(
            "{FAKE_CLIENT}\n{}",
            r#"
        const { Idler } = await import('azaleajs:archetypes/idler');
        const { Afk } = await import('azaleajs:archetypes/afk');
        const out = {};

        // The idler: a look, then a wait of lookEveryMillis x 0.5-1.5.
        const looks = [];
        const idlerPlayer = fakePlayer({ async lookAround() { looks.push(Date.now()); } });
        const idler = new Idler(idlerPlayer, fakeRun({ lookEveryMillis: 200 }));
        for (let step = 0; step < 4; step++) {
          await idler.step();
        }
        out.idlerLooks = looks.length;
        out.idlerGaps = looks.slice(1).map((at, index) => at - looks[index]);
        out.idlerCounted = idler.run.counters['idler.look'];
        out.idlerUtility = [
          idler.utility({ hurtRecently: false, threat: null }) > 0,
          idler.utility({ hurtRecently: true, threat: null }),
          idler.utility({ hurtRecently: false, threat: {} }),
        ];

        // afk, in water: random() 0.2 is a stand of 400 ticks, a look to -36 yaw, -12 pitch, and a jump.
        const client = fakeClient();
        client.physicsNow = { ...client.physicsNow, inWater: true };
        const jumps = [];
        const run = fakeRun({}, { random: () => 0.2 });
        const afk = new Afk(fakePlayer({ client, async jump() { jumps.push('jump'); } }), run);
        setTimeout(() => { run.stopping = true; }, 1200);
        const started = Date.now();
        await afk.step();
        out.afkMillis = Date.now() - started;
        out.afkLooks = client.calls.filter((c) => c[0] === 'look').map((c) => [c[1], c[2]]);
        out.afkJumps = jumps.length;
        out.afkSwims = client.calls.some((c) => c[0] === 'jump' && c[1] === true);
        out.afkCounters = Object.keys(run.counters).sort();
        return out;
        "#
        ),
    );
    assert_eq!(result["idlerLooks"], 4, "{result}");
    for gap in result["idlerGaps"].as_array().unwrap() {
        let gap = gap.as_f64().unwrap();
        assert!(
            (95.0..=600.0).contains(&gap),
            "a look every 200 ms, give or take half (the step's floor below, a loaded CI runner's late timers above): {result}"
        );
    }
    assert_eq!(result["idlerCounted"], 4);
    assert_eq!(result["idlerUtility"], json!([true, 0, 0]), "nobody stands still while hurt or threatened: {result}");

    // The look is turned to over ticks, at most the bot's turn speed (8 + 0.2 x 14 = 10.8 degrees) a tick.
    let looks: Vec<(i64, i64)> = result["afkLooks"]
        .as_array()
        .unwrap()
        .iter()
        .map(|look| (look[0].as_i64().unwrap(), look[1].as_i64().unwrap()))
        .collect();
    assert_eq!(looks.first(), Some(&(-11, -11)), "the first tick turns 10.8 degrees: {result}");
    assert_eq!(looks.last(), Some(&(-36, -12)), "and it gets there: {result}");
    assert!(looks.len() >= 4, "{result}");
    assert_eq!(result["afkJumps"], 1, "a jump one time in three (0.2 < 1/3): {result}");
    assert_eq!(result["afkSwims"], true, "it swims up in water: {result}");
    assert!(result["afkMillis"].as_u64().unwrap() >= 1100, "it stands (its 400 ticks, until the run stops): {result}");
    assert_eq!(result["afkCounters"], json!(["afk.jump", "afk.look", "afk.swam"]), "{result}");
}

/// azaleajs:mix: an archetype made of weighted parts on one player. Each part is set up with its options
/// over its defaults (the run's last); each step hands over to a part chosen by weight; the Mix's actions and errors
/// are its parts'; a rejoin's new player, chat lines, deaths and the teardown reach every part.
#[test]
fn mix_runs_weighted_parts() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(
        result["setups"],
        json!([["setup", "talker", "a", 1, true, 7], ["setup", "walker", "b", 2, true, 7]]),
        "each part: its defaults, the part's options, the run's; the Mix's home: {result}"
    );
    assert_eq!(
        result["steps"],
        json!(["talker", "walker", "talker", "talker", "talker", "walker", "talker", "talker"]),
        "a roll under 3/4 is the talker: {result}"
    );
    assert_eq!(result["actions"], 8);
    assert_eq!(result["errors"], 1, "the parts' errors: {result}");
    assert_eq!(
        result["after"],
        json!([
            ["message", "talker", "hi"],
            ["message", "walker", "hi"],
            ["death", "talker"],
            ["death", "walker"],
            ["teardown", "talker", "again"],
            ["teardown", "walker", "again"],
        ]),
        "{result}"
    );
}

/// An unknown brain profile is refused before the first bot joins (the plan checks every bot's options) instead of
/// falling back to the default profile.
#[test]
fn an_unknown_brain_profile_is_refused() {
    let host = host();
    eval(&host, "await import('azaleajs:run'); return null;");
    let plan = |options: Value| {
        *host.shared.settings.write() = json!({ "options": options });
        host.call(0, "__azaleajs_plan", json!({ "mix": "autonomous:1", "count": 2 }), Duration::from_secs(60))
    };
    let error = plan(json!({ "profile": "berserker" })).expect_err("an unknown profile");
    assert!(
        error.to_string().contains("unknown brain profile 'berserker'; registered: default, forager, skirmisher"),
        "{error}"
    );
    let error = plan(json!({ "profiles": ["forager", "nope"] })).expect_err("an unknown profile among several");
    assert!(error.to_string().contains("unknown brain profile 'nope'"), "{error}");
    assert!(plan(json!({ "profiles": ["forager", "skirmisher"] })).is_ok());
    assert!(plan(json!({})).is_ok());
    // A brain made without a run (a script's own) refuses it in setup.
    let result = eval_with_fakes(
        &host,
        r#"
        const { GoapBrain } = await import('azaleajs:goap');
        const brain = new GoapBrain(fakePlayer({ client: { on() {}, off() {} } }), fakeRun({ profile: 'berserker' }));
        try { await brain.setup(); return null; } catch (error) { return error.message; }
        "#,
    );
    assert!(result.as_str().unwrap().starts_with("unknown brain profile 'berserker'"), "{result}");
}

/// azaleajs:bots exports Run and Report. A Run joins its scenario's bots one after another, plays and reports; a Report
/// has toJson(allow), failures, summary, write, startedAt, finishedAt, counters, timings, problems and bots. A named
/// Report is its own, and a Run's report is its own too; what a Run's bots do also reaches the process's report (the
/// command line's), a script's own Report does not.
#[test]
fn run_and_report_are_exported() {
    let host = host();
    // Nothing listens on port 1: the Run's bot cannot join.
    host.shared.connection.write().address = "127.0.0.1:1".to_owned();
    *host.shared.settings.write() = json!({ "options": {}, "joinTimeoutMillis": 3000 });
    let file = scratch_file("report.json", "{}");
    let code = r#"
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
    "#
    .replace("FILE", &serde_json::to_string(&file.to_string_lossy()).unwrap());
    let result = eval(&host, &code);
    let _ = std::fs::remove_file(&file);
    assert_eq!(result["same"], true, "{result}");
    assert_eq!(result["passed"], false, "a bot that cannot join fails the run: {result}");
    assert!(result["seconds"].as_f64().unwrap() < 2.5, "nobody online: it ends at once: {result}");
    assert_eq!(result["names"], json!(["bot_0"]));
    // The script's Report has nothing of the Run's; the Run's report has its bot and its failed join.
    assert_eq!(result["ownBots"], 0, "{result}");
    assert_eq!(result["runBots"], json!([["wanderer", false, "never joined"]]));
    assert_eq!(result["runScenario"], "script-run");
    assert_eq!(result["runProblems"], json!(["join-failed"]));
    assert_eq!(result["runFinished"], true);
    assert_eq!(result["allowedPasses"], true);
    assert_eq!(result["strictFails"], false);
    assert_eq!(result["failures"], json!(["silent-command"]));
    assert_eq!(result["counters"], 2);
    assert_eq!(result["otherApples"], 5, "two named Reports count apart: {result}");
    // The timings keep running totals; toJson and summary give the average.
    assert_eq!(result["timings"], json!({ "count": 2, "total": 100, "max": 60, "min": 40 }));
    assert_eq!(result["problems"], json!(["silent-command"]));
    let summary = result["summary"].as_str().unwrap();
    assert!(summary.starts_with("scenario script: PASSED after "), "{summary}");
    assert!(summary.contains("    silent-command x1 (allowed)"), "{summary}");
    assert!(summary.contains("    walk                             50 / 40 / 60  (2)"), "{summary}");
    assert_eq!(result["written"], 2);
    assert_eq!(result["writtenScenario"], "script");
    assert_eq!(result["times"], true);
    // The command line's report: the Run's join-failed and bot, none of the script's own Report.
    assert_eq!(result["process"], json!({ "apples": 0, "problems": ["join-failed"], "bots": 1 }), "{result}");
}

/// A server that reads each connection's handshake and hangs up; the hosts the handshakes carried.
fn handshake_server() -> (String, std::sync::Arc<parking_lot::Mutex<Vec<String>>>) {
    use std::io::Read;
    fn varint(stream: &mut impl Read) -> Option<u32> {
        let mut value = 0u32;
        for shift in 0..5 {
            let mut byte = [0u8];
            stream.read_exact(&mut byte).ok()?;
            value |= ((byte[0] & 0x7f) as u32) << (7 * shift);
            if byte[0] & 0x80 == 0 {
                return Some(value);
            }
        }
        None
    }
    let listener = std::net::TcpListener::bind("127.0.0.1:0").expect("bind");
    let address = listener.local_addr().unwrap().to_string();
    let hosts = std::sync::Arc::new(parking_lot::Mutex::new(Vec::new()));
    let seen = hosts.clone();
    std::thread::spawn(move || {
        for mut stream in listener.incoming().flatten() {
            let Some(length) = varint(&mut stream) else { continue };
            let mut packet = vec![0u8; length as usize];
            if stream.read_exact(&mut packet).is_err() {
                continue;
            }
            let mut body = &packet[..];
            let _id = varint(&mut body);
            let _protocol = varint(&mut body);
            let Some(host_length) = varint(&mut body) else { continue };
            seen.lock().push(String::from_utf8_lossy(&body[..host_length as usize]).into_owned());
        }
    });
    (address, hosts)
}

/// A Run goes to its settings' `server` (else its scenario's, else the command line's).
#[test]
fn run_honours_its_settings() {
    let host = host();
    let (address, hosts) = handshake_server();
    // The command line points elsewhere.
    host.shared.connection.write().address = "127.0.0.1:1".to_owned();
    *host.shared.settings.write() = json!({ "options": {}, "joinTimeoutMillis": 3000 });
    let code = r#"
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
    "#
    .replace("SERVER", &address);
    let result = eval(&host, &code);
    let hosts = hosts.lock().clone();
    assert_eq!(hosts.len(), 2, "each Run's bot went to its server: {hosts:?} {result}");

    assert_eq!(hosts, ["127.0.0.1", "127.0.0.1"], "the handshake carries the server's host");
    let port: u64 = address.rsplit(':').next().unwrap().parse().unwrap();
    for run in ["edge", "plain"] {
        assert_eq!(result[run]["name"], "xx0", "{result}");
        assert_eq!(result[run]["options"], json!({ "host": "127.0.0.1", "port": port }), "{result}");
    }
}

/// A bot's context has `shared`, the run it plays in. A Run's archetypes see the Run itself (its report, stop flag, bot
/// names); a run of the command line gives every bot of a runtime one object for the run (what one bot keeps on it the
/// others see), with the run's name, report, where it goes and its checks, and a new one for the next run.
#[test]
fn bot_context_shared_is_the_run() {
    let host = host();
    host.shared.connection.write().address = "127.0.0.1:25599".to_owned();
    *host.shared.settings.write() = json!({ "options": {}, "joinTimeoutMillis": 3000 });
    let result = eval_with_fakes(
        &host,
        r#"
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
        "#,
    );
    assert_eq!(
        result["process"],
        json!({
            "same": true, "note": "kept", "name": "shared-plan", "reportIsShared": true, "scenario": "shared-plan",
            "host": "127.0.0.1", "port": 25599,
            "durationMillis": 5000, "joinEveryMillis": 100, "botNames": ["bot_a", "bot_b"], "stopping": false,
            "checked": true, "methods": true, "nextRun": true,
        }),
        "{result}"
    );
    assert_eq!(result["run"], json!({ "shared": true, "report": true, "names": true }), "{result}");
}

/// Outside a load run every archetype runs with its `static defaults` exactly, and the behaviour behind them: the miner
/// digs the nearest block it wants and does not tunnel, the builder out of blocks waits instead of gathering, the
/// wanderer gives a route up instead of walking a leg on the keys. The load flavour comes with a load run (loadDefaults)
/// or an option.
#[test]
fn archetype_defaults_and_plain_behaviour() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        r#"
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
        // Each archetype's `static defaults` (brawler, casual, scout, socialite and survivor are Brains with none of their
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
        "#,
    );
    assert_eq!(result["differ"], json!({}), "the defaults, exactly: {result}");
    assert_eq!(result["minerSearch"], json!(["gotoXZ"]), "nothing to mine: a walk, no tunnel: {result}");
    assert_eq!(result["minerCounters"], json!(["miner.nothing-to-mine", "miner.search"]), "{result}");
    assert_eq!(
        result["minerApproach"],
        json!([["goto", 9, 63, 0, 2, 15000]]),
        "an ordinary route to the block: {result}"
    );
    assert_eq!(result["builder"], json!({ "calls": [], "counters": ["builder.no-blocks"] }), "{result}");
    assert_eq!(result["loadBuilder"], json!(["load", "cobblestone", true]));
    assert_eq!(result["wanderer"], json!(["gotoXZ"]), "the wanderer gives a route up: {result}");
    assert_eq!(result["wandererMixed"], json!(["gotoXZ", "walkStraight"]), "{result}");
}

/// A load-run fighter keeps an eye out while it roams: once a second, on the tick its join index gives, a monster within
/// 16 blocks ends the roam and it fights; one 20 blocks off does not, and a fight it is in (an animal) is not dropped
/// for a monster until the fight's 30 s are up. And aim() turns in whole mouse counts (0.15 degrees): half a count off
/// is there, more is a count's turn.
#[test]
fn load_fighter_watches_for_monsters_and_aims_in_mouse_counts() {
    let host = host();
    let result = eval_with_fakes(
        &host,
        &format!(
            "{FAKE_CLIENT}\n{}",
            r#"
        const { Fighter } = await import('azaleajs:archetypes/fighter');
        const routines = await import('azaleajs:routines');
        const zombie = fakeEntity(null, 10, 0, { kind: 'zombie', category: 'hostile' });
        const cow = fakeEntity(null, 6, 0, { kind: 'cow', category: 'animal' });
        // A roam that lasts until the bot is stopped (or 3 s); a monster that shows up `distance` blocks off at 300 ms.
        const roaming = (distance) => {
          const started = Date.now();
          let release = null;
          const player = fakePlayer({
            nearestHostile: (radius) => (Date.now() - started >= 300 && distance <= radius ? zombie : null),
            nearestEntity: () => null,
            stop() { this.calls.push(['stop']); release?.(); },
            gotoXZ() { return new Promise((resolve) => { release = () => resolve('stopped'); setTimeout(() => resolve('arrived'), 3000); }); },
          });
          return player;
        };
        const watch = async (distance) => {
          const player = roaming(distance);
          const fighter = new Fighter(player, fakeRun({}, { load: true, botInfo: () => ({ archetype: 'fighter', index: 3 }), random: () => 0.9 }));
          const started = Date.now();
          await fighter.roam();
          return { millis: Date.now() - started, seen: fighter.run.counters['fighter.monster-seen'] ?? 0, next: fighter.chooseTarget({ attacker: null })?.kind ?? null };
        };
        const near = await watch(12);
        const far = await watch(20);

        // In a fight with a cow, a zombie that comes within 24 waits for the fight to end.
        let monster = null;
        const fightPlayer = fakePlayer({ nearestHostile: () => monster, nearestEntity: () => cow });
        const fighter = new Fighter(fightPlayer, fakeRun({}, { load: true, random: () => 0.1 }));
        const first = fighter.chooseTarget({ attacker: null })?.kind;
        monster = zombie;
        const during = fighter.chooseTarget({ attacker: null })?.kind;
        fighter.fight.until = Date.now() - 1;
        const after = fighter.chooseTarget({ attacker: null })?.kind;

        // aim: 0.07 degrees off is under half a count (there); 0.1 is a count's turn.
        const aimer = new Fighter(fakePlayer({ client: fakeClient() }), fakeRun({}, { load: true, random: () => 0.2 }));
        const there = routines.aim(aimer, 0.07, 0);
        const lookedAfterThere = aimer.client.calls.filter((c) => c[0] === 'look').length;
        const notYet = routines.aim(aimer, 0.1, 0);
        const lookedAfterCount = aimer.client.calls.filter((c) => c[0] === 'look').length;
        return { near, far, fight: [first, during, after], there, lookedAfterThere, notYet, lookedAfterCount, perCount: routines.DEGREES_PER_COUNT };
        "#
        ),
    );
    let near = &result["near"];
    assert_eq!(near["seen"], 1, "a monster within 16 is seen: {result}");
    assert!(
        near["millis"].as_u64().unwrap() < 1600,
        "within the second after it came (first look at 150 ms, then every 1 s): {result}"
    );
    assert_eq!(near["next"], "zombie", "and fought next: {result}");
    let far = &result["far"];
    assert_eq!(far["seen"], 0, "20 blocks off is not near: {result}");
    assert!(far["millis"].as_u64().unwrap() >= 2900, "the roam goes on: {result}");
    assert_eq!(result["fight"], json!(["cow", "cow", "zombie"]), "{result}");
    assert_eq!(result["there"], true);
    assert_eq!(result["lookedAfterThere"], 0);
    assert_eq!(result["notYet"], false, "0.1 degrees is a whole count away: {result}");
    assert_eq!(result["lookedAfterCount"], 1);
    assert_eq!(result["perCount"], 0.15);
}

/// A scenario's `after(report, bots)` gets the run's live bot records and its report: a bot of the runtime is its record
/// (archetype instance, player, joined; actions read through), a bot of another runtime its summary with archetypeId,
/// and the report is the run's shared one.
#[test]
fn after_gets_the_live_bot_records() {
    let host = host();
    let folder = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../run/test-after");
    std::fs::create_dir_all(&folder).unwrap();
    let file = folder.join("after.scenario.mjs");
    std::fs::write(
        &file,
        r#"export default {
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
        };"#,
    )
    .unwrap();
    eval(
        &host,
        r#"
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
        "#,
    );
    let summaries = json!([
        { "name": "here_0", "archetype": "idle", "joined": true, "actions": 3, "errors": 0, "ended": "online" },
        { "name": "there_1", "archetype": "wanderer", "joined": true, "actions": 5, "errors": 0, "ended": "online" },
    ]);
    let plan = json!({ "name": "after", "kind": "scenario", "file": file.to_string_lossy() });
    host.call(0, "__azaleajs_after", json!({ "plan": plan, "bots": summaries }), Duration::from_secs(60))
        .expect("after");
    let saw = eval(&host, "return { saw: globalThis.afterSaw, kinds: globalThis.kinds };");
    assert_eq!(
        saw["saw"],
        json!([
            { "name": "here_0", "archetypeId": "idle", "instance": true, "text": "idle", "actions": 3, "joined": true, "live": true },
            { "name": "there_1", "archetypeId": "wanderer", "instance": false, "text": "wanderer", "actions": 5, "joined": true, "live": false },
        ])
    );
    assert_eq!(saw["kinds"], "idle,wanderer");
    assert_eq!(host.shared.report.lock().to_json(&[])["counters"]["after-ran"], 1);
    std::fs::remove_dir_all(&folder).unwrap();
}

#[test]
fn tab_sorts_listed_profiles_by_order_mode_team_then_account_name() {
    let result = eval(
        &host(),
        r#"
        const { Hud } = await import('azaleajs:hud');
        const { EventEmitter } = await import('azaleajs:events');
        const c = new EventEmitter(), hud = new Hud();
        const names = ['Alex', 'Zed', 'ada', 'Ghost', 'Cove', 'Lex'];
        c.tabList = () => new Map(names.map(name => [name, {
          uuid: name, displayName: name === 'ada' ? '[Hero] Zee' : name,
          gameMode: name === 'Cove' ? 'spectator' : 'survival'
        }]));
        c.teams = new Map([['02', {members:new Set(['Alex','Lex'])}], ['01', {members:new Set(['Zed','ada','Cove'])}]]);
        c.bossBars = new Map();
        hud.attach(c);
        c.emit('playerListing', names.map(n => [n, n !== 'Ghost']));
        const view = () => hud.view(c).tabList.players.map(p => p.shown);
        const initial = view();
        c.emit('playerListOrder', [['Lex', 1]]);
        const promoted = view();
        c.emit('playerListReset');
        const empty = view();
        c.emit('playerListing', [['Lex',true],['Zed',true]]);
        return [initial, promoted, empty, view()];
        "#,
    );
    assert_eq!(
        result,
        json!([
            ["[Hero] Zee", "Zed", "Alex", "Lex", "Cove"],
            ["Lex", "[Hero] Zee", "Zed", "Alex", "Cove"],
            [],
            ["Zed", "Lex"]
        ])
    );
}
