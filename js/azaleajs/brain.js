// An archetype that decides what to do from what it senses, the way game AI like FEAR, SAIN (Tarkov) and ZERO Sievert
// does: a bot has many behaviours to choose from (wander, flee, hide, fight back, investigate a sound, eat, loot,
// follow a friend, click an NPC ...) and a personality, and keeps choosing between them as its senses change.
//
//   every thinkMillis:
//     perception = what it sees, hears, feels and remembers (senses.mjs)
//     score      = behaviour.utility(perception) × its weight (+ stickiness for the one already running)
//     the best score runs; one that beats the running behaviour by switchMargin interrupts it mid-walk
//
// The personality is six traits from 0 to 1 (aggression, courage, curiosity, sociability, greed, patience) that the
// behaviours read in their utility. Each bot of a run rolls its own around the brain's `personality` (± jitter), so
// twenty survivors are twenty slightly different players. A gamemode builds its own brain the same way:
//
//   export class CafeRegular extends Brain {
//     static id = 'cafe-regular';
//     static personality = { sociability: 0.8, aggression: 0.1 };
//     static behaviours = [{ archetype: Customer, weight: 2 }, { archetype: Wanderer }, { archetype: Flee }];
//   }
import { Archetype, TRAITS, clamp, optionsFor } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';

const NOISE = 0.03;
const STOP_WAIT_MILLIS = 5000;

export class Brain extends Archetype {

  static id = 'brain';
  static description = 'chooses between its behaviours by what it senses and its personality';
  static personality = {};
  static behaviours = [];
  static defaults = { thinkMillis: 250, switchMargin: 0.15, stickiness: 0.1, jitter: 0.15, traits: null, senses: null };

  async setup() {
    this.traits = rollTraits(this.constructor.personality, this.options.jitter, this.options.traits, () => this.random());
    this.senses.configure(this.options.senses);
    this.behaviours = [];
    for (const entry of this.constructor.behaviours) {
      const behaviour = new entry.archetype(this.player, this.run);
      behaviour.options = optionsFor(entry.archetype, this.run, entry.options);
      behaviour.home = this.home;
      behaviour.traits = this.traits;
      this.behaviours.push({ archetype: behaviour, weight: entry.weight ?? 1, startedAt: 0 });
      await behaviour.setup();
    }
    this.current = null;
    this.ownErrors = 0;
    this.describeTraits();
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
    const choice = this.choose(this.perceive());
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
      await Promise.race([running, sleep(this.options.thinkMillis)]);
      if (finished) {
        break;
      }
      if (this.stopping) {
        behaviour.archetype.interrupt();
        break;
      }
      const better = this.choose(this.perceive());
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
