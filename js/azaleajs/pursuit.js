// Pursuit: the behaviour that holds a bot's goals (azaleajs:goals) and works through them, one at a time. Inside a
// Brain it is one behaviour among the tactics (flee, fight, eat ...) with the reflexes under all of them, so hunger or
// a creeper interrupts the goal and the goal picks up where it stopped, its needs looked at again.
//
// An archetype only sets how likely each goal is: a weighted list,
//
//   static goals = [
//     { facet: 'story', weight: 10 },                                   // every goal of a facet
//     { goal: 'obtain', weight: 2, params: { item: 'bread', count: 8 } },  // one goal, with parameters
//     { goal: 'hunt', weight: 1, params: { class: 'hostile', tier: [1, 4] } },  // a class goal: a member is picked
//     { goal: 'trade', weight: 1, params: { after: 6 } },               // once the story's first six stages are done
//     { rest: 0.05 },                                                   // every other goal there is
//   ];
//
// `rest` (option `rest`, 0.02 when the list has none) gives every goal no entry names a small weight, so across a
// crowd every goal is tried. Options override the list: `goalWeights` ({ id: weight }), `goalParams` ({ id: params }),
// or flat `-o <id>.weight=3 -o <id>.<param>=value` on the command line.
//
// The next goal is drawn in proportion to weight x reachability x opportunity (what it perceives: animals in sight
// raise food, dusk raises the night). Story goals (`stage`) come in order. A goal kept failing is put aside for a
// while; one that is done is counted (`<archetype>.goal-done.<label>`) and shared (`goal.done.<label>` in the run's
// key/value store, so a class goal can favour members no bot has done yet). Progress (home, bed, shelter, stations,
// chests, done goals) lives on the Pursuit, which survives rejoins.

import { Archetype } from 'azaleajs:archetype';
import { loadGoals } from 'azaleajs:load';
import { describePlan, planObtain } from 'azaleajs:obtain';
import { plannerWorld, noteBiome } from 'azaleajs:goals';
import { native } from 'azaleajs:runtime';

const COOL_MILLIS = 3 * 60 * 1000;
const FAILS_BEFORE_COOLING = 3;
const URGENT_CHECK_MILLIS = 2000;
// A goal the stuck detector caught is put aside this long.
const STUCK_COOL_MILLIS = 2 * 60 * 1000;
const BIOME_MILLIS = 5000;

// The pursuits of this runtime by bot name (the MCP's bot_goals and friends).
export const pursuits = new Map();

// Turns a goal list into entries: [{ id, Goal, weight, params, rest }]. `known` is Map id -> class.
export function expandGoals(list, known, options = {}) {
  const entries = [];
  const listed = new Set();
  let rest = null;
  for (const item of list ?? []) {
    if (item.rest !== undefined) {
      rest = Number(item.rest);
      continue;
    }
    if (item.goal !== undefined) {
      // An id, or the goal class itself.
      const Goal = typeof item.goal === 'function' ? item.goal : known.get(item.goal);
      if (!Goal) {
        throw new Error('no goal ' + item.goal + ' (goals: ' + [...known.keys()].sort().join(', ') + ')');
      }
      entries.push({ id: Goal.id, Goal, weight: item.weight ?? 1, params: { ...(item.params ?? {}) }, rest: false });
      listed.add(Goal.id);
      continue;
    }
    if (item.facet !== undefined) {
      for (const Goal of known.values()) {
        if (Goal.facet === item.facet && !listed.has(Goal.id)) {
          entries.push({ id: Goal.id, Goal, weight: item.weight ?? 1, params: { ...(item.params ?? {}) }, rest: false });
          listed.add(Goal.id);
        }
      }
    }
  }
  rest = Number(options.rest ?? rest ?? 0.02);
  for (const Goal of known.values()) {
    if (!listed.has(Goal.id) && rest > 0) {
      entries.push({ id: Goal.id, Goal, weight: rest, params: {}, rest: true });
    }
  }
  // The run's options win.
  for (const entry of entries) {
    const weight = options.goalWeights?.[entry.id] ?? options[entry.id + '.weight'];
    if (weight !== undefined) {
      entry.weight = Number(weight);
    }
    Object.assign(entry.params, options.goalParams?.[entry.id] ?? {});
    for (const key of Object.keys(options)) {
      if (key.startsWith(entry.id + '.') && key !== entry.id + '.weight') {
        entry.params[key.slice(entry.id.length + 1)] = parseValue(options[key]);
      }
    }
  }
  return entries;
}

// A command-line value: numbers and booleans as such, 'a,b' as a list, JSON when it looks like it.
function parseValue(value) {
  if (typeof value !== 'string') {
    return value;
  }
  if (/^[[{]/.test(value)) {
    try {
      return JSON.parse(value);
    } catch {
      return value;
    }
  }
  if (value === 'true' || value === 'false') {
    return value === 'true';
  }
  if (value !== '' && Number.isFinite(Number(value))) {
    return Number(value);
  }
  return value.includes(',') ? value.split(',').map(parseValue) : value;
}

// The score of an entry now: weight x reachability x opportunity, 0 when it is done, cooling off, or a later story
// stage. `goal` is the entry's goal object.
export function scoreEntry(entry, ctx, perception, stagesDone) {
  const goal = entry.instance;
  if (entry.coolUntil && Date.now() < entry.coolUntil) {
    return 0;
  }
  const stage = goal.params.stage ?? goal.constructor.stage ?? 0;
  if (stage > 0 && stage > stagesDone + 1) {
    return 0;
  }
  // A goal for after the story's first stages (`after`: the stages done before it is taken up).
  if ((goal.params.after ?? 0) > stagesDone) {
    return 0;
  }
  if (goal.done(ctx)) {
    return 0;
  }
  const reach = Math.max(0, Math.min(1, goal.reachability(ctx)));
  const opportunity = Math.max(1, goal.opportunity(perception, ctx) || 1);
  // An open story stage is what the story is about: it outweighs the rest of the list.
  const storyBoost = stage > 0 ? 1 : 0.5;
  return entry.weight * reach * opportunity * storyBoost;
}

export class Pursuit extends Archetype {
  static id = 'pursuit';
  static description = 'works through weighted goals, picking the next by weight, reachability and opportunity';
  // A Brain gives its `static goals` to this behaviour (azaleajs:brain).
  static takesGoals = true;
  static defaults = { goals: [{ rest: 1 }], rest: undefined, utility: 0.35, goalMillis: 12 * 60 * 1000, goalWeights: null,
    goalParams: null };

  async setup() {
    // Progress survives a rejoin (this object is kept); a fresh one starts empty.
    this.progress = this.progress ?? {
      home: null, bed: null, shelter: null, stations: {}, chests: [], done: new Set(), failures: new Map(),
      deaths: 0, slept: 0, log: [], furthest: 0, startedAt: Date.now(), stageAt: {},
    };
    this.known = await loadGoals();
    this.entries = expandGoals(this.options.goals, this.known, this.options);
    for (const entry of this.entries) {
      entry.instance = new entry.Goal(entry.params);
      entry.fails = 0;
      entry.coolUntil = 0;
    }
    this.current = null;
    this.forced = null;
    this.preempted = null;
    this.resumeAfter = null;
    this.ctx = this.makeContext();
    pursuits.set(this.name, this);
  }

  makeContext() {
    const pursuit = this;
    return {
      archetype: this,
      get brain() {
        return pursuit.brain ?? null;
      },
      get player() {
        return pursuit.player;
      },
      get client() {
        return pursuit.player.client;
      },
      get senses() {
        return pursuit.player.senses;
      },
      get perception() {
        return pursuit.perceive();
      },
      get stopping() {
        return pursuit.stopping;
      },
      get progress() {
        return pursuit.progress;
      },
      get options() {
        return pursuit.options;
      },
      without: null,
      current: null,
      count: (name) => pursuit.count(name),
      log: (line) => pursuit.log(line),
      random: () => pursuit.random(),
      shared: {
        get: (key) => JSON.parse(native.kvGet('goal.' + key)),
        set: (key, value) => native.kvSet('goal.' + key, JSON.stringify(value)),
        increment: (key) => native.kvIncrement('goal.' + key),
      },
      // The crafting table and furnace nearest it, remembered as its stations.
      noteStations: () => pursuit.noteStations(),
    };
  }

  log(line) {
    const stamped = new Date().toISOString().slice(11, 19) + ' ' + line;
    this.progress.log.push(stamped);
    if (this.progress.log.length > 40) {
      this.progress.log.shift();
    }
    if (process.env.AZALEAJS_BOTS_DEBUG) {
      console.log('[pursuit] ' + this.name + ': ' + stamped);
    }
  }

  noteStations() {
    for (const station of ['crafting_table', 'furnace']) {
      try {
        const [found] = this.player.client.world().findBlocks([station], { maxDistance: 8, count: 1 });
        if (found) {
          this.progress.stations[station] = { x: found.x, y: found.y, z: found.z };
        }
      } catch {
        // not in a world
      }
    }
  }

  // An urgent goal under way (the night in its hole) holds the bot against the curious and the bold tactics (a noise
  // to look into, a zombie to fight); fleeing still wins.
  utility(perception) {
    this.checkUrgent(perception);
    const base = this.options.utility ?? 0.35;
    return this.current !== null && this.current.Goal.urgent ? Math.max(base, this.options.urgentUtility ?? 0.6) : base;
  }

  // An urgent goal (`static urgent`, the night) that became reachable breaks into the running goal: looked at every
  // URGENT_CHECK_MILLIS from the Brain's think. The running goal is picked up again after it.
  checkUrgent(perception) {
    const now = Date.now();
    if (now < (this.urgentCheckAt ?? 0) || this.forced !== null || !this.entries || !perception) {
      return;
    }
    this.urgentCheckAt = now + URGENT_CHECK_MILLIS;
    if (this.current !== null && this.current.Goal.urgent) {
      return;
    }
    for (const entry of this.entries) {
      if (!entry.Goal.urgent || entry === this.current || entry === this.preempted) {
        continue;
      }
      let score = 0;
      try {
        score = scoreEntry(entry, this.ctx, perception, this.stagesDone(true));
      } catch {
        score = 0;
      }
      if (score > 0) {
        this.preempted = entry;
        this.log('urgent ' + entry.instance.label + (this.current ? ' (breaks into ' + this.current.instance.label + ')' : ''));
        this.count('urgent.' + entry.id);
        if (this.current !== null) {
          this.resumeAfter = this.current;
          this.interrupt();
        }
        return;
      }
    }
  }

  // What it is doing, for the Brain's stuck detector: the goal and the step of it, and whether waiting is the point
  // (an urgent goal such as the night, sitting it out).
  describeState() {
    if (this.current === null) {
      return { key: 'choosing', idle: false };
    }
    return { key: this.current.instance.label + (this.ctx.current ? ' ' + this.ctx.current : ''), idle: Boolean(this.current.Goal.urgent) };
  }

  // The Brain saw no progress in this state for too long: the goal is put aside for a while and another chosen.
  unstick() {
    const entry = this.current;
    if (entry === null) {
      return;
    }
    entry.coolUntil = Date.now() + STUCK_COOL_MILLIS;
    entry.fails = 0;
    // The next walk out looks for a way out first (azaleajs:goals' explore: dig through or up).
    this.progress.trapped = true;
    this.log('stuck at ' + entry.instance.label + (this.ctx.current ? ' ' + this.ctx.current : '') + ': put aside');
    this.current = null;
    if (this.forced === entry) {
      this.forced = null;
    }
    this.interrupt();
  }

  // How many story stages are done, in order (the last done one of an unbroken run). A `soft` stage (food: there may
  // be no animals round here) does not break the run when a later one is done, and with `gate` (for choosing) not
  // while it is put aside (failed, cooling) either.
  stagesDone(gate = false) {
    const stages = new Map();
    const now = Date.now();
    for (const entry of this.entries) {
      const stage = entry.instance.params.stage ?? entry.Goal.stage ?? 0;
      if (stage > 0) {
        const done = entry.instance.done(this.ctx);
        const soft = entry.instance.params.soft === true;
        const known = stages.get(stage) ?? { done: true, skippable: true };
        known.done = known.done && done;
        known.skippable = known.skippable && (done || (soft && (!gate || entry.coolUntil > now)));
        stages.set(stage, known);
      }
    }
    let count = 0;
    for (const stage of [...stages.keys()].sort((a, b) => a - b)) {
      const { done, skippable } = stages.get(stage);
      if (done) {
        count = stage;
        continue;
      }
      if (!skippable) {
        break;
      }
      // Passed over: for choosing, the stages after it are open; for the furthest, only once one after it is done.
      if (gate) {
        count = stage;
      }
    }
    return count;
  }

  // The next goal: drawn in proportion to its score; null when nothing scores.
  choose() {
    if (this.forced !== null) {
      return this.forced;
    }
    const perception = this.perception ?? this.perceive();
    const stagesDone = this.stagesDone(true);
    let total = 0;
    const scores = [];
    for (const entry of this.entries) {
      let score = 0;
      try {
        score = scoreEntry(entry, this.ctx, perception, stagesDone);
      } catch (failure) {
        this.problem('error', entry.id + ' score: ' + (failure.message ?? String(failure)));
      }
      entry.score = score;
      scores.push(score);
      total += score;
    }
    if (total <= 0) {
      return null;
    }
    let roll = this.random() * total;
    for (let index = 0; index < this.entries.length; index++) {
      roll -= scores[index];
      if (roll < 0) {
        return this.entries[index];
      }
    }
    return this.entries[this.entries.length - 1];
  }

  // Takes up a goal: a class goal settles on a member each time.
  begin(next) {
    const params = next.Goal.choose({ ...next.params }, this.ctx);
    next.instance = new next.Goal(params);
    next.startedAt = Date.now();
    next.turns = 0;
    this.ctx.current = null;
    this.log('goal ' + next.instance.label + (next.rest ? ' (rest)' : ''));
    this.count('goal.' + next.id);
    this.current = next;
  }

  async step() {
    // Where it is: a new biome is noted as it goes (every few seconds, one engine call).
    if (Date.now() >= (this.biomeAt ?? 0)) {
      this.biomeAt = Date.now() + BIOME_MILLIS;
      noteBiome(this.ctx);
    }
    if (this.preempted !== null) {
      const next = this.preempted;
      this.preempted = null;
      if (next !== this.current) {
        this.begin(next);
      }
    } else if (this.current === null || this.current.instance.done(this.ctx) || Date.now() - this.current.startedAt > this.options.goalMillis) {
      const next = this.choose();
      if (next === null) {
        await this.pause(1000);
        return;
      }
      if (next !== this.current) {
        this.begin(next);
      }
    }
    const entry = this.current;
    const goal = entry.instance;
    let result;
    try {
      result = await goal.run(this.ctx);
    } catch (failure) {
      result = { ok: false, reason: 'error: ' + (failure.message ?? String(failure)) };
      if (this.player.alive && !this.run.stopping) {
        this.problem('error', goal.label + ': ' + (failure.message ?? String(failure)));
      }
    }
    result = result ?? { ok: goal.done(this.ctx) };
    if (result.reason === 'stopped' || (this.stopping && !result.ok)) {
      // Interrupted: picked up again next time.
      return;
    }
    if (goal.done(this.ctx) || (result.ok && result.finished)) {
      this.finishGoal(entry, goal);
      return;
    }
    // A goal that went on without getting there (a hunt that found nothing to hunt) gets a few turns, then the
    // choice is made again; a story stage keeps the bot until it is done or fails.
    entry.turns = (entry.turns ?? 0) + 1;
    const staged = (goal.params.stage ?? entry.Goal.stage ?? 0) > 0;
    if (result.ok && !staged && entry.turns >= (goal.params.turns ?? 3) && this.forced !== entry) {
      entry.turns = 0;
      this.current = null;
      return;
    }
    if (!result.ok) {
      entry.fails++;
      this.count('goal-failed.' + entry.id);
      this.log(goal.label + ' failed: ' + (result.reason ?? '?'));
      if (entry.fails >= FAILS_BEFORE_COOLING) {
        entry.fails = 0;
        entry.coolUntil = Date.now() + COOL_MILLIS;
        this.current = null;
        if (this.forced === entry) {
          this.forced = null;
        }
      }
      await this.pause(500);
    }
  }

  // The furthest story stage it reached (kept through deaths: the tools it lost do not undo it), and when each was
  // first reached: `<archetype>.stage-minute.<stage>.<minute>` (a histogram over the crowd for the time to each stage).
  noteStages() {
    const done = this.stagesDone();
    const progress = this.progress;
    while ((progress.furthest ?? 0) < done) {
      progress.furthest = (progress.furthest ?? 0) + 1;
      const millis = Date.now() - (progress.startedAt ?? Date.now());
      progress.stageAt[progress.furthest] = millis;
      this.count('stage-minute.' + progress.furthest + '.' + Math.floor(millis / 60000));
    }
    return progress.furthest;
  }

  finishGoal(entry, goal) {
    const label = goal.label;
    if (!this.progress.done.has(label)) {
      this.progress.done.add(label);
      this.count('goal-done.' + label);
      native.kvIncrement('goal.done.' + label);
      this.log('done ' + label);
    }
    this.noteStages();
    entry.fails = 0;
    this.current = null;
    if (this.forced === entry) {
      this.forced = null;
    }
    // The goal an urgent one broke into goes on where it stopped.
    if (entry.Goal.urgent && this.resumeAfter !== null) {
      const resumed = this.resumeAfter;
      this.resumeAfter = null;
      if (!resumed.instance.done(this.ctx) && !(resumed.coolUntil > Date.now())) {
        resumed.startedAt = Date.now();
        this.current = resumed;
        this.log('back to ' + resumed.instance.label);
      }
    }
  }

  onDeath() {
    this.progress.deaths++;
    // Where it died, and what of: its things lie there for five minutes (the `recover` goal goes back for them).
    try {
      const here = this.player.position();
      this.progress.deathPoint = { x: here.x, y: here.y, z: here.z, at: Date.now(), message: this.player.lastDeathMessage ?? '' };
    } catch {
      this.progress.deathPoint = null;
    }
  }

  async teardown() {
    pursuits.delete(this.name);
  }

  // --- the MCP's view (bot_goals, bot_current, bot_set_goal, bot_clear_goal) -------------------------------------

  describeGoals() {
    const perception = this.perception;
    const stagesDone = this.stagesDone();
    return this.entries.map((entry) => {
      let score = 0;
      try {
        score = scoreEntry(entry, this.ctx, perception, stagesDone);
      } catch {
        score = 0;
      }
      return { id: entry.id, facet: entry.Goal.facet, weight: entry.weight, params: entry.instance.params, rest: entry.rest,
        done: safe(() => entry.instance.done(this.ctx), false), score: Math.round(score * 1000) / 1000,
        coolingFor: entry.coolUntil > Date.now() ? Math.round((entry.coolUntil - Date.now()) / 1000) : 0,
        source: entry.source ?? 'bundled' };
    });
  }

  describe() {
    const entry = this.current;
    let plan = null;
    if (entry && entry.instance.params.item) {
      try {
        plan = describePlan(planObtain(entry.instance.params.item, entry.instance.params.count ?? 1, plannerWorld(this.ctx)));
      } catch {
        plan = null;
      }
    }
    return {
      goal: entry ? entry.instance.label : null,
      forced: this.forced ? this.forced.instance.label : null,
      params: entry ? entry.instance.params : null,
      step: this.ctx.current,
      plan,
      progress: { home: this.progress.home, bed: this.progress.bed, shelter: this.progress.shelter ? this.progress.shelter.position : null,
        stations: this.progress.stations, done: [...this.progress.done], deaths: this.progress.deaths },
      log: this.progress.log.slice(-12),
    };
  }

  // Forces a goal (with parameters) until it is done or fails for good; replaces the running one.
  force(id, params = {}) {
    const Goal = this.known.get(id);
    if (!Goal) {
      throw new Error('no goal ' + id + '; bot_goals lists them');
    }
    const entry = { id, Goal, weight: 1, params, rest: false, fails: 0, coolUntil: 0 };
    entry.instance = new Goal(Goal.choose({ ...Goal.defaults, ...params }, this.ctx));
    entry.startedAt = Date.now();
    this.forced = entry;
    this.current = entry;
    this.interrupt();
    this.log('forced ' + entry.instance.label);
  }

  clearForced() {
    this.forced = null;
    if (this.current && !this.entries.includes(this.current)) {
      this.current = null;
    }
    this.interrupt();
  }
}

function safe(read, fallback) {
  try {
    return read();
  } catch {
    return fallback;
  }
}

// The MCP's goal tools for a pursuit brain (called from azaleajs:goap's tool dispatch): an answer, or undefined when
// this runtime has no such bot.
export function pursuitTool(tool, input) {
  const pursuit = pursuits.get(input.username);
  if (!pursuit) {
    return undefined;
  }
  switch (tool) {
    case 'bot_goals':
      return pursuit.describeGoals();
    case 'bot_current':
      return pursuit.describe();
    case 'bot_set_goal': {
      let params = input.params ?? {};
      if (typeof params === 'string') {
        params = JSON.parse(params);
      }
      pursuit.force(input.goal_id, params);
      return pursuit.describe();
    }
    case 'bot_clear_goal':
      pursuit.clearForced();
      return pursuit.describe();
    case 'bot_cancel':
      pursuit.clearForced();
      pursuit.current = null;
      return pursuit.describe();
    case 'bot_facts':
      return { perception: summary(pursuit.perception), progress: pursuit.describe().progress };
    default:
      return undefined;
  }
}

function summary(perception) {
  if (!perception) {
    return null;
  }
  return {
    health: perception.health, food: perception.food, light: perception.light, hazards: perception.hazards,
    threat: perception.threat ? { name: perception.threat.name, class: perception.threat.class, tier: perception.threat.tier, distance: perception.threat.distance } : null,
    hostiles: perception.hostiles.length, animals: perception.animals.length, isDay: perception.isDay, places: perception.places.size,
  };
}
