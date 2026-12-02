// Reactions: what a bot does this second, under whatever it was doing. A goal says what a bot wants; a reaction
// takes over for a moment when its senses say so (a hissing creeper, lava at its feet, no air left) and hands back,
// and the goal goes on where it stopped.
//
//   export class Lava extends Reaction {
//     static id = 'lava';
//     static description = 'gets out of lava and away from it';
//     trigger(perception, event) { return perception.inLava ? 1 : 0; }   // how urgent, 0 (not at all) to 1
//     async run(ctx) { ... }                                             // one short thing; ctx.stopping ends it early
//   }
//
// A Brain lists the reactions it has (`static reactions = ['explosive', { reaction: 'lava', options: {...} }]`, ids
// found in js/reactions/ and each --scripts folder's reactions/, a later file with the same id winning, or classes).
// Its Reflexes check them on every think, on the client events a reaction names in `static events` (at once, not at
// the next think), and on every game tick while one says it is `armed` (falling, burning, in lava): the most urgent
// one over `threshold` runs, after the bot's reaction delay, unless the bot misses it (the `skill` trait: 580 ms and a
// 30 % miss rate at 0, 80 ms and none at 1). Each one fired is counted (`<archetype>.reaction.<id>`).
import { sleep } from 'azaleajs:player';
import { loadReactions } from 'azaleajs:load';
import { Vec3 } from 'azaleajs:vec3';

const RUN_LIMIT_MILLIS = 10000;
const MISS_RETRY_MILLIS = 300;
const REFRACTORY_MILLIS = 300;

export class Reaction {
  static id = 'reaction';
  static description = 'does nothing; extend it';
  static defaults = {};
  // Client events that wake the reflexes for this reaction between thinks ('sound', 'damageEvent', 'blockUpdate').
  static events = [];

  constructor(archetype, options = {}) {
    this.archetype = archetype;
    this.options = { ...this.constructor.defaults, ...options };
    this.firedAt = 0;
    this.doneAt = 0;
  }

  get id() {
    return this.constructor.id;
  }

  get player() {
    return this.archetype.player;
  }

  get client() {
    return this.archetype.player.client;
  }

  get traits() {
    return this.archetype.traits;
  }

  // How urgent it is now, 0 to 1. `event` is { name, data } when an event woke the reflexes, else null.
  trigger(perception, event) {
    return 0;
  }

  // Whether to look at it every game tick (while something is happening fast: falling, burning).
  armed(perception) {
    return false;
  }

  async run(ctx) {
  }
}

// The delay before a reaction and whether it is missed, from the `skill` trait (0 to 1) and a random draw.
export function reactionDelay(skill, random = Math.random) {
  const base = 80 + (1 - skill) * 500;
  return Math.round(base * (0.75 + random() * 0.5));
}

export function missChance(skill) {
  return Math.max(0, (1 - skill) * 0.3);
}

// The heading (azalea's yRot, degrees: 0 south, 90 west) from `from` to `to` on the ground.
export function headingTo(from, to) {
  return (Math.atan2(-(to.x - from.x), to.z - from.z) * 180) / Math.PI;
}

// Runs from a point for `millis` on the keys (sprinting, jumping what is in the way): no path search, which a reflex
// cannot wait for.
export async function runFrom(player, point, millis, sprint = true) {
  const here = player.position();
  const away = new Vec3(here.x * 2 - point.x, here.y, here.z * 2 - point.z);
  const client = player.client;
  client.stopPathfinding?.(true);
  client.setDirection(headingTo(here, away), 0);
  client.setJumping?.(false);
  await player.walkStraight(headingTo(here, away), millis, sprint);
}

// The reflexes of one archetype (a Brain): its reactions, checked on thinks, events and armed ticks.
export class Reflexes {
  constructor(archetype, entries) {
    this.archetype = archetype;
    this.entries = entries;
    this.reactions = [];
    this.pending = null;
    this.running = null;
    this.missedUntil = new Map();
    this.armedTicks = false;
    this.listeners = [];
    this.threshold = archetype.options.reactionThreshold ?? 0.5;
    this.fired = 0;
  }

  // Resolves the entries (ids, classes, { reaction, options }) into reactions and starts listening.
  async setup() {
    const known = await loadReactions();
    for (const entry of this.entries) {
      const spec = typeof entry === 'object' && entry !== null && !isClass(entry) ? entry : { reaction: entry };
      const Class = typeof spec.reaction === 'string' ? known.get(spec.reaction) : spec.reaction;
      if (!Class) {
        this.archetype.problem('error', 'no reaction ' + spec.reaction);
        continue;
      }
      const overrides = this.archetype.options.reactionOptions?.[Class.id] ?? {};
      this.reactions.push(new Class(this.archetype, { ...(spec.options ?? {}), ...overrides }));
    }
    this.attach();
  }

  // Listens on the player's client: the events the reactions name, and ticks.
  attach() {
    this.detach();
    const client = this.archetype.player.client;
    if (!client || typeof client.on !== 'function') {
      return;
    }
    const names = new Set();
    for (const reaction of this.reactions) {
      for (const name of reaction.constructor.events ?? []) {
        names.add(name);
      }
    }
    for (const name of names) {
      const listener = (data) => this.onEvent(name, data);
      client.on(name, listener);
      this.listeners.push([client, name, listener]);
    }
    const onTick = () => this.onTick();
    client.on('tick', onTick);
    this.listeners.push([client, 'tick', onTick]);
  }

  detach() {
    for (const [client, name, listener] of this.listeners) {
      client.off(name, listener);
    }
    this.listeners = [];
  }

  onEvent(name, data) {
    const perception = this.archetype.perception;
    if (perception === null || this.archetype.stopping) {
      return;
    }
    this.check(perception, { name, data });
  }

  // Armed: a quick look at the body every tick (no sight, no scan).
  onTick() {
    if (!this.armedTicks || this.running !== null || this.archetype.stopping) {
      return;
    }
    const perception = this.archetype.perception;
    if (perception === null) {
      return;
    }
    this.archetype.senses.refreshBody?.(perception);
    this.check(perception, null);
  }

  // Looks at every reaction; the most urgent one over the threshold becomes pending (after the reaction delay), and
  // the Brain is woken to run it. Resolves nothing; cheap enough for every tick.
  check(perception, event) {
    let best = null;
    let bestUrgency = this.threshold;
    let armed = false;
    const now = Date.now();
    for (const reaction of this.reactions) {
      let urgency = 0;
      try {
        urgency = reaction.trigger(perception, event) || 0;
        armed = armed || Boolean(reaction.armed(perception));
      } catch (failure) {
        this.archetype.problem('error', reaction.id + ' trigger: ' + (failure.message ?? String(failure)));
        continue;
      }
      // Not again straight after it ran (the perception it ran on is stale), nor while it is missed.
      if (urgency > bestUrgency && now >= (this.missedUntil.get(reaction.id) ?? 0) && now >= reaction.doneAt + REFRACTORY_MILLIS) {
        best = reaction;
        bestUrgency = urgency;
      }
    }
    this.armedTicks = armed;
    if (best === null) {
      return null;
    }
    if (this.running !== null && (this.running.reaction === best || this.running.urgency >= bestUrgency)) {
      return null;
    }
    if (this.pending !== null && this.pending.urgency >= bestUrgency) {
      return this.pending;
    }
    const skill = this.archetype.traits.skill ?? 0.5;
    const random = () => this.archetype.random();
    if (random() < missChance(skill)) {
      this.missedUntil.set(best.id, now + MISS_RETRY_MILLIS);
      this.archetype.count('reaction-missed.' + best.id);
      return null;
    }
    this.pending = { reaction: best, urgency: bestUrgency, event, dueAt: now + reactionDelay(skill, random) };
    this.archetype.wake?.();
    return this.pending;
  }

  // The pending reaction once its delay is up, else null.
  due() {
    return this.pending !== null && Date.now() >= this.pending.dueAt ? this.pending : null;
  }

  // Millis until the pending reaction is due (Infinity when none).
  untilDue() {
    return this.pending === null ? Infinity : Math.max(0, this.pending.dueAt - Date.now());
  }

  // Runs the pending reaction (the Brain has already stopped whatever was running). Resolves when it is done.
  async runPending() {
    const pending = this.pending;
    this.pending = null;
    if (pending === null) {
      return;
    }
    const { reaction, event } = pending;
    this.running = pending;
    reaction.firedAt = Date.now();
    this.fired++;
    this.archetype.count('reaction.' + reaction.id);
    const archetype = this.archetype;
    const until = Date.now() + (reaction.options.limitMillis ?? RUN_LIMIT_MILLIS);
    const ctx = {
      archetype,
      player: archetype.player,
      client: archetype.player.client,
      perception: archetype.perception,
      event,
      reaction,
      get stopping() {
        return archetype.run.stopping || !archetype.player.alive || Date.now() > until;
      },
      // A fresh perception (sight, scan) for a reaction that checks how it is going.
      perceive: () => {
        archetype.perception = null;
        return archetype.perceive();
      },
      count: (name) => archetype.count('reaction.' + reaction.id + '.' + name),
    };
    try {
      await Promise.race([reaction.run(ctx), sleep(Math.max(0, until - Date.now()) + 500)]);
    } catch (failure) {
      if (archetype.player.alive && !archetype.run.stopping) {
        archetype.problem('error', reaction.id + ' run: ' + (failure.message ?? String(failure)));
      }
    } finally {
      this.running = null;
      reaction.doneAt = Date.now();
      archetype.player.stop?.();
    }
  }

  // A rejoin: the new client's events.
  usePlayer() {
    this.pending = null;
    this.attach();
  }
}

function isClass(value) {
  return typeof value === 'function';
}
