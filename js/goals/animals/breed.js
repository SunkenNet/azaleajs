// Breed: two adults of a kind that breeds, fed what breeds them (the `<kind>_food` item tag; golden carrots for a
// horse), make a baby. A class goal: taken up, it settles on a kind, the ones near it first among those the run has
// bred least, so the crowd breeds every kind there is. Kinds that breed only tamed (a wolf, a cat, a horse) are tamed
// first. Covers breeding every overworld mob that breeds, The Parrots and the Bats, and Two by Two.
import { Goal, obtain, carried, explore, plannerWorld } from 'azaleajs:goals';
import { planObtain } from 'azaleajs:obtain';
import { classesNow, FLAG } from 'azaleajs:classes';
import { registry } from 'azaleajs:registry';
import { breed, breedFood, needsTaming, tame, adults, tamingOf } from 'azaleajs:skills';

// Kinds of the other dimensions (nether wave), and one only an egg found in the ruins gives.
const ELSEWHERE = new Set(['strider', 'hoglin', 'happy_ghast', 'sniffer']);
// Kinds that are tamed, never bred (the tame goal's).
const TAMED_ONLY = new Set(['parrot', 'nautilus']);

export function breedable() {
  const table = classesNow();
  if (table === null) {
    return [];
  }
  return registry().entities.map((entity) => entity.name).filter((name) => (table.entityRecord(name) & FLAG.entity.breeds) && !ELSEWHERE.has(name) && !TAMED_ONLY.has(name)
    && breedFood(name).length > 0);
}

// The cheapest of a kind's foods to come by from here, or null.
export function cheapestOf(ctx, items, count) {
  const world = plannerWorld(ctx);
  let best = null;
  for (const item of items.slice(0, 8)) {
    if (carried(ctx, item) >= count) {
      return { item, cost: 0 };
    }
    const plan = planObtain(item, count, { ...world, have: new Map(world.have), stations: { ...world.stations } });
    if (Number.isFinite(plan.cost) && (best === null || plan.cost < best.cost)) {
      best = { item, cost: plan.cost };
    }
  }
  return best;
}

export class Breed extends Goal {
  static id = 'breed';
  static facet = 'animals';
  static description = 'feeds two adults of a kind so they breed (`mob`, or a kind the run has bred least)';
  static defaults = { mob: null, legs: 4 };

  static covers() {
    return { breed: breedable(), advancement: ['husbandry/breed_an_animal', 'husbandry/bred_all_animals'] };
  }

  static choose(params, ctx) {
    if (params.mob) {
      return params;
    }
    const kinds = breedable();
    const near = new Set((ctx.perception?.animals ?? []).map((memory) => memory.entity?.kind).filter(Boolean));
    kinds.sort((a, b) => (near.has(b) - near.has(a)) || (ctx.shared.get('bred.' + a) ?? 0) - (ctx.shared.get('bred.' + b) ?? 0) || ctx.random() - 0.5);
    // Of the first few, one whose food it has a way to (wheat for a sheep wants a field first).
    const fed = kinds.slice(0, 6).find((kind) => cheapestOf(ctx, breedFood(kind), 2) !== null);
    return { ...params, mob: fed ?? kinds[0] ?? 'cow' };
  }

  get label() {
    return this.id + ':' + this.params.mob;
  }

  done() {
    return Boolean(this.state.bred);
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
    const player = ctx.player;
    const tamed = needsTaming(kind);
    const pair = adults(player, kind, { maxDistance: 32, tamed: tamed ? true : null });
    if (pair.length < 2) {
      if (tamed && tamingOf(kind)) {
        // Two of its own first.
        const wild = adults(player, kind, { maxDistance: 32, tamed: false })[0];
        if (wild) {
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
          const result = await tame(player, wild, { stopping: () => ctx.stopping });
          if (result.ok) {
            ctx.count('tamed.' + kind);
            ctx.count('evidence.breed.' + kind);
          }
          return result;
        }
      }
      this.state.legs = (this.state.legs ?? 0) + 1;
      return explore(ctx, { purpose: 'animals' });
    }
    const food = cheapestOf(ctx, breedFood(kind), 2);
    if (food === null) {
      return { ok: false, reason: 'no way to food for a ' + kind };
    }
    if (carried(ctx, food.item) < 2) {
      const got = await obtain(ctx, food.item, 2, { maxSteps: 30 });
      if (!got.ok) {
        return got;
      }
    }
    const result = await breed(player, kind, { maxDistance: 32, stopping: () => ctx.stopping });
    if (result.ok) {
      this.state.bred = true;
      ctx.count('bred.' + kind);
      ctx.count('evidence.breed.' + kind);
      ctx.shared.increment('bred.' + kind);
      return { ok: true, finished: true };
    }
    return result;
  }
}
