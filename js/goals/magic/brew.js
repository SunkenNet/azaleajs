// Brew: a brewing stand (a village cleric's, or one made from a blaze rod and cobblestone), water bottles filled at
// water, an ingredient on top and blaze powder to burn: nether wart first (an awkward potion), then what makes it a
// potion. Blaze rods and nether wart are the nether's, so in the overworld only a bot that has them (a later wave's,
// or loot) gets here: reachable only while it carries blaze powder or rods.
import { Goal, obtain, carried } from 'azaleajs:goals';
import { brew, fillFrom, putDown } from 'azaleajs:skills';

export class Brew extends Goal {
  static id = 'brew';
  static facet = 'magic';
  static description = 'brews potions on a brewing stand: water bottles, nether wart, then an effect ingredient';
  static defaults = { ingredient: 'nether_wart', bottles: 3 };

  done() {
    return Boolean(this.state.brewed);
  }

  reachability(ctx) {
    return carried(ctx, 'blaze_powder') + carried(ctx, 'blaze_rod') > 0 && carried(ctx, this.params.ingredient) > 0 ? 1 : 0;
  }

  async run(ctx) {
    const player = ctx.player;
    if (carried(ctx, 'blaze_powder') === 0) {
      const got = await obtain(ctx, 'blaze_powder', 1, { maxSteps: 4 });
      if (!got.ok) {
        return got;
      }
    }
    if (player.client.world().findBlocks(['brewing_stand'], { maxDistance: 24, count: 1 }).length === 0) {
      const got = await obtain(ctx, 'brewing_stand', 1, { maxSteps: 20 });
      if (!got.ok || (await putDown(player, 'brewing_stand')) === null) {
        return got.ok ? { ok: false, reason: 'nowhere to put the stand' } : got;
      }
    }
    while (carried(ctx, 'potion') < this.params.bottles && !ctx.stopping) {
      if (carried(ctx, 'glass_bottle') === 0) {
        const got = await obtain(ctx, 'glass_bottle', this.params.bottles, { maxSteps: 20 });
        if (!got.ok) {
          return got;
        }
      }
      const filled = await fillFrom(player, 'water', 'glass_bottle');
      if (!filled.ok) {
        return filled;
      }
    }
    const result = await brew(player, this.params.ingredient, { bottles: 'potion' });
    if (result.ok) {
      this.state.brewed = true;
      ctx.count('brewed');
      return { ok: true, finished: true };
    }
    return result;
  }
}
