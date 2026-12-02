// Hunt: kills `count` mobs of a class and tier ({ class: 'hostile', tier: [1, 4] }), its gear permitting; taken up,
// it settles on the members it will go for, favouring kinds no bot of the run has killed yet. Never one that
// explodes unless `explosive`. Covers killing every overworld mob of the classes it can be given, and Monster Hunter.
import { Goal, fight, explore } from 'azaleajs:goals';
import { classesNow } from 'azaleajs:classes';
import { gearTier, inClass } from 'azaleajs:tactics';

// Mobs of the other dimensions, and ones a stock world never spawns, are for later waves (or never).
const ELSEWHERE = new Set(['blaze', 'ghast', 'wither_skeleton', 'piglin', 'piglin_brute', 'hoglin', 'zoglin', 'strider',
  'magma_cube', 'zombified_piglin', 'shulker', 'endermite', 'ender_dragon', 'wither', 'happy_ghast', 'giant', 'illusioner',
  'elder_guardian', 'guardian', 'warden']);

export class Hunt extends Goal {
  static id = 'hunt';
  static facet = 'combat';
  static description = 'kills `count` mobs of a class and tier (or the `mob` named)';
  static defaults = { class: 'hostile', tier: [1, 5], mob: null, count: 1, explosive: false };

  static covers(data) {
    const kill = [];
    for (const className of ['hostile', 'neutral', 'friendly']) {
      for (const mob of data.classes.members('entity', className)) {
        if (!ELSEWHERE.has(mob)) {
          kill.push(mob);
        }
      }
    }
    return { kill, advancement: ['adventure/kill_a_mob', 'adventure/root'] };
  }

  static choose(params, ctx) {
    if (params.mob) {
      return { ...params, kinds: [params.mob] };
    }
    const table = classesNow();
    const members = table ? table.members('entity', params.class, params.tier).filter((mob) => !ELSEWHERE.has(mob)) : [];
    // Fewest kills by the run first; all of them are fair game.
    members.sort((a, b) => (ctx.shared.get('killed.' + a) ?? 0) - (ctx.shared.get('killed.' + b) ?? 0));
    return { ...params, kinds: members };
  }

  get label() {
    return this.id + ':' + (this.params.mob ?? this.params.class);
  }

  done() {
    return (this.state.kills ?? 0) >= this.params.count;
  }

  reachability(ctx) {
    // A bot with bare hands leaves hostiles alone more often.
    return this.params.class === 'hostile' && gearTier(ctx.player) === 0 ? 0.3 : 1;
  }

  opportunity(perception) {
    const list = this.params.class === 'hostile' ? perception.hostiles : perception.animals;
    return list.length > 0 ? 2 : 1;
  }

  async run(ctx) {
    const kinds = new Set(this.params.kinds ?? []);
    const target = ctx.player.nearestEntity((entity) => entity.alive !== false && kinds.has(entity.kind)
      && inClass(entity, { class: this.params.class, without: this.params.explosive ? [] : ['explodes'] }), 32);
    if (target === null) {
      return explore(ctx);
    }
    const result = await fight(ctx, target);
    if (result.ok) {
      this.state.kills = (this.state.kills ?? 0) + 1;
      ctx.count('killed.' + target.kind);
    }
    return result;
  }
}
