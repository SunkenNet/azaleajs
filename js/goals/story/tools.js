// Tools: carries a pickaxe and a sword (`kit`) of a material tier ('wooden', 'stone', 'iron', 'diamond') or better,
// made from nothing by the need-tree. Three story stages of the survival bot are this goal with different tiers.
import { Goal, obtain, carried } from 'azaleajs:goals';

const TIERS = ['wooden', 'stone', 'iron', 'diamond', 'netherite'];

export class Tools extends Goal {
  static id = 'tools';
  static facet = 'story';
  static description = 'carries a pickaxe and a sword (the `kit`) of `tier` or better';
  static defaults = { tier: 'wooden', kit: ['pickaxe', 'sword'] };

  // The kit pieces it lacks at this tier or better.
  missing(ctx) {
    const from = Math.max(0, TIERS.indexOf(this.params.tier));
    const kit = Array.isArray(this.params.kit) ? this.params.kit : [this.params.kit];
    return kit.filter((piece) => !TIERS.slice(from).some((tier) => carried(ctx, tier + '_' + piece) > 0));
  }

  done(ctx) {
    return this.missing(ctx).length === 0;
  }

  // Exposed ore of the tier's metal in sight (iron is resource tier 4) makes the next tier look easy.
  opportunity(perception) {
    const metal = { iron: 4, diamond: 8 }[this.params.tier];
    if (!metal || !perception.places || !perception.position) {
      return 1;
    }
    const ore = perception.places.nearest('resource', perception.position, { minTier: metal, maxTier: metal });
    return ore !== null && ore.distance < 24 ? 3 : 1;
  }

  async run(ctx) {
    for (const piece of this.missing(ctx)) {
      const result = await obtain(ctx, this.params.tier + '_' + piece, 1);
      if (!result.ok) {
        return result;
      }
    }
    return { ok: this.done(ctx) };
  }
}
