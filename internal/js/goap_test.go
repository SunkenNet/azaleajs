package js

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/js/jsonv"
)

// The GOAP script format without a server: the example scripts (js/examples) load through azaleajs:goap, register
// by their methods, plan as their goals and actions say, and their sensor, controller and utility goal run against a
// stand-in client. A changed script reloads into running brains.

const goapExamples = `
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
`

func stringsOf(t *testing.T, value jsonv.Value) []string {
	t.Helper()
	items, ok := jsonv.AsArray(value)
	if !ok {
		t.Fatalf("not an array: %s", jsonv.Marshal(value))
	}
	var out []string
	for _, item := range items {
		text, ok := jsonv.AsString(item)
		if !ok {
			t.Fatalf("not a string: %s", jsonv.Marshal(item))
		}
		out = append(out, text)
	}
	return out
}

func TestExampleScriptsRegisterPlanAndRun(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 2, nil, "")
	result := mustEval(t, host, 0, goapExamples)
	jsonEqual(t, jsonv.Get(result, "problems"), "[]", "problems")
	found := stringsOf(t, jsonv.Get(result, "found"))
	want := []string{"actions FleeFromHostile", "actions MineBlock", "actions MoveToObjective", "actions QuickEat",
		"actions WanderToObjective", "controllers QuickEatController", "goals ClearNearbyBlocks",
		"goals DefendAgainstHostiles", "goals EatWhenHungry", "goals ReachObjective", "sensors SwarmSensor",
		"utilityGoals GreeterGoal"}
	if !slices.Equal(found, want) {
		t.Error(found)
	}
	jsonEqual(t, jsonv.Get(result, "counts"),
		`{"goals":4,"actions":5,"sensors":1,"controllers":1,"utilityGoals":1}`, "counts")
	if source, _ := jsonv.AsString(jsonv.Get(jsonv.At(jsonv.Path(result, "summary", "sensors"), 0), "source")); !strings.HasSuffix(source, "goap/sensors") {
		t.Error(jsonv.Marshal(jsonv.Get(result, "summary")))
	}
	for key, want := range map[string][]string{
		"goals":       {"clear_blocks", "defend", "eat_when_hungry", "reach_objective"},
		"actions":     {"flee", "mine_block", "move_to_objective", "quick_eat", "wander_to_objective"},
		"controllers": {"quickEat"},
		"sensors":     {"SwarmSensor"},
		"utility":     {"scripted_greeter"},
	} {
		if got := stringsOf(t, jsonv.Get(result, key)); !slices.Equal(got, want) {
			t.Error(key, got)
		}
	}
	if !slices.Contains(stringsOf(t, jsonv.Get(result, "reach")), "move_to_objective") {
		t.Error(jsonv.Marshal(jsonv.Get(result, "reach")))
	}
	jsonEqual(t, jsonv.Get(result, "swarmed"), "true", "swarmed")
	if size, _ := jsonv.AsF64(jsonv.Get(result, "swarmSize")); size != 4 {
		t.Error(size)
	}
	if insistence, _ := jsonv.AsF64(jsonv.Get(result, "defendInsistence")); insistence < 1.2-1e-9 || insistence > 1.2+1e-9 {
		t.Error(insistence)
	}
	jsonEqual(t, jsonv.Get(result, "flee"), `["flee"]`, "flee")
	jsonEqual(t, jsonv.Get(result, "eat"), `["quick_eat"]`, "eat")
	jsonEqual(t, jsonv.Get(result, "mine"), `["mine_block"]`, "mine")
	steps := stringsOf(t, jsonv.Get(result, "controllerSteps"))
	for index, step := range steps {
		if (index < 29 && step != "running") || (index == 29 && step != "done") {
			t.Error(steps)
			break
		}
	}
	jsonEqual(t, jsonv.Get(result, "controllerSent"), `["useItem"]`, "QuickEatController uses the item once")
	jsonEqual(t, jsonv.Get(result, "greeter"),
		`{"applicable":true,"utility":0.04,"status":"complete","sent":["swing"],"cooldown":8000}`, "greeter")
}

// A class is a goal, action, sensor, utility goal or controller by its methods; classes in an exported plain object
// register under its name; anything else is left out.
func TestClassesRegisterByTheirMethods(t *testing.T) {
	host := startTestHost(t, newFakeEngine(), 1, nil, "")
	result := mustEval(t, host, 0, `
        const goap = await import('azaleajs:goap');
        class Goal { id() { return 'g'; } define() {} insistence() { return 0; } }
        class Action { id() { return 'a'; } define() {} cost() { return 1; } }
        class Sensor { sense() {} }
        class Utility { id() { return 'u'; } utility() { return 0; } start() {} tick() { return 'complete'; } stop() {} }
        class Controller { id() { return 'c'; } start() {} tick() { return 'done'; } stop() {} }
        class Helper { help() {} }
        const found = goap.registerModule({ Goal, Helper, scripts: { Action, Sensor, nested: { Utility, Controller } }, value: 3 }, 'inline');
        return found.map((entry) => entry.kind + ' ' + entry.name);`)
	want := []string{"goals Goal", "actions scripts.Action", "sensors scripts.Sensor",
		"utilityGoals scripts.nested.Utility", "controllers scripts.nested.Controller"}
	if got := stringsOf(t, result); !slices.Equal(got, want) {
		t.Error(got)
	}
}

func goalScript(class, id string) string {
	return "import { Blackboard, GoalSpec, Predicates } from 'azaleajs:goap';\n" +
		"export class " + class + " {\n  public id(): string { return \"" + id + "\"; }\n  " +
		"public define(spec: GoalSpec): void { spec.requires(Predicates.AT_OBJECTIVE); }\n  " +
		"public insistence(bb: Blackboard): number { return 0.5; }\n}\n"
}

// A changed script is imported again (under ?reload=<n>), a new .ts in a loaded folder is picked up, a removed one
// unregistered, and every running brain takes the new domain.
func TestAChangedScriptReloadsIntoRunningBrains(t *testing.T) {
	skipWithoutPosixPaths(t)
	folder := normalizePath(t.TempDir())
	first := filepath.Join(folder, "watched.ts")
	writeFile(t, first, goalScript("Watched", "watched_one"))
	host := startTestHost(t, newFakeEngine(), 2, nil, "")
	code := `
        const goap = await import('azaleajs:goap');
        await goap.loadScripts([` + jsonv.Marshal(folder) + `]);
        globalThis.applied = [];
        goap.brains.set('stub', { applyDomain: (failures) => applied.push(failures.length) });
        const ids = () => [...goap.buildDomain(goap.BrainProfiles.default).goals.values()].filter((g) => g.scripted).map((g) => g.id).sort();
        globalThis.scriptedIds = ids;
        return ids();`
	jsonEqual(t, mustEval(t, host, 0, code), `["watched_one"]`, "before")
	writeFile(t, first, goalScript("Watched", "watched_two"))
	second := filepath.Join(folder, "added.ts")
	writeFile(t, second, goalScript("Added", "added_goal"))
	changed := jsonv.Obj("changed", []jsonv.Value{first, second}, "removed", []jsonv.Value{})
	answer, err := host.Call(0, "__azaleajs_reloadScripts", changed, 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, jsonv.Get(answer, "updated"), "1", "updated")
	jsonEqual(t, jsonv.Get(answer, "failures"), "[]", "failures")
	jsonEqual(t, jsonv.Path(answer, "counts", "goals"), "2", "goals")
	jsonEqual(t, mustEval(t, host, 0, "return [scriptedIds(), applied];"), `[["added_goal","watched_two"],[0]]`, "after")
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	removed := jsonv.Obj("changed", []jsonv.Value{}, "removed", []jsonv.Value{second})
	if _, err := host.Call(0, "__azaleajs_reloadScripts", removed, 60*time.Second); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, mustEval(t, host, 0, "return scriptedIds();"), `["watched_two"]`, "removed")
}
