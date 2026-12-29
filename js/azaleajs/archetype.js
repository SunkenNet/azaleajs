// The base of every play style. A bot runs its archetype as:
//
//   await archetype.setup();                 once, after the player spawned
//   while (the run lasts and it is online) {
//     await archetype.step();                one decision: walk somewhere, open a menu, fight, ...
//   }
//   await archetype.teardown();              once, before it leaves (clean up what it built)
//
// A gamemode extends a premade archetype (or this class), overrides the steps it cares about and calls the verbs
// on this.player (azaleajs:player). Anything the player should never see goes through this.problem(...) or
// this.expect(...), which fail the run; this.count(...) and this.act(...) feed the report.
import { sleep } from 'azaleajs:player';

// A step that ends at once (a walk with no path from where the bot stands, nothing to do) is not repeated faster than
// this, so a stuck bot does not run the path finder in a tight loop; a step that walks or pauses takes longer anyway.
const MIN_STEP_MILLIS = 250;
const ERROR_BACKOFF_MILLIS = 1000;
const PERCEPTION_MILLIS = 150;
// `skill` is how quick and sure its reactions are (azaleajs:reactions): a reaction delay from about 580 ms (0) down to
// 80 ms (1), and a miss rate from 30 % down to none, so a crowd is not uniformly perfect.
export const TRAITS = ['aggression', 'courage', 'curiosity', 'sociability', 'greed', 'patience', 'skill'];

export function neutralTraits() {
  const traits = {};
  for (const trait of TRAITS) {
    traits[trait] = 0.5;
  }
  return traits;
}

export function clamp(value) {
  return Math.max(0, Math.min(1, value));
}

// The options an archetype runs with: its `defaults`; then, in a load run, its `loadDefaults` (endless, tick-paced
// play for load tests: a scenario with `load: true`, or the `load` option); then a Brain's or Mix's options for it;
// then the run's (the command line's and the scenario group's). `options.load` says which it is.
export function optionsFor(ArchetypeClass, run, entryOptions = {}) {
  const runOptions = run.options ?? {};
  const load = Boolean(runOptions.load ?? entryOptions.load ?? run.load ?? false);
  const loadDefaults = load ? (ArchetypeClass.loadDefaults ?? {}) : {};
  return { ...ArchetypeClass.defaults, ...loadDefaults, ...entryOptions, ...runOptions, load };
}

// A point given as an option, the ways a command line gives one: 'x,y,z' or 'x,z' (`-o target=10,64,-20`), [x, y, z],
// { x, y, z }, or separate `<name>X`, `<name>Y`, `<name>Z` (`-o anchorX=10 -o anchorZ=-20`). y is null
// when left out (a caller uses the bot's own height). Null when the option is not given; an error when it is malformed.
export function pointOption(options, name) {
  let value = options[name];
  if ((value === undefined || value === null) && (options[name + 'X'] !== undefined || options[name + 'Z'] !== undefined)) {
    value = { x: options[name + 'X'], y: options[name + 'Y'] ?? null, z: options[name + 'Z'] };
  }
  if (value === undefined || value === null || value === '') {
    return null;
  }
  let parts;
  if (typeof value === 'string') {
    parts = value.split(',').map((part) => part.trim());
  } else if (Array.isArray(value)) {
    parts = value;
  } else if (typeof value === 'object') {
    parts = [value.x, value.y ?? null, value.z];
  } else {
    parts = [];
  }
  if (parts.length === 2) {
    parts = [parts[0], null, parts[1]];
  }
  const number = (part) => (part === null || part === undefined || part === '' ? null : Number(part));
  const [x, y, z] = parts.map(number);
  if (parts.length !== 3 || !Number.isFinite(x) || !Number.isFinite(z) || (y !== null && !Number.isFinite(y))) {
    throw new Error('option ' + name + ' is not a point: ' + JSON.stringify(value) + " (give 'x,y,z' or 'x,z')");
  }
  return { x, y, z };
}

export class Archetype {

  static id = 'archetype';
  static description = 'does nothing; extend it';
  static defaults = {};
  // The defaults a load run adds on top of `defaults` (see optionsFor).
  static loadDefaults = {};

  constructor(player, run) {
    this.player = player;
    this.run = run;
    this.report = run.report;
    this.options = optionsFor(this.constructor, run);
    this.actions = 0;
    this.errors = 0;
    this.home = null;
    this.traits = neutralTraits();
    this.interrupted = false;
    this.perception = null;
  }

  get id() {
    return this.constructor.id;
  }

  // An archetype reads as its id where a string is wanted (a scenario's after() that sorts its bots' archetypes).
  toString() {
    return this.constructor.id;
  }

  get name() {
    return this.player.name;
  }

  // The player's azalea client (azaleajs:client), for anything the Player verbs leave out.
  get client() {
    return this.player.client;
  }

  // The player's mineflayer-shaped bot (player.bot, azaleajs:player's MineflayerBot), for archetypes written against
  // the mineflayer API.
  get bot() {
    return this.player.bot;
  }

  // True when the run ends, the player left, or a Brain took over for something more urgent; loops and pauses end.
  get stopping() {
    return this.run.stopping || !this.player.alive || this.interrupted;
  }

  get senses() {
    return this.player.senses;
  }

  async setup() {
  }

  async step() {
    await this.pause(1000);
  }

  async teardown() {
  }

  // Senses and the Brain (azaleajs:senses, azaleajs:brain).

  // What the bot notices right now: threats, friends, drops, NPCs, sounds, its health and hunger. Read fresh at most
  // a few times a second; the run's other bots count as friends.
  perceive() {
    if (this.perception === null || Date.now() - this.perception.at > PERCEPTION_MILLIS) {
      this.perception = this.senses.perceive(this._friends());
    }
    return this.perception;
  }

  // otherBots() to look at only: made anew when the run's names changed, not for every look around.
  _friends() {
    const version = this.run._namesVersion;
    if (version === undefined || this.otherBots !== Archetype.prototype.otherBots) {
      return this.otherBots();
    }
    if (this._friendsSet === undefined || this._friendsVersion !== version) {
      this._friendsVersion = version;
      this._friendsSet = this.otherBots();
    }
    return this._friendsSet;
  }

  // How much this archetype wants to run now, from 0 (not at all) to 1 (drop everything), when a Brain chooses
  // between its behaviours. `perception` is perceive(); this.traits the bot's personality (aggression, courage,
  // curiosity, sociability, greed, patience, skill, each 0 to 1). A plain archetype is always a little appealing (option
  // `utility`, 0.2 by default) so it fills the time when nothing asks for more; the premade ones score on what the
  // bot senses.
  utility(perception) {
    return this.options.utility ?? 0.2;
  }

  // The Brain switched to this archetype, or away from it.
  async enter() {
  }

  async leave() {
  }

  // The Brain wants the player for something more urgent: the current walk stops and pauses end early.
  interrupt() {
    this.interrupted = true;
    this.player.stop();
  }

  onMessage(text) {
  }

  onDeath() {
  }

  // Report.

  count(name, amount = 1) {
    this.report.count(this.id + '.' + name, amount);
  }

  problem(kind, detail) {
    this.errors++;
    this.report.problem(kind, this.name, detail);
  }

  // Runs text the player was shown outside chat (a menu title, an item name or lore line) through the run's checks.
  checkText(source, text) {
    this.run.checkText(this.name, source, text);
  }

  // The bot did what it was run for (a walk arrived, a plan ended, a squad's shelter stands): it leaves the server and
  // its summary ends with `reason`. A run whose bots have all finished or left ends (see run.rs).
  finish(reason = 'finished') {
    this.count('finished');
    if (typeof this.run.finish === 'function') {
      this.run.finish(reason);
    } else {
      this.player.quit();
    }
  }

  // The runner hands over a new player after a rejoin.
  usePlayer(player) {
    this.player = player;
  }

  // Records a problem of `kind` unless the condition holds; returns the condition.
  expect(condition, kind, detail) {
    if (!condition) {
      this.problem(kind, detail);
    }
    return Boolean(condition);
  }

  // Runs one named action: counted, timed, and a thrown error becomes an 'error' problem instead of ending the bot.
  async act(name, action) {
    const started = Date.now();
    this.actions++;
    this.count(name);
    try {
      const result = await action();
      this.report.time(this.id + '.' + name, Date.now() - started);
      return result;
    } catch (failure) {
      // An action the player's leaving cut short (a session ending, a rejoin, the run stopping) is not an error.
      if (this.player.alive && !this.stopping) {
        this.problem('error', name + ': ' + (failure.message ?? String(failure)));
      }
      return undefined;
    }
  }

  // Timing and chance.

  // Waits, cut short when the run stops.
  async pause(millis) {
    const until = Date.now() + millis;
    while (!this.stopping && Date.now() < until) {
      await sleep(Math.min(250, until - Date.now()));
    }
  }

  // A number in [0, 1): the bot's own seeded stream under --seed (azaleajs:random), else Math.random.
  random() {
    return this.run.random ? this.run.random() : Math.random();
  }

  async pauseBetween(minMillis, maxMillis) {
    await this.pause(minMillis + this.random() * (maxMillis - minMillis));
  }

  chance(probability) {
    return this.random() < probability;
  }

  pick(list) {
    return list[Math.floor(this.random() * list.length)];
  }

  // A key of `weights` ({ walk: 3, chat: 1 }) chosen in proportion to its weight.
  weighted(weights) {
    let total = 0;
    for (const key of Object.keys(weights)) {
      total += weights[key];
    }
    let roll = this.random() * total;
    for (const key of Object.keys(weights)) {
      roll -= weights[key];
      if (roll < 0) {
        return key;
      }
    }
    return Object.keys(weights)[0];
  }

  // What the run knows of one of its bots ({ archetype, index }: its archetype id and join order), or null.
  botInfo(name) {
    return typeof this.run.botInfo === 'function' ? this.run.botInfo(name) : null;
  }

  // The names of every bot in this run, so a fighter or follower can keep to its own kind.
  otherBots() {
    const names = new Set(this.run.botNames);
    names.delete(this.name);
    return names;
  }
}

// Runs the archetype until the run stops or the player leaves; never throws.
export async function runArchetype(archetype) {
  try {
    archetype.home = archetype.player.position();
    await archetype.setup();
  } catch (failure) {
    archetype.problem('error', 'setup: ' + (failure.message ?? String(failure)));
  }
  while (!archetype.run.stopping) {
    if (archetype.stopping) {
      // The player left: when it is coming back (a session's rejoin), carry on with the new one.
      if (!archetype.interrupted && !archetype.player.alive && archetype.run.rejoining) {
        await sleep(250);
        continue;
      }
      break;
    }
    const started = Date.now();
    try {
      await archetype.step();
    } catch (failure) {
      archetype.problem('error', 'step: ' + (failure.message ?? String(failure)));
      await archetype.pause(ERROR_BACKOFF_MILLIS);
    }
    const spent = Date.now() - started;
    if (spent < MIN_STEP_MILLIS) {
      await sleep(MIN_STEP_MILLIS - spent);
    }
  }
  if (archetype.player.alive) {
    try {
      await archetype.teardown();
    } catch (failure) {
      archetype.problem('error', 'teardown: ' + (failure.message ?? String(failure)));
    }
  }
}
