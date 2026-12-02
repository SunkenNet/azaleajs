// An archetype that decides what to do from what it senses, the way game AI like FEAR, SAIN (Tarkov) and ZERO Sievert
// does: a bot has many behaviours to choose from (wander, flee, hide, fight back, investigate a sound, eat, loot,
// follow a friend, click an NPC ...) and a personality, and keeps choosing between them as its senses change.
//
//   every thinkMillis:
//     perception = what it sees, hears, feels and remembers (senses.mjs)
//     score      = behaviour.utility(perception) × its weight (+ stickiness for the one already running)
//     the best score runs; one that beats the running behaviour by switchMargin interrupts it mid-walk
//
// The personality is seven traits from 0 to 1 (aggression, courage, curiosity, sociability, greed, patience, skill)
// that the behaviours read in their utility (skill sets how quick and sure its reactions are). Each bot of a run rolls its own around the brain's `personality` (± jitter), so
// twenty survivors are twenty slightly different players. A gamemode builds its own brain the same way:
//
//   export class CafeRegular extends Brain {
//     static id = 'cafe-regular';
//     static personality = { sociability: 0.8, aggression: 0.1 };
//     static behaviours = [{ archetype: Customer, weight: 2 }, { archetype: Wanderer }, { archetype: Flee }];
//   }
//
// Under all the behaviours run its reflexes (`static reactions`, azaleajs:reactions): a reaction that fires stops the
// running behaviour at once, runs, and the brain chooses again (a Pursuit picks its goal back up where it stopped).
// A brain with `static goals` gives them to its Pursuit behaviour (azaleajs:pursuit).
import { Archetype, TRAITS, clamp, optionsFor } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';
import { Reflexes } from 'azaleajs:reactions';

const NOISE = 0.03;
const STOP_WAIT_MILLIS = 5000;
const REACT_WAIT_MILLIS = 250;

// The number of items it carries (the stuck detector's sign of work).
function inventoryTotal(player) {
  let total = 0;
  try {
    for (const item of player.client.inventory().playerItems()) {
      total += item.count;
    }
  } catch {
    return -1;
  }
  return total;
}

export class Brain extends Archetype {

  static id = 'brain';
  static description = 'chooses between its behaviours by what it senses and its personality';
  static personality = {};
  static behaviours = [];
  // Reaction ids (or classes, or { reaction, options }); the option `reactions` replaces the list (`[]` turns them
  // off), `reactionOptions` ({ id: options }) tunes them.
  static reactions = [];
  // For a brain with a Pursuit behaviour: its weighted goals (see azaleajs:pursuit).
  static goals = null;
  static defaults = { thinkMillis: 250, switchMargin: 0.15, stickiness: 0.1, jitter: 0.15, traits: null, senses: null,
    reactions: null, reactionOptions: null, reactionThreshold: 0.5, stuckMillis: 120000, stuckBlocks: 4, stuckCheckMillis: 5000 };

  async setup() {
    this.traits = rollTraits(this.constructor.personality, this.options.jitter, this.options.traits, () => this.random());
    this.senses.configure(this.options.senses);
    this.behaviours = [];
    for (const entry of this.constructor.behaviours) {
      const behaviour = new entry.archetype(this.player, this.run);
      const goals = entry.archetype.takesGoals && this.constructor.goals && !entry.options?.goals ? { goals: this.constructor.goals } : {};
      behaviour.options = optionsFor(entry.archetype, this.run, { ...goals, ...entry.options });
      behaviour.brain = this;
      behaviour.home = this.home;
      behaviour.traits = this.traits;
      this.behaviours.push({ archetype: behaviour, weight: entry.weight ?? 1, startedAt: 0 });
      await behaviour.setup();
    }
    this.current = null;
    this.ownErrors = 0;
    this.alarm = null;
    const reactions = this.options.reactions ?? this.constructor.reactions;
    this.reflexes = null;
    if (Array.isArray(reactions) && reactions.length > 0) {
      this.reflexes = new Reflexes(this, reactions);
      await this.reflexes.setup();
    }
    this.describeTraits();
  }

  // A reflex wants the bot now: the think loop stops waiting.
  wake() {
    if (this.alarm !== null) {
      const ring = this.alarm.ring;
      this.alarm = null;
      ring();
    }
  }

  // Resolves at the next wake() (or never, until one).
  alarmed() {
    if (this.alarm === null) {
      let ring = null;
      const promise = new Promise((resolve) => {
        ring = resolve;
      });
      this.alarm = { promise, ring };
    }
    return this.alarm.promise;
  }

  // Runs a reflex whose delay is up: the running behaviour is stopped first (and given a moment to let go of the
  // controls). Resolves whether one ran.
  async react(behaviour, running = null) {
    if (this.reflexes === null || this.reflexes.due() === null) {
      return false;
    }
    if (behaviour !== null) {
      this.count('reacted.' + behaviour.archetype.id);
      behaviour.archetype.interrupt();
      if (running !== null) {
        await Promise.race([running, sleep(REACT_WAIT_MILLIS)]);
      }
    }
    await this.reflexes.runPending();
    // What it perceived before is stale now.
    this.perception = null;
    return true;
  }

  // Thinks: a fresh perception, and the reflexes look at it.
  think() {
    const perception = this.perceive();
    this.reflexes?.check(perception, null);
    this.watchProgress(perception);
    return perception;
  }

  // The stuck detector: a bot that goes `stuckMillis` without moving `stuckBlocks` or its inventory changing is counted
  // (`stuck.<state>`: the behaviour, and the goal and step a Pursuit is at then) and the behaviour is asked to let go (`unstick()`: a Pursuit puts the goal aside and chooses again).
  // Waiting that is the point (the night in its hole) is not stuck. Looked at every `stuckCheckMillis`.
  watchProgress(perception) {
    const now = Date.now();
    if (now < (this.stuckCheckAt ?? 0) || !perception.position || this.options.stuckMillis <= 0) {
      return;
    }
    this.stuckCheckAt = now + this.options.stuckCheckMillis;
    const behaviour = this.current?.archetype ?? null;
    const state = behaviour && typeof behaviour.describeState === 'function' ? behaviour.describeState()
      : { key: behaviour ? behaviour.id : 'nothing', idle: behaviour === null };
    const key = (behaviour ? behaviour.id : 'nothing') + ' ' + state.key;
    const items = inventoryTotal(this.player);
    const watch = this.progressWatch;
    // Changing its mind is no progress: a bot in a pit that tries one goal after another is stuck all the same.
    if (watch === undefined || watch.items !== items || state.idle
      || perception.position.distanceTo(watch.anchor) >= this.options.stuckBlocks) {
      this.progressWatch = { items, anchor: perception.position.clone(), since: now };
      return;
    }
    if (now - watch.since >= this.options.stuckMillis) {
      // Counted once per `stuckMillis` it stays so.
      watch.since = now;
      this.count('stuck');
      this.count('stuck.' + key.split(' ').slice(0, 3).join(' ').replace(/[^A-Za-z0-9_:.-]+/g, '_'));
      debug(this.name + ': stuck at ' + key + ' (no headway for ' + Math.round(this.options.stuckMillis / 1000) + ' s)');
      if (behaviour && typeof behaviour.unstick === 'function') {
        behaviour.unstick();
      } else if (behaviour) {
        behaviour.interrupt();
      }
    }
  }

  describeTraits() {
    const parts = [];
    for (const trait of TRAITS) {
      parts.push(trait + ' ' + this.traits[trait].toFixed(2));
    }
    debug(this.name + ' is ' + parts.join(', '));
  }

  problem(kind, detail) {
    this.ownErrors = (this.ownErrors ?? 0) + 1;
    super.problem(kind, detail);
  }

  async step() {
    const perception = this.think();
    if (this.reflexes !== null && this.reflexes.pending !== null) {
      await sleep(this.reflexes.untilDue());
      await this.react(null);
      return;
    }
    const choice = this.choose(perception);
    if (choice === null) {
      await this.pause(this.options.thinkMillis);
      return;
    }
    if (choice !== this.current) {
      await this.switchTo(choice);
    }
    await this.runCurrent();
    this.countBehaviours();
  }

  // The behaviour with the best score now, or null when none wants anything.
  choose(perception) {
    let best = null;
    let bestScore = 0;
    for (const behaviour of this.behaviours) {
      const score = this.score(behaviour, perception);
      if (score > bestScore) {
        best = behaviour;
        bestScore = score;
      }
    }
    if (best !== null) {
      best.score = bestScore;
    }
    return best;
  }

  score(behaviour, perception) {
    let utility = 0;
    try {
      utility = behaviour.archetype.utility(perception);
    } catch (failure) {
      this.problem('error', behaviour.archetype.id + ' utility: ' + (failure.message ?? String(failure)));
    }
    let score = clamp(utility) * behaviour.weight + this.random() * NOISE;
    if (behaviour === this.current) {
      score += this.options.stickiness;
    }
    return score;
  }

  async switchTo(behaviour) {
    const now = Date.now();
    if (this.current !== null) {
      this.report.time(this.id + '.' + this.current.archetype.id, now - this.current.startedAt);
      await this.safely('leave', () => this.current.archetype.leave());
    }
    debug(this.name + ': ' + (this.current ? this.current.archetype.id : 'nothing') + ' -> ' + behaviour.archetype.id
      + ' (' + behaviour.score.toFixed(2) + ', ' + summarise(this.perception) + ')');
    this.count('chose.' + behaviour.archetype.id);
    this.current = behaviour;
    behaviour.startedAt = now;
    this.player.stop();
    await this.safely('enter', () => behaviour.archetype.enter());
  }

  // Runs one step of the current behaviour, thinking again every thinkMillis while it runs; a behaviour that now
  // scores switchMargin above it interrupts it.
  async runCurrent() {
    const behaviour = this.current;
    let finished = false;
    const running = this.safely('step', () => behaviour.archetype.step()).then(() => {
      finished = true;
    });
    while (!finished) {
      const wait = this.reflexes === null ? this.options.thinkMillis : Math.min(this.options.thinkMillis, this.reflexes.untilDue());
      if (this.reflexes === null) {
        await Promise.race([running, sleep(wait)]);
      } else {
        await Promise.race([running, sleep(wait), this.alarmed()]);
      }
      if (finished) {
        break;
      }
      if (this.stopping) {
        behaviour.archetype.interrupt();
        break;
      }
      if (this.reflexes !== null && this.reflexes.pending !== null) {
        if (this.reflexes.due() === null) {
          continue;
        }
        await this.react(behaviour, running);
        break;
      }
      const better = this.choose(this.think());
      if (better !== null && better !== behaviour && better.score > this.score(behaviour, this.perception)
        + this.options.switchMargin) {
        this.count('interrupted.' + behaviour.archetype.id);
        behaviour.archetype.interrupt();
        break;
      }
    }
    await Promise.race([running, sleep(STOP_WAIT_MILLIS)]);
    behaviour.archetype.interrupted = false;
  }

  async safely(what, action) {
    try {
      await action();
    } catch (failure) {
      const id = this.current ? this.current.archetype.id : this.id;
      this.problem('error', id + ' ' + what + ': ' + (failure.message ?? String(failure)));
      await this.pause(1000);
    }
  }

  countBehaviours() {
    let actions = 0;
    let errors = this.ownErrors;
    for (const behaviour of this.behaviours) {
      actions += behaviour.archetype.actions;
      errors += behaviour.archetype.errors;
    }
    this.actions = actions;
    this.errors = errors;
  }

  // A rejoin gives every behaviour the new player too.
  usePlayer(player) {
    this.player = player;
    this.perception = null;
    this.reflexes?.usePlayer();
    for (const behaviour of this.behaviours) {
      behaviour.archetype.usePlayer(player);
      behaviour.archetype.perception = null;
    }
  }

  onMessage(text) {
    for (const behaviour of this.behaviours) {
      behaviour.archetype.onMessage(text);
    }
  }

  onDeath() {
    this.count('died');
    for (const behaviour of this.behaviours) {
      behaviour.archetype.onDeath();
    }
  }

  async teardown() {
    this.reflexes?.detach();
    if (this.current !== null) {
      this.report.time(this.id + '.' + this.current.archetype.id, Date.now() - this.current.startedAt);
    }
    for (const behaviour of this.behaviours) {
      await this.safely('teardown', () => behaviour.archetype.teardown());
    }
  }
}

// The personality of one bot: neutral 0.5, the brain's own values over it, a random nudge of ± jitter, and the
// scenario's exact `traits` last.
export function rollTraits(personality, jitter, exact, random = Math.random) {
  const traits = {};
  for (const trait of TRAITS) {
    let value = personality[trait] ?? 0.5;
    value += (random() * 2 - 1) * jitter;
    traits[trait] = clamp(value);
  }
  if (exact) {
    for (const trait of Object.keys(exact)) {
      traits[trait] = clamp(exact[trait]);
    }
  }
  return traits;
}

function summarise(perception) {
  if (!perception) {
    return 'no perception';
  }
  const parts = ['health ' + Math.round(perception.health)];
  if (perception.threat) {
    parts.push('threat ' + perception.threat.name + ' at ' + perception.threatDistance.toFixed(1));
  }
  if (perception.disturbance) {
    parts.push('heard ' + perception.disturbance.kind + ' ' + perception.disturbance.source);
  }
  if (perception.mention) {
    parts.push('mentioned');
  }
  return parts.join(', ');
}

// AZALEAJS_BOTS_DEBUG=1 prints every personality and every change of mind.
function debug(line) {
  if (process.env.AZALEAJS_BOTS_DEBUG) {
    console.log('[brain] ' + line);
  }
}
