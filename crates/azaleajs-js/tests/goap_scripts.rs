//! The GOAP script format without a server: the example scripts (js/examples) load through azaleajs:goap, register
//! by their methods, plan as their goals and actions say, and their sensor, controller and utility goal run against a
//! stand-in client (what they send is recorded). A changed script reloads into running brains.

use std::path::PathBuf;
use std::time::Duration;

use azaleajs_engine::Engine;
use azaleajs_js::{Host, HostConfig};
use serde_json::{Value, json};

fn host() -> Host {
    let engine = Engine::start(None).expect("engine");
    let cwd = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    Host::start(engine, HostConfig { threads: 2, script_dirs: vec![], cwd, scenario: "goap-scripts".to_owned() })
        .expect("host")
}

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(60)).expect("eval")
}

fn strings(value: &Value) -> Vec<String> {
    value.as_array().expect("array").iter().map(|item| item.as_str().expect("string").to_owned()).collect()
}

const EXAMPLES: &str = r#"
const goap = await import('azaleajs:goap');
const { Vec3 } = await import('azaleajs:vec3');
const found = await goap.loadScripts([
  'azaleajs:examples/goap/combat', 'azaleajs:examples/goap/controllers', 'azaleajs:examples/goap/explore',
  'azaleajs:examples/goap/sensors', 'azaleajs:examples/goap/survival', 'azaleajs:examples/sample_greeter',
]);
const problems = [];
const domain = goap.buildDomain(goap.BrainProfiles.default, (problem) => problems.push(problem));
const scriptedIds = (map) => [...map.values()].filter((entry) => entry.scripted).map((entry) => entry.id).sort();

// A stand-in for the azalea client: what the scripts call, recorded.
const sent = [];
const client = {
  username: () => 'tester',
  swingArm: () => sent.push('swing'),
  useItem: () => { sent.push('useItem'); return 1; },
  position: () => new Vec3(0.5, 64, 0.5),
};
const brain = { client, player: {}, home: null, intent: { objective: null, mineable: null }, blackboard: new goap.Blackboard(),
  movement: new goap.MovementCommand() };
const ctx = new goap.ControllerContext(brain);

// Only the scripted actions, from an empty board: the objective is reached by walking there.
const scriptedActions = [...domain.actions.values()].filter((action) => action.scripted);
const reach = goap.plan(new goap.Blackboard(), domain.goals.get('reach_objective'), scriptedActions);

// The sensor marks the bot swarmed when it sees three or more hostiles.
const sensor = domain.sensors.find((entry) => entry.scripted);
const board = new goap.Blackboard();
board.setFact(goap.Facts.VISIBLE_HOSTILES, 4);
sensor.sense({ seen: [], hostiles: [] }, ctx, board);

// Hurt and swarmed near a hostile: defending is urgent and fleeing is the plan.
const threatened = new goap.Blackboard();
threatened.set(goap.Predicates.NEAR_HOSTILE, true);
threatened.set(goap.Predicates.CRITICAL_HEALTH, true);
threatened.set('swarmed', true);
const defend = domain.goals.get('defend');
const flee = goap.plan(threatened, defend, [...domain.actions.values()]);
// Hungry with food: the scripted quick_eat (0.9) beats the built-in eat_food (1).
const hungry = new goap.Blackboard();
hungry.set(goap.Predicates.HUNGRY, true);
hungry.set(goap.Predicates.HAS_FOOD, true);
const eat = goap.plan(hungry, domain.goals.get('eat_when_hungry'), [...domain.actions.values()]);
// Something to mine: clear_blocks plans mine_block.
const mineable = new goap.Blackboard();
mineable.set(goap.Predicates.HAS_MINEABLE, true);
const mine = goap.plan(mineable, domain.goals.get('clear_blocks'), [...domain.actions.values()]);

// The scripted controller, through the context a brain gives it.
const controller = domain.controllers.get('quickEat').make();
controller.start(ctx);
const controllerSteps = [];
for (let tick = 0; tick < 30; tick++) {
  controllerSteps.push(String(controller.tick(ctx)));
}
controller.stop(ctx);
const controllerSent = sent.splice(0);

// The utility goal, with the same context.
const greeter = domain.utilityGoals[0];
const greeterApplicable = greeter.applicable(ctx);
const greeterUtility = greeter.utility(ctx);
greeter.start(ctx);
const greeterStatus = String(greeter.tick(ctx));
greeter.stop(ctx);
const greeterSent = sent.splice(0);

return {
  found: found.map((entry) => entry.kind + ' ' + entry.name).sort(),
  summary: goap.scriptedSummary(),
  counts: goap.scriptCounts(),
  problems,
  goals: scriptedIds(domain.goals),
  actions: scriptedIds(domain.actions),
  controllers: [...domain.controllers].filter(([, entry]) => entry.scripted).map(([id]) => id),
  sensors: domain.sensors.filter((entry) => entry.scripted).map((entry) => entry.name),
  utility: domain.utilityGoals.map((goal) => goal.id()),
  reach: reach && reach.steps.map((step) => step.id),
  swarmed: board.has(goap.PredicateRegistry.shared().id('swarmed')),
  swarmSize: board.fact('swarmSize', 0),
  defendInsistence: defend.goal.insistence(threatened),
  flee: flee && flee.steps.map((step) => step.id),
  eat: eat && eat.steps.map((step) => step.id),
  mine: mine && mine.steps.map((step) => step.id),
  controllerSteps, controllerSent,
  greeter: { applicable: greeterApplicable, utility: greeterUtility, status: greeterStatus, sent: greeterSent,
    cooldown: Number(greeter.minCooldownMs()) },
};
"#;

#[test]
fn example_scripts_register_plan_and_run() {
    let host = host();
    let result = eval(&host, EXAMPLES);
    assert_eq!(result["problems"], json!([]), "{result}");
    assert_eq!(
        strings(&result["found"]),
        [
            "actions FleeFromHostile",
            "actions MineBlock",
            "actions MoveToObjective",
            "actions QuickEat",
            "actions WanderToObjective",
            "controllers QuickEatController",
            "goals ClearNearbyBlocks",
            "goals DefendAgainstHostiles",
            "goals EatWhenHungry",
            "goals ReachObjective",
            "sensors SwarmSensor",
            "utilityGoals GreeterGoal",
        ]
    );
    assert_eq!(
        result["counts"],
        json!({ "goals": 4, "actions": 5, "sensors": 1, "controllers": 1, "utilityGoals": 1 })
    );
    assert!(
        result["summary"]["sensors"][0]["source"].as_str().unwrap().ends_with("goap/sensors"),
        "{}",
        result["summary"]
    );
    assert_eq!(strings(&result["goals"]), ["clear_blocks", "defend", "eat_when_hungry", "reach_objective"]);
    assert_eq!(
        strings(&result["actions"]),
        ["flee", "mine_block", "move_to_objective", "quick_eat", "wander_to_objective"]
    );
    assert_eq!(strings(&result["controllers"]), ["quickEat"]);
    assert_eq!(strings(&result["sensors"]), ["SwarmSensor"]);
    assert_eq!(strings(&result["utility"]), ["scripted_greeter"]);

    assert!(strings(&result["reach"]).contains(&"move_to_objective".to_owned()), "{}", result["reach"]);
    assert_eq!(result["swarmed"], true);
    assert_eq!(result["swarmSize"], 4.0);
    assert!((result["defendInsistence"].as_f64().unwrap() - 1.2).abs() < 1e-9, "{}", result["defendInsistence"]);
    assert_eq!(result["flee"], json!(["flee"]));
    assert_eq!(result["eat"], json!(["quick_eat"]));
    assert_eq!(result["mine"], json!(["mine_block"]));

    let steps = strings(&result["controllerSteps"]);
    assert!(steps[..29].iter().all(|step| step == "running"), "{steps:?}");
    assert_eq!(steps[29], "done");
    assert_eq!(result["controllerSent"], json!(["useItem"]), "QuickEatController uses the item once");

    assert_eq!(
        result["greeter"],
        json!({ "applicable": true, "utility": 0.04, "status": "complete", "sent": ["swing"], "cooldown": 8000 })
    );
}

// A class is a goal, action, sensor, utility goal or controller by its methods; classes in an exported plain object
// register under its name; anything else is left out.
#[test]
fn classes_register_by_their_methods() {
    let host = host();
    let result = eval(
        &host,
        r#"
        const goap = await import('azaleajs:goap');
        class Goal { id() { return 'g'; } define() {} insistence() { return 0; } }
        class Action { id() { return 'a'; } define() {} cost() { return 1; } }
        class Sensor { sense() {} }
        class Utility { id() { return 'u'; } utility() { return 0; } start() {} tick() { return 'complete'; } stop() {} }
        class Controller { id() { return 'c'; } start() {} tick() { return 'done'; } stop() {} }
        class Helper { help() {} }
        const found = goap.registerModule({ Goal, Helper, scripts: { Action, Sensor, nested: { Utility, Controller } }, value: 3 }, 'inline');
        return found.map((entry) => entry.kind + ' ' + entry.name);
        "#,
    );
    assert_eq!(
        strings(&result),
        [
            "goals Goal",
            "actions scripts.Action",
            "sensors scripts.Sensor",
            "utilityGoals scripts.nested.Utility",
            "controllers scripts.nested.Controller"
        ]
    );
}

/// A goal script (a plain module) whose goal is `id`.
fn goal_script(class: &str, id: &str) -> String {
    format!(
        "import {{ Blackboard, GoalSpec, Predicates }} from 'azaleajs:goap';\n\
         export class {class} {{\n  public id(): string {{ return \"{id}\"; }}\n  \
         public define(spec: GoalSpec): void {{ spec.requires(Predicates.AT_OBJECTIVE); }}\n  \
         public insistence(bb: Blackboard): number {{ return 0.5; }}\n}}\n"
    )
}

// A changed script is imported again (QuickJS keeps modules by name, so under `?reload=<n>`), a new .ts in a loaded
// folder is picked up, a removed one unregistered, and every running brain takes the new domain.
#[test]
fn a_changed_script_reloads_into_running_brains() {
    let folder = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../run/test-goap-reload");
    let _ = std::fs::remove_dir_all(&folder);
    std::fs::create_dir_all(&folder).unwrap();
    let folder = folder.canonicalize().unwrap();
    let first = folder.join("watched.ts");
    std::fs::write(&first, goal_script("Watched", "watched_one")).unwrap();
    let host = host();
    let code = format!(
        r#"
        const goap = await import('azaleajs:goap');
        await goap.loadScripts([{folder}]);
        globalThis.applied = [];
        goap.brains.set('stub', {{ applyDomain: (failures) => applied.push(failures.length) }});
        const ids = () => [...goap.buildDomain(goap.BrainProfiles.default).goals.values()].filter((g) => g.scripted).map((g) => g.id).sort();
        globalThis.scriptedIds = ids;
        return ids();
        "#,
        folder = json!(folder.to_string_lossy())
    );
    let before = eval(&host, &code);
    assert_eq!(before, json!(["watched_one"]));
    std::fs::write(&first, goal_script("Watched", "watched_two")).unwrap();
    let second = folder.join("added.ts");
    std::fs::write(&second, goal_script("Added", "added_goal")).unwrap();
    let changed = json!({ "changed": [first.to_string_lossy(), second.to_string_lossy()], "removed": [] });
    let answer = host.call(0, "__azaleajs_reloadScripts", changed, Duration::from_secs(60)).expect("reload");
    assert_eq!(answer["updated"], 1, "{answer}");
    assert_eq!(answer["failures"], json!([]), "{answer}");
    assert_eq!(answer["counts"]["goals"], 2, "{answer}");
    let ids = eval(&host, "return [scriptedIds(), applied];");
    assert_eq!(ids, json!([["added_goal", "watched_two"], [0]]));
    std::fs::remove_file(&second).unwrap();
    let removed = json!({ "changed": [], "removed": [second.to_string_lossy()] });
    host.call(0, "__azaleajs_reloadScripts", removed, Duration::from_secs(60)).expect("reload");
    let ids = eval(&host, "return scriptedIds();");
    assert_eq!(ids, json!(["watched_two"]));
    std::fs::remove_dir_all(&folder).unwrap();
}
