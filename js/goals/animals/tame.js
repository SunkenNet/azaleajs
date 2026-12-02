// Tame: an animal a player tames made its own: fed what tames it (a wolf bones, a cat fish, a parrot seeds) a try at a
// time, or ridden until it stops throwing the rider (a horse, a donkey, a llama). A class goal over the kinds that
// tame, the ones in sight first, then those the run has tamed least. Covers Best Friends Forever and taming each kind.
import { Goal, obtain, explore } from 'azaleajs:goals';
import { tame, tamingOf, adults, TAMING } from 'azaleajs:skills';
import { cheapestOf } from 'azaleajs:goals/animals/breed';

export class Tame extends Goal {
  static id = 'tame';
  static facet = 'animals';
  static description = 'tames an animal (`mob`, or a kind the run has tamed least): fed what tames it, or ridden';
  static defaults = { mob: null, legs: 4 };

  static covers() {
    return { breed: Object.keys(TAMING), advancement: ['husbandry/tame_an_animal', 'husbandry/whole_pack', 'husbandry/complete_catalogue'] };
  }

  static choose(params, ctx) {
    if (params.mob) {
      return params;
    }
    const kinds = Object.keys(TAMING);
    const near = new Set((ctx.perception?.animals ?? []).map((memory) => memory.entity?.kind).filter(Boolean));
    kinds.sort((a, b) => (near.has(b) - near.has(a)) || (ctx.shared.get('tamed.' + a) ?? 0) - (ctx.shared.get('tamed.' + b) ?? 0) || ctx.random() - 0.5);
    return { ...params, mob: kinds[0] };
  }

  get label() {
    return this.id + ':' + this.params.mob;
  }

  done() {
    return Boolean(this.state.tamed);
  }

  opportunity(perception) {
    return perception.animals.some((memory) => memory.entity?.kind === this.params.mob) ? 3 : 1;
  }

  async run(ctx) {
    if ((this.state.legs ?? 0) >= this.params.legs) {
      // Looked long enough round here: a failure (it is put aside), not done.
      this.state.legs = 0;
      return { ok: false, reason: 'none found in ' + this.params.legs + ' legs' };
    }
    const kind = this.params.mob;
    const wild = adults(ctx.player, kind, { maxDistance: 32, tamed: false })[0];
    if (!wild) {
      this.state.legs = (this.state.legs ?? 0) + 1;
      return explore(ctx, { purpose: 'animals' });
    }
    const how = tamingOf(kind);
    if (how.feed) {
      const food = cheapestOf(ctx, how.feed, 6);
      if (food === null) {
        return { ok: false, reason: 'nothing to tame a ' + kind + ' with' };
      }
      const got = await obtain(ctx, food.item, 6, { maxSteps: 20 });
      if (!got.ok) {
        return got;
      }
    }
    const result = await tame(ctx.player, wild, { stopping: () => ctx.stopping });
    if (result.ok) {
      this.state.tamed = true;
      ctx.count('tamed.' + kind);
      ctx.count('evidence.breed.' + kind);
      ctx.shared.increment('tamed.' + kind);
      return { ok: true, finished: true };
    }
    return result;
  }
}
