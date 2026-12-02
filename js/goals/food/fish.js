// Fish: a rod made (sticks and string), open water found, `catches` things reeled in: fish mostly, now and then junk
// or treasure (a name tag, a saddle, a nautilus shell). Rain raises it (fish bite faster), as does water in sight.
// Covers Fishy Business and the fishing loot the need-tree can then use.
import { Goal, obtain, carried, explore } from 'azaleajs:goals';
import { fish, fishingSpot } from 'azaleajs:skills';
import { SCAN } from 'azaleajs:senses';
import { CLASS } from 'azaleajs:classes';

export class Fish extends Goal {
  static id = 'fish';
  static facet = 'food';
  static description = 'makes a fishing rod, finds open water and reels in `catches` things';
  static defaults = { catches: 3 };
  static advancement = 'husbandry/fishy_business';

  static covers() {
    return { advancement: ['husbandry/fishy_business'] };
  }

  done() {
    return (this.state.caught ?? 0) >= this.params.catches;
  }

  // Without a rod it has string to find first (a spider at night, a mineshaft's cobweb): less likely then.
  reachability(ctx) {
    return carried(ctx, 'fishing_rod') + carried(ctx, 'string') > 0 ? 1 : 0.3;
  }

  opportunity(perception) {
    let boost = 1;
    if (perception.raining) {
      boost += 1;
    }
    if (perception.counts && perception.counts[SCAN.COUNTS + CLASS.block.liquid] > 6) {
      boost += 1;
    }
    return boost;
  }

  async run(ctx) {
    if (carried(ctx, 'fishing_rod') === 0) {
      const rod = await obtain(ctx, 'fishing_rod', 1, { maxSteps: 20 });
      if (!rod.ok) {
        return rod;
      }
    }
    if (fishingSpot(ctx.player) === null) {
      return explore(ctx, { purpose: 'water' });
    }
    const result = await fish(ctx.player, { catches: this.params.catches - (this.state.caught ?? 0), timeoutMillis: 180000,
      stopping: () => ctx.stopping });
    const caught = Object.values(result.caught ?? {}).reduce((sum, count) => sum + count, 0);
    this.state.caught = (this.state.caught ?? 0) + caught;
    for (const item of Object.keys(result.caught ?? {})) {
      ctx.count('caught.' + item);
    }
    return caught > 0 ? { ok: true } : result;
  }
}
