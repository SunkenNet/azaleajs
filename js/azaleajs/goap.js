// GOAP brains.
//
// Every few ticks the sensors write what the bot perceives into its blackboard (predicates: true/false; facts:
// numbers). The goal with the highest insistence that is not satisfied is chosen, and a backward A* finds the
// cheapest chain of actions from the goal's conditions back to what is true now. The first action's controller then
// drives the bot each tick (walk, attack, eat, flee, mine, wander) until it is done or fails. The brain replans when
// the goal is met, a goal 0.05 more insistent appears, the step's preconditions break, or every 40 ticks. When no goal
// wants anything, the utility goals scripts registered get the bot.
//
// Scripts add to the domain with plain classes, sorted by their methods: `id()`, `define(spec)` and
// `insistence(bb)` make a goal; `id()`, `define(spec)` and `cost(bb)` an action; `sense(perception, ctx, out)` a
// sensor; `utility(ctx)` and `tick(ctx)` a utility goal; `id()`, `start(ctx)`, `tick(ctx)` and `stop(ctx)` a
// controller. `loadScripts([...specifiers])` (the archetype's `scripts` option) imports each module, or every .ts file
// of a folder, and registers the classes it exports; a goal, action or controller with the id of a built-in one
// replaces it.

import { Archetype, pointOption } from 'azaleajs:archetype';
import { statSync, readdirSync } from 'azaleajs:fs';
import { resolve as resolvePath } from 'azaleajs:path';
import { native } from 'azaleajs:runtime';
import { Vec3 } from 'azaleajs:vec3';
import { hashedHome, roamTarget } from 'azaleajs:archetypes/drifter';
import { pursuitTool } from 'azaleajs:pursuit';

export const Predicates = {
  LOW_HEALTH: 'lowHealth',
  CRITICAL_HEALTH: 'criticalHealth',
  HUNGRY: 'hungry',
  STARVING: 'starving',
  HAS_FOOD: 'hasFood',
  HAS_WEAPON: 'hasWeapon',
  INVENTORY_FULL: 'inventoryFull',
  NEAR_HOSTILE: 'nearHostile',
  CAN_SEE_HOSTILE: 'canSeeHostile',
  AT_OBJECTIVE: 'atObjective',
  HAS_POI: 'hasPoi',
  HAS_MINEABLE: 'hasMineable',
};

export const Facts = {
  HEALTH: 'health',
  FOOD: 'food',
  DIST_TO_HOSTILE: 'distToHostile',
  DIST_TO_OBJECTIVE: 'distToObjective',
  VISIBLE_HOSTILES: 'visibleHostiles',
  DIST_TO_BLOCK: 'distToBlock',
};

export const Controllers = {
  MOVE_TO: 'moveTo',
  ATTACK: 'attack',
  EAT: 'eat',
  FLEE: 'flee',
  MINE: 'mine',
  WANDER: 'wander',
};

export const ControllerStep = { RUNNING: 'running', DONE: 'done', FAILED: 'failed' };
export const Status = { RUNNING: 'running', COMPLETE: 'complete', FAILED: 'failed' };

// Predicate names to small ids, shared by every brain.
export class PredicateRegistry {
  constructor() {
    this.ids = new Map();
    this.names = [];
  }

  static shared() {
    if (!PredicateRegistry.instance) {
      PredicateRegistry.instance = new PredicateRegistry();
      for (const name of Object.values(Predicates)) {
        PredicateRegistry.instance.id(name);
      }
    }
    return PredicateRegistry.instance;
  }

  id(name) {
    let id = this.ids.get(name);
    if (id === undefined) {
      id = this.names.length;
      this.ids.set(name, id);
      this.names.push(name);
    }
    return id;
  }

  name(id) {
    return this.names[id];
  }

  count() {
    return this.names.length;
  }
}

function predicateId(nameOrId) {
  return typeof nameOrId === 'number' ? nameOrId : PredicateRegistry.shared().id(nameOrId);
}

export class Blackboard {
  constructor() {
    this.bits = new Set();
    this.facts = new Map();
  }

  has(id) {
    return this.bits.has(predicateId(id));
  }

  set(id, value) {
    const key = predicateId(id);
    if (value) {
      this.bits.add(key);
    } else {
      this.bits.delete(key);
    }
  }

  fact(key, fallback = 0) {
    return this.facts.has(key) ? this.facts.get(key) : fallback;
  }

  setFact(key, value) {
    this.facts.set(key, value);
  }

  clear() {
    this.bits.clear();
    this.facts.clear();
  }

  copyInto(other) {
    other.bits = new Set(this.bits);
    other.facts = new Map(this.facts);
  }

  toJson() {
    const registry = PredicateRegistry.shared();
    return {
      predicates: [...this.bits].map((id) => registry.name(id)).sort(),
      facts: Object.fromEntries(this.facts),
    };
  }
}

// What a goal or action declares.
export class ActionSpec {
  constructor() {
    this._requires = [];
    this._requiresNot = [];
    this._adds = [];
    this._deletes = [];
    this._controller = null;
    this._param = null;
  }

  requires(name) {
    this._requires.push(predicateId(name));
    return this;
  }

  requiresNot(name) {
    this._requiresNot.push(predicateId(name));
    return this;
  }

  adds(name) {
    this._adds.push(predicateId(name));
    return this;
  }

  deletes(name) {
    this._deletes.push(predicateId(name));
    return this;
  }

  controller(id) {
    this._controller = id;
    return this;
  }

  param(value) {
    this._param = value;
    return this;
  }
}

export class GoalSpec extends ActionSpec {}

function compileGoal(goal) {
  const spec = new GoalSpec();
  goal.define(spec);
  return { goal, id: goal.id(), requires: spec._requires, requiresNot: spec._requiresNot };
}

function compileAction(action) {
  const spec = new ActionSpec();
  action.define(spec);
  return {
    action,
    id: action.id(),
    requires: spec._requires,
    requiresNot: spec._requiresNot,
    adds: spec._adds,
    deletes: spec._deletes,
    controller: spec._controller,
    param: spec._param,
  };
}

// Backward A* from the goal's conditions to the blackboard: conditions are { true: Set, false: Set } of predicate ids.
export function plan(blackboard, goal, actions, budget = 256) {
  const start = { needTrue: new Set(goal.requires), needFalse: new Set(goal.requiresNot) };
  const unsatisfied = (state) => {
    let count = 0;
    for (const id of state.needTrue) {
      if (!blackboard.has(id)) {
        count++;
      }
    }
    for (const id of state.needFalse) {
      if (blackboard.has(id)) {
        count++;
      }
    }
    return count;
  };
  const key = (state) => [...state.needTrue].sort().join(',') + '|' + [...state.needFalse].sort().join(',');
  const open = [{ state: start, cost: 0, steps: [], score: unsatisfied(start) }];
  // The cheapest cost each set of conditions was reached at: a dearer way there is dropped.
  const bestCost = new Map([[key(start), 0]]);
  let expanded = 0;
  while (open.length > 0 && expanded < budget) {
    open.sort((a, b) => (a.cost + a.score) - (b.cost + b.score));
    const node = open.shift();
    expanded++;
    if (node.score === 0) {
      return { steps: node.steps, cost: node.cost, expanded };
    }
    for (const action of actions) {
      // Regress the conditions over the action: it must meet one of them, and break none.
      const met = [];
      let conflicts = false;
      for (const id of action.adds) {
        if (node.state.needTrue.has(id)) {
          met.push(id);
        }
        if (node.state.needFalse.has(id)) {
          conflicts = true;
        }
      }
      for (const id of action.deletes) {
        if (node.state.needFalse.has(id)) {
          met.push(id);
        }
        if (node.state.needTrue.has(id)) {
          conflicts = true;
        }
      }
      if (met.length === 0 || conflicts) {
        continue;
      }
      const next = { needTrue: new Set(node.state.needTrue), needFalse: new Set(node.state.needFalse) };
      for (const id of met) {
        next.needTrue.delete(id);
        next.needFalse.delete(id);
      }
      // Its preconditions join what is still needed, unless they contradict it.
      if (action.requires.some((id) => next.needFalse.has(id)) || action.requiresNot.some((id) => next.needTrue.has(id))) {
        continue;
      }
      for (const id of action.requires) {
        next.needTrue.add(id);
      }
      for (const id of action.requiresNot) {
        next.needFalse.add(id);
      }
      let cost = 1;
      try {
        const value = Number(action.action.cost(blackboard));
        cost = Number.isFinite(value) ? Math.max(0, value) : 1;
      } catch {
        cost = 1;
      }
      const total = node.cost + cost;
      const nextKey = key(next);
      const known = bestCost.get(nextKey);
      if (known !== undefined && known <= total) {
        continue;
      }
      bestCost.set(nextKey, total);
      open.push({ state: next, cost: total, steps: [action, ...node.steps], score: unsatisfied(next) });
    }
  }
  return null;
}

function preconditionsHold(blackboard, action) {
  for (const id of action.requires) {
    if (!blackboard.has(id)) {
      return false;
    }
  }
  for (const id of action.requiresNot) {
    if (blackboard.has(id)) {
      return false;
    }
  }
  return true;
}

function satisfied(blackboard, goal) {
  for (const id of goal.requires) {
    if (!blackboard.has(id)) {
      return false;
    }
  }
  for (const id of goal.requiresNot) {
    if (blackboard.has(id)) {
      return false;
    }
  }
  return true;
}

// ---------------------------------------------------------------------------------------------------------------
// The default domain

class MoveToObjectiveAction {
  id() {
    return 'move_to_objective';
  }
  define(spec) {
    spec.adds(Predicates.AT_OBJECTIVE).controller(Controllers.MOVE_TO);
  }
  cost(bb) {
    return 1 + bb.fact(Facts.DIST_TO_OBJECTIVE, 8) * 0.1;
  }
}

class AttackHostileAction {
  id() {
    return 'attack_hostile';
  }
  define(spec) {
    spec.requires(Predicates.NEAR_HOSTILE).deletes(Predicates.NEAR_HOSTILE).controller(Controllers.ATTACK);
  }
  cost() {
    return 1;
  }
}

class EatFoodAction {
  id() {
    return 'eat_food';
  }
  define(spec) {
    spec.requires(Predicates.HAS_FOOD).deletes(Predicates.HUNGRY).controller(Controllers.EAT);
  }
  cost() {
    return 1;
  }
}

class ReachObjectiveGoal {
  id() {
    return 'reach_objective';
  }
  define(spec) {
    spec.requires(Predicates.AT_OBJECTIVE);
  }
  insistence() {
    return 0.2;
  }
}

class DefendGoal {
  id() {
    return 'defend';
  }
  define(spec) {
    spec.requiresNot(Predicates.NEAR_HOSTILE);
  }
  insistence(bb) {
    return bb.has(Predicates.NEAR_HOSTILE) ? 0.9 : 0;
  }
}

class EatWhenHungryGoal {
  id() {
    return 'eat_when_hungry';
  }
  define(spec) {
    spec.requiresNot(Predicates.HUNGRY);
  }
  insistence(bb) {
    return bb.has(Predicates.HUNGRY) && bb.has(Predicates.HAS_FOOD) ? 0.6 : 0;
  }
}

// ---------------------------------------------------------------------------------------------------------------
// Sensors: each gets the perception (azaleajs:senses), the brain's context and the blackboard to write.

function selfSensor(perception, ctx, out) {
  const health = ctx.client.health();
  const food = ctx.client.hunger().food;
  out.setFact(Facts.HEALTH, health);
  out.setFact(Facts.FOOD, food);
  out.set(Predicates.LOW_HEALTH, health < 12);
  out.set(Predicates.CRITICAL_HEALTH, health < 6);
  out.set(Predicates.HUNGRY, food < 18);
  out.set(Predicates.STARVING, food < 6);
}

const WEAPONS = /_(sword|axe)$/;

function inventorySensor(perception, ctx, out) {
  const items = ctx.player.items();
  out.set(Predicates.HAS_FOOD, items.some((item) => item.food !== null));
  out.set(Predicates.HAS_WEAPON, items.some((item) => WEAPONS.test(item.kind)));
  out.set(Predicates.INVENTORY_FULL, ctx.client.inventory().firstEmptySlot() === null);
}

function hostileSensor(range) {
  return (perception, ctx, out) => {
    const hostiles = perception.hostiles.filter((memory) => memory.distance <= range && !memory.gone);
    const visible = hostiles.filter((memory) => memory.visible);
    out.set(Predicates.NEAR_HOSTILE, hostiles.length > 0);
    out.set(Predicates.CAN_SEE_HOSTILE, visible.length > 0);
    out.setFact(Facts.VISIBLE_HOSTILES, visible.length);
    out.setFact(Facts.DIST_TO_HOSTILE, hostiles.length > 0 ? Math.min(...hostiles.map((memory) => memory.distance)) : 99);
  };
}

const MINEABLE = ['stone', 'dirt', 'grass_block', 'sand', 'gravel', 'coal_ore', 'iron_ore', 'copper_ore', 'oak_log',
  'birch_log', 'spruce_log', 'deepslate'];

function blockSensor(range) {
  return (perception, ctx, out) => {
    const block = ctx.player.nearestBlock(MINEABLE, range);
    out.set(Predicates.HAS_MINEABLE, block !== null);
    out.setFact(Facts.DIST_TO_BLOCK, block === null ? 99 : ctx.player.distanceTo(block.position.offset(0.5, 0.5, 0.5)));
    ctx.intent.mineable = block;
  };
}

function objectiveSensor(range) {
  return (perception, ctx, out) => {
    const objective = ctx.intent.objective;
    if (!objective) {
      out.set(Predicates.AT_OBJECTIVE, true);
      out.setFact(Facts.DIST_TO_OBJECTIVE, 0);
      return;
    }
    const position = ctx.player.position();
    const distance = Math.hypot(position.x - objective.x, position.z - objective.z);
    // Arrived by the walk's own test (the engine's nearXZ goal: the centre of the block it stands in within the radius
    // of the centre of the objective's block, see MoveToController), so "at the objective" and "the walk got there"
    // are the same thing.
    const centre = Math.hypot(Math.floor(position.x) - Math.floor(objective.x), Math.floor(position.z) - Math.floor(objective.z));
    out.set(Predicates.AT_OBJECTIVE, centre <= (ctx.intent.arrivalRadius ?? range));
    out.setFact(Facts.DIST_TO_OBJECTIVE, distance);
  };
}

// ---------------------------------------------------------------------------------------------------------------
// Controllers: tick-driven, with the Player's async verbs running underneath.

class AsyncController {
  constructor() {
    this.promise = null;
    this.outcome = null;
  }

  // `fn` runs the step; after each of its awaits it checks this.cancelled, so a step the brain stopped does not carry
  // on acting (digging, attacking) under the next one.
  begin(fn) {
    this.outcome = null;
    this.cancelled = false;
    this.promise = Promise.resolve()
      .then(fn)
      .then(
        (value) => {
          this.outcome = value === false ? ControllerStep.FAILED : ControllerStep.DONE;
        },
        () => {
          this.outcome = ControllerStep.FAILED;
        },
      );
  }

  tick() {
    return this.outcome ?? ControllerStep.RUNNING;
  }

  stop(ctx) {
    this.cancelled = true;
    ctx.player.stop();
  }
}

// How near (blocks, from the centre of the block the bot stands in) counts as at the objective.
const OBJECTIVE_RANGE = 2;

class MoveToController extends AsyncController {
  id() {
    return Controllers.MOVE_TO;
  }
  start(ctx) {
    const objective = ctx.intent.objective;
    if (!objective) {
      this.outcome = ControllerStep.DONE;
      return;
    }
    this.begin(async () => {
      // The radius the objective sensor reads arrival by: a walk stopped once the sensor says "arrived" has arrived.
      const outcome = await ctx.player.gotoXZ(objective.x, objective.z, ctx.intent.arrivalRadius ?? OBJECTIVE_RANGE, 20000);
      // goap.walk.arrived / stopped / not-reached / stalled / timeout: how its walks end.
      ctx.archetype.count('walk.' + outcome.split(' ').slice(0, 2).join('-'));
      if (outcome !== 'arrived' && outcome !== 'stopped' && ctx.intent.objective === objective) {
        // The path finder gave up on it: the next sense picks another objective instead of trying this one again.
        ctx.intent.objective = null;
      }
      return outcome === 'arrived';
    });
  }
}

class WanderController extends AsyncController {
  id() {
    return Controllers.WANDER;
  }
  start(ctx) {
    const objective = ctx.intent.objective ?? ctx.player.randomPointNear(16, ctx.home);
    const here = ctx.player.position();
    const yRot = (Math.atan2(objective.z - here.z, objective.x - here.x) * 180) / Math.PI - 90;
    this.begin(async () => (await ctx.player.walkStraight(yRot, 3000, false)) > 0);
  }
}

class AttackController extends AsyncController {
  id() {
    return Controllers.ATTACK;
  }
  start(ctx) {
    this.begin(async () => {
      for (let round = 0; round < 12; round++) {
        const target = ctx.player.nearestHostile(16);
        if (target === null) {
          return true;
        }
        if (ctx.player.distanceTo(target.position) > 3) {
          await ctx.player.goto(target.position, 2, 4000);
        }
        if (this.cancelled) {
          return false;
        }
        if (await ctx.player.attack(target)) {
          ctx.archetype.count('hits');
        }
        await new Promise((resolve) => setTimeout(resolve, 600));
        if (this.cancelled) {
          return false;
        }
      }
      return true;
    });
  }
}

class EatController extends AsyncController {
  id() {
    return Controllers.EAT;
  }
  start(ctx) {
    this.begin(async () => {
      const food = ctx.player.senses.foodItem();
      if (!food) {
        return false;
      }
      await ctx.client.equip(food.kind);
      if (this.cancelled) {
        return false;
      }
      await ctx.client.consumeHeld();
      ctx.archetype.count('ate');
      return true;
    });
  }
}

class FleeController extends AsyncController {
  id() {
    return Controllers.FLEE;
  }
  start(ctx) {
    this.begin(async () => {
      const threat = ctx.player.nearestHostile(24);
      if (threat === null) {
        return true;
      }
      const here = ctx.player.position();
      const away = here.minus(threat.position);
      const length = Math.hypot(away.x, away.z) || 1;
      await ctx.player.gotoXZ(here.x + (away.x / length) * 14, here.z + (away.z / length) * 14, 2, 8000);
      return true;
    });
  }
}

class MineController extends AsyncController {
  id() {
    return Controllers.MINE;
  }
  start(ctx) {
    this.begin(async () => {
      const block = ctx.intent.mineable ?? ctx.player.nearestBlock(MINEABLE, 4);
      if (!block) {
        return false;
      }
      if (!ctx.player.canReach(block)) {
        await ctx.player.goto(block.position, 2, 6000);
      }
      if (this.cancelled) {
        return false;
      }
      const dug = await ctx.player.dig(block);
      if (dug) {
        ctx.archetype.count('mined');
      }
      return dug;
    });
  }

  stop(ctx) {
    super.stop(ctx);
    try {
      ctx.client.stopMining();
    } catch {
      // gone
    }
  }
}

const BUILT_IN_CONTROLLERS = [MoveToController, WanderController, AttackController, EatController, FleeController, MineController];

// ---------------------------------------------------------------------------------------------------------------
// Profiles and what scripts registered

const scripted = { goals: [], actions: [], sensors: [], controllers: [], utilityGoals: [] };

function addScripted(kind, entry) {
  scripted[kind] = scripted[kind].filter((other) => !(other.name === entry.name && other.source === entry.source));
  scripted[kind].push(entry);
}

// What kind of GOAP class this is, by its methods; null for none.
function classify(Class) {
  if (typeof Class !== 'function' || !Class.prototype) {
    return null;
  }
  const prototype = Class.prototype;
  const has = (name) => typeof prototype[name] === 'function';
  if (has('define') && has('insistence')) {
    return 'goals';
  }
  if (has('define') && has('cost')) {
    return 'actions';
  }
  if (has('sense')) {
    return 'sensors';
  }
  if (has('utility') && has('tick')) {
    return 'utilityGoals';
  }
  if (has('id') && has('start') && has('tick') && has('stop')) {
    return 'controllers';
  }
  return null;
}

// Registers every GOAP class a module exports, and the ones in plain objects it exports (`scripts.FleeFromHostile`).
export function registerModule(exports, source = 'script') {
  const found = [];
  const visit = (object, prefix, depth) => {
    for (const [name, value] of Object.entries(object)) {
      const path = prefix ? prefix + '.' + name : name;
      if (typeof value === 'function' && value.prototype) {
        const kind = classify(value);
        if (kind !== null) {
          addScripted(kind, { name: path, Class: value, source });
          found.push({ name: path, kind });
        }
      } else if (depth < 4 && value !== null && typeof value === 'object' && Object.getPrototypeOf(value) === Object.prototype) {
        visit(value, path, depth + 1);
      }
    }
  };
  visit(exports, '', 0);
  return found;
}

export function register(...classes) {
  const exports = {};
  for (const Class of classes) {
    exports[Class.name] = Class;
  }
  return registerModule(exports, 'register');
}

// The folders loadScripts read, whose new .ts files a reload picks up.
const loadedFolders = new Set();

// A folder stands for its .ts files (not .d.ts, not subfolders), in name order.
function expandScripts(specifiers) {
  const out = [];
  for (const specifier of typeof specifiers === 'string' ? [specifiers] : specifiers ?? []) {
    const text = String(specifier);
    let folder = false;
    if (!text.startsWith('azaleajs:')) {
      try {
        folder = statSync(resolvePath(text)).isDirectory();
      } catch {
        folder = false;
      }
    }
    if (!folder) {
      out.push(text);
      continue;
    }
    const absolute = resolvePath(text);
    loadedFolders.add(absolute);
    for (const name of readdirSync(absolute).sort()) {
      if (name.endsWith('.ts') && !name.endsWith('.d.ts')) {
        out.push(absolute + '/' + name);
      }
    }
  }
  return out;
}

export async function loadScripts(specifiers) {
  const found = [];
  for (const specifier of expandScripts(specifiers)) {
    found.push(...registerModule(await import(specifier), specifier));
  }
  return found;
}

// The scripts that changed (or appeared in a folder loadScripts read) are imported again, the ones removed
// unregistered, and every running brain takes the new domain. `changed` and `removed` are absolute paths. Answers how
// many brains took it, the files that failed to load, and what scripts register now.
let reloads = 0;
export async function reloadScripts(changed = [], removed = []) {
  reloads++;
  const sources = new Set();
  for (const entries of Object.values(scripted)) {
    for (const entry of entries) {
      sources.add(entry.source);
    }
  }
  const gone = new Set([...changed, ...removed]);
  for (const kind of Object.keys(scripted)) {
    scripted[kind] = scripted[kind].filter((entry) => !gone.has(entry.source));
  }
  const failures = [];
  for (const file of changed) {
    const folder = file.slice(0, file.lastIndexOf('/'));
    const inFolder = loadedFolders.has(folder) && file.endsWith('.ts') && !file.endsWith('.d.ts');
    if (!sources.has(file) && !inFolder) {
      continue;
    }
    try {
      // QuickJS keeps modules by name: a fresh name loads the file again.
      registerModule(await import(file + '?reload=' + reloads), file);
    } catch (error) {
      failures.push(file + ': ' + (error.message ?? String(error)));
    }
  }
  let updated = 0;
  for (const brain of brains.values()) {
    brain.applyDomain(failures);
    updated++;
  }
  return { updated, failures, scripted: scriptedSummary(), counts: scriptCounts() };
}

globalThis.__azaleajs_reloadScripts = function (argument, replyId) {
  reloadScripts(argument.changed ?? [], argument.removed ?? []).then(
    (value) => native.reply(replyId, true, JSON.stringify(value)),
    (error) => native.reply(replyId, false, String(error.message ?? error)),
  );
};

// How many of each kind scripts registered.
export function scriptCounts() {
  const counts = {};
  for (const [kind, entries] of Object.entries(scripted)) {
    counts[kind] = entries.length;
  }
  return counts;
}

// What scripts registered, by kind: each class's name and the module it came from.
export function scriptedSummary() {
  const list = {};
  for (const [kind, entries] of Object.entries(scripted)) {
    list[kind] = entries.map((entry) => ({ name: entry.name, source: entry.source }));
  }
  return list;
}

export const BrainProfiles = {
  default: { controllers: ['moveTo', 'attack', 'eat', 'flee', 'mine', 'wander'], sensors: ['self', 'inventory', 'hostile', 'block', 'objective'] },
  forager: { controllers: ['moveTo', 'eat', 'mine', 'wander'], sensors: ['self', 'inventory', 'block', 'objective'] },
  skirmisher: { controllers: ['moveTo', 'attack', 'eat', 'flee', 'wander'], sensors: ['self', 'inventory', 'hostile', 'objective'] },
};

// A profile by name; a name it does not know is an error naming the ones it does, never a fallback.
export function brainProfile(name) {
  const profile = Object.prototype.hasOwnProperty.call(BrainProfiles, name) ? BrainProfiles[name] : undefined;
  if (profile === undefined) {
    throw new Error("unknown brain profile '" + name + "'; registered: " + Object.keys(BrainProfiles).sort().join(', '));
  }
  return profile;
}

const SENSOR_FACTORIES = {
  self: () => selfSensor,
  inventory: () => inventorySensor,
  hostile: () => hostileSensor(8),
  block: () => blockSensor(3),
  objective: () => objectiveSensor(OBJECTIVE_RANGE),
};

// The brain's goals, actions, controllers and sensors: the profile's built-in ones, then what scripts registered (a
// scripted goal, action or controller with a built-in's id replaces it). A script class that cannot be made or
// compiled is reported through `problem` and left out.
function domain(profile, problem = () => {}) {
  const make = (entry, kind) => {
    try {
      return new entry.Class();
    } catch (error) {
      problem(kind + ' ' + entry.name + ' could not be made: ' + (error.message ?? String(error)));
      return null;
    }
  };
  const compileScripted = (entries, kind, compile) => {
    const out = [];
    for (const entry of entries) {
      const instance = make(entry, kind);
      if (instance === null) {
        continue;
      }
      try {
        out.push({ ...compile(instance), scripted: true, source: entry.source, className: entry.name });
      } catch (error) {
        problem(kind + ' ' + entry.name + ' did not compile: ' + (error.message ?? String(error)));
      }
    }
    return out;
  };
  const goals = new Map();
  for (const Class of [ReachObjectiveGoal, DefendGoal, EatWhenHungryGoal]) {
    const compiled = compileGoal(new Class());
    goals.set(compiled.id, compiled);
  }
  const actions = new Map();
  for (const Class of [MoveToObjectiveAction, AttackHostileAction, EatFoodAction]) {
    const compiled = compileAction(new Class());
    actions.set(compiled.id, compiled);
  }
  for (const compiled of compileScripted(scripted.goals, 'goal', compileGoal)) {
    goals.set(compiled.id, compiled);
  }
  for (const compiled of compileScripted(scripted.actions, 'action', compileAction)) {
    actions.set(compiled.id, compiled);
  }
  // Built-in controllers are made fresh for each step; a scripted one once per bot, so it may keep state.
  const controllers = new Map();
  for (const Class of BUILT_IN_CONTROLLERS) {
    const id = new Class().id();
    if (profile.controllers.includes(id)) {
      controllers.set(id, { make: () => new Class(), scripted: false });
    }
  }
  for (const entry of scripted.controllers) {
    const instance = make(entry, 'controller');
    if (instance !== null) {
      controllers.set(String(instance.id()), { make: () => instance, scripted: true, name: entry.name });
    }
  }
  const sensors = profile.sensors.map((name) => ({ sense: SENSOR_FACTORIES[name](), scripted: false, name }));
  for (const entry of scripted.sensors) {
    const sensor = make(entry, 'sensor');
    if (sensor !== null) {
      sensors.push({ sense: (perception, world, out) => sensor.sense(perception, world, out), scripted: true, name: entry.name });
    }
  }
  const utilityGoals = scripted.utilityGoals.map((entry) => make(entry, 'utility goal')).filter((goal) => goal !== null);
  return { goals, actions, controllers, sensors, utilityGoals };
}

// What a scripted controller asks the bot to do this tick: the brain applies it after the controller's tick and holds
// it for that tick.
export class MovementCommand {
  constructor() {
    this.yaw = 0;
    this.reset();
  }
  reset() {
    this.forward = 0;
    this.strafe = 0;
    this.jump = false;
    this.sprint = false;
    this.sneak = false;
  }
  moving() {
    return this.forward !== 0 || this.strafe !== 0;
  }
}

// What sensors, controllers and utility goals get: the brain's bot, home, blackboard, intent (objective, mineable,
// arrivalRadius) and movement keys. Read through the brain, so a rejoin's new client is the one they see.
export class ControllerContext {
  constructor(brain) {
    this.archetype = brain;
  }
  get client() {
    return this.archetype.client;
  }
  get player() {
    return this.archetype.player;
  }
  get home() {
    return this.archetype.home;
  }
  get intent() {
    return this.archetype.intent;
  }
  get blackboard() {
    return this.archetype.blackboard;
  }
  get movement() {
    return this.archetype.movement;
  }
}

// ---------------------------------------------------------------------------------------------------------------
// The brain as an archetype

const REPLAN_BACKSTOP_TICKS = 40;
const SENSE_EVERY_TICKS = 5;
const INSISTENCE_MARGIN = 0.05;
// A MovementCommand's forward and strafe signs, as azalea's walk directions.
const WALK_DIRECTIONS = {
  '1,0': 'forward', '-1,0': 'backward', '0,1': 'left', '0,-1': 'right', '1,1': 'forwardLeft', '1,-1': 'forwardRight',
  '-1,1': 'backwardLeft', '-1,-1': 'backwardRight', '0,0': 'none',
};

export class GoapBrain extends Archetype {
  static id = 'goap';
  static description = 'a GOAP brain: senses, picks the most insistent goal, plans actions, runs controllers';
  // target (x,y,z or x,z; targetX/targetY/targetZ): one fixed objective instead of wandering, planned for after
  // `planDelayMillis` (time for the world round the bot to load). Once the objective is reached, or its plan fails, the
  // bot leaves and its run ends (`finish`, on with a target); so it does after `timeoutMillis` if it never gets there.
  static defaults = { profile: 'default', homeRadius: 32, hostileRange: 16, scripts: [], planBudget: 256, target: null,
    finish: null, timeoutMillis: 300000, planDelayMillis: 2000 };

  // The run checks every bot's options before any joins: an unknown profile fails the run before a bot joins.
  static checkOptions(options) {
    brainProfile(options.profile ?? 'default');
    for (const name of Array.isArray(options.profiles) ? options.profiles : []) {
      brainProfile(name);
    }
  }

  async setup() {
    if (this.options.scripts && this.options.scripts.length > 0) {
      await loadScripts(this.options.scripts);
    }
    // The brain profile this bot got (`profiles` deals them round-robin), counted so a report shows which ran:
    // `<id>.profile.<name>` once per bot, and its plans and steps as `<id>.profile.<name>.plans/.step.<id>`. An unknown
    // name is an error (brainProfile throws).
    this.profileName = this.options.profile ?? 'default';
    const profile = brainProfile(this.profileName);
    this.domain = domain(profile, (detail) => this.problem('error', 'script: ' + detail));
    this.count('profile.' + this.profileName);
    this.countRegistered();
    this.blackboard = new Blackboard();
    this.intent = { objective: null, mineable: null };
    this.movement = new MovementCommand();
    this.movementApplied = false;
    this.context = new ControllerContext(this);
    this.target = pointOption(this.options, 'target');
    this.finishing = this.target !== null && this.options.finish !== false;
    this.startAt = this.target !== null ? Date.now() + Number(this.options.planDelayMillis) : 0;
    this.deadline = Date.now() + Number(this.options.timeoutMillis);
    this.forcedGoal = null;
    this.goal = null;
    this.steps = [];
    this.controller = null;
    this.controllerAction = null;
    this.lastPlanTick = 0;
    this.tickCount = 0;
    this.utility = null;
    brains.set(this.name, this);
    this.onTick = () => this.tick();
    this.client.on('tick', this.onTick);
  }

  // The domain built again from what scripts registered now, planned afresh (a script reload).
  applyDomain(failures = []) {
    for (const failure of failures) {
      this.problem('error', 'script: ' + failure);
    }
    this.stopController();
    const profile = BrainProfiles[this.profileName] ?? BrainProfiles.default;
    this.domain = domain(profile, (detail) => this.problem('error', 'script: ' + detail));
    this.utility = null;
    this.goal = null;
    this.steps = [];
    this.countRegistered();
    this.count('scripts.reloaded');
  }

  usePlayer(player) {
    if (this.client && this.onTick) {
      this.client.off('tick', this.onTick);
    }
    super.usePlayer(player);
    if (this.onTick) {
      this.client.on('tick', this.onTick);
    }
  }

  // What scripts gave this brain, one counter each (`goap.registered.action.flee`), so a report shows they loaded.
  countRegistered() {
    const domain = this.domain;
    for (const goal of domain.goals.values()) {
      if (goal.scripted) {
        this.count('registered.goal.' + goal.id);
      }
    }
    for (const action of domain.actions.values()) {
      if (action.scripted) {
        this.count('registered.action.' + action.id);
      }
    }
    for (const [id, controller] of domain.controllers) {
      if (controller.scripted) {
        this.count('registered.controller.' + id);
      }
    }
    for (const sensor of domain.sensors) {
      if (sensor.scripted) {
        this.count('registered.sensor.' + sensor.name);
      }
    }
    const idOf = (object) => (typeof object.id === 'function' ? String(object.id()) : object.constructor.name);
    for (const goal of domain.utilityGoals) {
      this.count('registered.utility.' + idOf(goal));
    }
  }

  sense() {
    const perception = this.perceive();
    // A fixed `target` is the objective for good. Else a fresh wander objective near home when the old one is reached:
    // a block within homeRadius of home on each axis, at the bot's height.
    if (this.target) {
      if (!this.intent.objective) {
        this.intent.objective = new Vec3(this.target.x, this.target.y ?? this.home.y, this.target.z);
      }
    } else if (!this.intent.objective || this.blackboard.has(Predicates.AT_OBJECTIVE)) {
      this.intent.objective = roamTarget(this, this.home, this.options.homeRadius);
      this.intent.arrivalRadius = null;
    }
    for (const sensor of this.domain.sensors) {
      try {
        sensor.sense(perception, this.context, this.blackboard);
        if (sensor.scripted) {
          this.count('scripted.sensor.' + sensor.name);
        }
      } catch (error) {
        this.problem('error', 'sensor ' + sensor.name + ': ' + error.message);
      }
    }
  }

  chooseGoal() {
    if (this.forcedGoal) {
      return this.domain.goals.get(this.forcedGoal) ?? null;
    }
    let best = null;
    let bestInsistence = 0;
    for (const goal of this.domain.goals.values()) {
      let insistence = 0;
      try {
        insistence = Number(goal.goal.insistence(this.blackboard)) || 0;
      } catch {
        insistence = 0;
      }
      goal.lastInsistence = insistence;
      if (insistence > bestInsistence && !satisfied(this.blackboard, goal)) {
        best = goal;
        bestInsistence = insistence;
      }
    }
    return best;
  }

  stopController() {
    if (this.controller) {
      try {
        this.controller.stop(this.context);
      } catch {
        // already stopped
      }
      if (this.controllerScripted) {
        this.releaseMovement();
      }
    }
    this.controller = null;
    this.controllerAction = null;
    this.controllerScripted = false;
  }

  // Plans for `goal`. A step that is running and that the new plan starts with again keeps running (a walk is not
  // cut off and begun again every backstop, or when its goal reads as met a block early); `restart` (the MCP tools:
  // a forced goal, a new objective) stops it whatever the plan.
  replan(goal, restart = false, reason = 'tool') {
    const running = this.controller !== null ? this.controllerAction : null;
    this.goal = goal;
    this.lastPlanTick = this.tickCount;
    this.planned = false;
    if (goal === null) {
      // Nothing else wants the bot: the running step may finish (a walk whose goal reads as met a block early
      // arrives instead of being cut off).
      if (restart) {
        this.stopRunning(running, reason);
      }
      this.steps = [];
      return;
    }
    if (goal.scripted) {
      this.count('scripted.goal.' + goal.id);
    }
    // The search's time on the machine's clock (a sprinted run's virtual clock stands still inside it).
    const started = native.machineNow();
    const found = plan(this.blackboard, goal, [...this.domain.actions.values()], this.options.planBudget);
    const millis = native.machineNow() - started;
    // The planner metrics (plan searches, failures and their times).
    native.recordPlan(millis, found !== null);
    this.count('plans');
    this.count('profile.' + this.profileName + '.plans');
    if (found === null) {
      this.count('no-plan');
      // A bot run to a fixed target ends when nothing plans there.
      if (this.finishing) {
        this.finish('no plan');
        return;
      }
      this.stopRunning(running, reason);
      this.steps = [];
      return;
    }
    this.planned = found.steps.length > 0;
    if (!restart && running !== null && found.steps.length > 0 && found.steps[0].id === running.id) {
      this.steps = found.steps.slice(1);
      return;
    }
    this.stopRunning(running, reason);
    this.steps = found.steps;
  }

  stopRunning(running, reason) {
    if (running !== null) {
      this.count('interrupted.' + reason + '.' + running.id);
    }
    this.stopController();
  }

  // Starts the next step's controller (built-in ones fresh, a scripted one the bot's own).
  startStep() {
    const action = this.steps.shift();
    const entry = this.domain.controllers.get(action.controller);
    if (!entry) {
      this.count('no-controller');
      return;
    }
    this.controller = entry.make();
    this.controllerAction = action;
    this.controllerScripted = entry.scripted;
    this.currentStep = action.id;
    this.count('step.' + action.id);
    this.count('profile.' + this.profileName + '.step.' + action.id);
    if (action.scripted) {
      this.count('scripted.step.' + action.id);
    }
    if (entry.scripted) {
      this.count('scripted.controller.' + action.controller);
    }
    this.actions++;
    this.movement.reset();
    try {
      this.controller.start(this.context);
    } catch (error) {
      this.problem('error', 'controller ' + action.controller + ' start: ' + error.message);
      this.stopController();
    }
  }

  tickController() {
    if (this.controllerScripted) {
      this.movement.reset();
    }
    let step;
    try {
      step = this.controller.tick(this.context);
    } catch (error) {
      this.problem('error', 'controller ' + (this.controllerAction?.controller ?? '?') + ': ' + error.message);
      step = ControllerStep.FAILED;
    }
    if (this.controllerScripted) {
      this.applyMovement();
    }
    const outcome = String(step ?? ControllerStep.RUNNING).toLowerCase();
    if (outcome === ControllerStep.DONE) {
      this.stopController();
    } else if (outcome === ControllerStep.FAILED) {
      const failed = this.controllerAction?.id ?? '?';
      this.count('failed.' + failed);
      this.stopController();
      this.steps = [];
      // A bot run to a fixed target ends when its plan fails.
      if (this.finishing) {
        this.finish('plan failed at ' + failed);
      }
    }
  }

  // A scripted controller moves the bot through ctx.movement (a MovementCommand): its yaw, forward and strafe keys,
  // jump, sprint and sneak, held for the tick.
  applyMovement() {
    const movement = this.movement;
    if (!movement.moving() && !movement.jump && !movement.sneak) {
      this.releaseMovement();
      return;
    }
    const client = this.client;
    client.setDirection(movement.yaw, client.direction().xRot);
    const forward = Math.sign(movement.forward);
    const strafe = Math.sign(movement.strafe);
    if (movement.sprint && forward > 0) {
      client.sprint(strafe > 0 ? 'forwardLeft' : strafe < 0 ? 'forwardRight' : 'forward');
    } else {
      client.walk(WALK_DIRECTIONS[forward + ',' + strafe]);
    }
    client.setJumping(movement.jump);
    client.setCrouching(movement.sneak);
    this.movementApplied = true;
  }

  releaseMovement() {
    if (!this.movementApplied) {
      return;
    }
    this.movementApplied = false;
    try {
      this.client.stopMoving();
      this.client.setJumping(false);
      this.client.setCrouching(false);
    } catch {
      // gone
    }
  }

  tick() {
    if (this.stopping || !this.domain || Date.now() < this.startAt) {
      return;
    }
    this.tickCount++;
    if (this.tickCount % SENSE_EVERY_TICKS === 0) {
      this.sense();
      // A fixed target's end: the objective reached, or the time up.
      if (this.finishing && (this.blackboard.has(Predicates.AT_OBJECTIVE) || Date.now() > this.deadline)) {
        this.finish(this.blackboard.has(Predicates.AT_OBJECTIVE) ? 'arrived' : 'timed out');
        return;
      }
      const candidate = this.chooseGoal();
      const current = this.goal;
      const goalMet = current !== null && satisfied(this.blackboard, current);
      const better = candidate !== null && (current === null || (candidate !== current && (candidate.lastInsistence ?? 0) > (current.lastInsistence ?? 0) + INSISTENCE_MARGIN));
      const broken = this.controllerAction !== null && !preconditionsHold(this.blackboard, this.controllerAction);
      const backstop = this.tickCount - this.lastPlanTick >= REPLAN_BACKSTOP_TICKS;
      // The plan ran out (its last step is done) but the goal still wants something: plan again now. (A goal with no
      // plan waits for the backstop.)
      const exhausted = current !== null && this.planned && this.controller === null && this.steps.length === 0;
      // goap.goal.<id>: a goal met, counted once each time it is.
      if (goalMet && this.metGoal !== current) {
        this.metGoal = current;
        this.count('goal.' + current.id);
      } else if (!goalMet) {
        this.metGoal = null;
      }
      if (goalMet || better || broken || backstop || exhausted || (current === null && candidate !== null)) {
        // goap.interrupted.<reason>.<step>: why a running step was stopped, when it was.
        const reason = goalMet ? 'goal-met' : better ? 'better' : broken ? 'broken' : backstop ? 'backstop' : exhausted ? 'exhausted' : 'new';
        this.replan(candidate, false, reason);
      }
    }
    if (this.controller === null && this.steps.length > 0) {
      this.startStep();
    }
    if (this.controller !== null) {
      this.tickController();
      return;
    }
    // Nothing to run: the utility goals get the bot.
    this.runUtilityGoals();
  }

  // When no GOAP goal wants anything, the scripted utility goal of highest utility (and off its cooldown) gets the bot:
  // started when it is picked, ticked until it answers something other than running, then stopped.
  runUtilityGoals() {
    const goals = this.domain.utilityGoals;
    if (goals.length === 0) {
      return;
    }
    const ctx = this.context;
    const now = native.now();
    let best = null;
    let bestUtility = 0;
    for (const goal of goals) {
      const cooldown = typeof goal.minCooldownMs === 'function' ? Number(goal.minCooldownMs()) : 0;
      if (goal.lastRun && now - goal.lastRun < cooldown) {
        continue;
      }
      if (typeof goal.applicable === 'function' && !goal.applicable(ctx)) {
        continue;
      }
      const utility = Number(goal.utility(ctx)) || 0;
      if (utility > bestUtility) {
        best = goal;
        bestUtility = utility;
      }
    }
    if (best === null) {
      return;
    }
    if (this.utility !== best) {
      this.utility = best;
      best.start?.(ctx);
    }
    const status = String(best.tick(ctx) ?? Status.COMPLETE).toLowerCase();
    if (status !== Status.RUNNING) {
      best.stop?.(ctx);
      best.lastRun = now;
      this.utility = null;
      this.count('utility.' + (typeof best.id === 'function' ? best.id() : best.constructor.name));
    }
  }

  async step() {
    // The brain runs on game ticks; the archetype loop only keeps the bot alive and counted.
    await this.pause(1000);
  }

  async teardown() {
    this.client.off('tick', this.onTick);
    this.stopController();
    brains.delete(this.name);
  }

  describe() {
    return {
      goal: this.goal ? this.goal.id : null,
      forcedGoal: this.forcedGoal,
      plan: this.steps.map((step) => step.id),
      step: this.controllerAction ? this.controllerAction.id : null,
      controller: this.controllerAction ? this.controllerAction.controller : null,
      objective: this.intent.objective ? { x: Math.round(this.intent.objective.x), z: Math.round(this.intent.objective.z) } : null,
    };
  }
}

// A GOAP brain whose home is a spot hashed from its name within `worldBorder` blocks of 0,0, so a crowd of bots spreads
// over the world; it wanders within `homeRadius` of it.
export class Autonomous extends GoapBrain {
  static id = 'autonomous';
  static description = 'a GOAP brain with the default profile, homed at a spot hashed from its name';
  static defaults = { ...GoapBrain.defaults, homeRadius: 128, worldBorder: 2500 };

  async setup() {
    const home = hashedHome(this.name, this.options.worldBorder);
    this.home = new Vec3(home.x + 0.5, this.player.position().y, home.z + 0.5);
    await super.setup();
  }
}

const brains = new Map();

// The MCP server's GOAP tools (bot_facts, bot_goals, ...): answers for a bot this runtime has, null otherwise.
globalThis.__azaleajs_goapTool = function (argument, replyId) {
  const { tool, input } = argument;
  const answer = (value) => native.reply(replyId, true, JSON.stringify(value === undefined ? null : value));
  if (tool === 'bot_predicates') {
    answer(PredicateRegistry.shared().names.slice().sort());
    return;
  }
  if (tool === 'script_goals') {
    answer(scriptedSummary());
    return;
  }
  const brain = brains.get(input.username);
  if (!brain) {
    // A goal-pursuing brain (azaleajs:pursuit: survival and its kind) answers bot_goals, bot_current, bot_set_goal
    // (with `params`), bot_clear_goal, bot_cancel and bot_facts.
    try {
      const value = pursuitTool(tool, input);
      if (value !== undefined) {
        answer(value);
        return;
      }
    } catch (failure) {
      native.reply(replyId, false, JSON.stringify(failure.message ?? String(failure)));
      return;
    }
    answer(null);
    return;
  }
  switch (tool) {
    case 'bot_facts':
      answer(brain.blackboard.toJson());
      return;
    case 'bot_goals':
      answer([...brain.domain.goals.values()].map((goal) => ({ id: goal.id, insistence: goal.lastInsistence ?? 0,
        satisfied: satisfied(brain.blackboard, goal), scripted: Boolean(goal.scripted), source: goal.source ?? 'built-in' })));
      return;
    case 'bot_actions':
      answer([...brain.domain.actions.values()].map((action) => {
        let cost = null;
        try {
          cost = action.action.cost(brain.blackboard);
        } catch {
          cost = null;
        }
        return { id: action.id, preconditions_met: preconditionsHold(brain.blackboard, action), cost, controller: action.controller,
          scripted: Boolean(action.scripted), source: action.source ?? 'built-in' };
      }));
      return;
    case 'bot_current':
      answer(brain.describe());
      return;
    case 'bot_set_goal':
      if (!brain.domain.goals.has(input.goal_id)) {
        native.reply(replyId, false, JSON.stringify('no goal ' + input.goal_id + '; bot_goals lists them'));
        return;
      }
      brain.forcedGoal = input.goal_id;
      brain.replan(brain.domain.goals.get(input.goal_id), true);
      answer(brain.describe());
      return;
    case 'bot_clear_goal':
      brain.forcedGoal = null;
      brain.replan(null, true);
      answer(brain.describe());
      return;
    case 'bot_path_to': {
      // The objective holds until reached: the board stops saying "at objective" (else the next sense would pick a
      // new wander objective over it).
      brain.forcedGoal = null;
      brain.intent.objective = new Vec3(Number(input.x), brain.player.position().y, Number(input.z));
      brain.intent.arrivalRadius = Number(input.arrival_radius ?? 1.5);
      const here = brain.player.position();
      brain.blackboard.set(Predicates.AT_OBJECTIVE, false);
      brain.blackboard.setFact(Facts.DIST_TO_OBJECTIVE, Math.hypot(here.x - input.x, here.z - input.z));
      brain.replan(brain.domain.goals.get('reach_objective') ?? null, true);
      answer(brain.describe());
      return;
    }
    case 'bot_cancel':
      brain.replan(null, true);
      brain.player.stop();
      answer(brain.describe());
      return;
    default:
      native.reply(replyId, false, JSON.stringify('no goap tool ' + tool));
  }
};

export { brains, domain as buildDomain, satisfied, preconditionsHold };
