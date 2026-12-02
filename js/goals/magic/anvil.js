// Anvil: the work blocks that mend and name: two worn tools of a kind combined into one (a player's way to mend before
// Mending) on an anvil when one is near and it has the levels, else on a grindstone (no levels; the cheap one to make:
// sticks, a stone slab, planks), or a name tag named on an anvil. It uses a station it finds (a village weaponsmith's
// grindstone) or makes one.
import { Goal, obtain, carried } from 'azaleajs:goals';
import { anvil, grindstone, putDown } from 'azaleajs:skills';
import { counts } from 'azaleajs:skills/common';

export class Anvil extends Goal {
  static id = 'anvil';
  static facet = 'magic';
  static description = 'mends two worn tools into one on an anvil, or names an item; else uses a grindstone';
  static defaults = {};

  done() {
    return Boolean(this.state.used);
  }

  // Two of a tool kind (mended into one: on an anvil when one is near, else the grindstone, which needs no levels),
  // or a name tag to name: { station, item, with, name }.
  job(ctx) {
    const have = counts(ctx.player);
    const near = (kinds) => {
      try {
        return ctx.player.client.world().findBlocks(kinds, { maxDistance: 24, count: 1 }).length > 0;
      } catch {
        return false;
      }
    };
    for (const [item, count] of have) {
      if (count >= 2 && /_(pickaxe|sword|axe|shovel|hoe)$/.test(item)) {
        const anvilNear = near(['anvil', 'chipped_anvil', 'damaged_anvil']) && ctx.client.experience().level >= 2;
        return { station: anvilNear ? 'anvil' : 'grindstone', item, with: item };
      }
    }
    if (ctx.client.experience().level >= 1 && have.get('name_tag')) {
      return { station: 'anvil', item: 'name_tag', name: ctx.player.name };
    }
    return null;
  }

  reachability(ctx) {
    return this.job(ctx) === null ? 0 : 1;
  }

  async run(ctx) {
    const job = this.job(ctx);
    const player = ctx.player;
    const kinds = job.station === 'anvil' ? ['anvil', 'chipped_anvil', 'damaged_anvil'] : ['grindstone'];
    if (player.client.world().findBlocks(kinds, { maxDistance: 24, count: 1 }).length === 0) {
      if (carried(ctx, job.station) === 0) {
        const got = await obtain(ctx, job.station, 1, { maxSteps: 40 });
        if (!got.ok) {
          return got;
        }
      }
      if ((await putDown(player, job.station).catch(() => null)) === null) {
        return { ok: false, reason: 'nowhere to put the ' + job.station };
      }
    }
    const result = job.station === 'anvil' ? await anvil(player, job.item, { with: job.with, name: job.name })
      : await grindstone(player, job.item, { with: job.with });
    if (result.ok) {
      this.state.used = true;
      ctx.count('used.' + job.station);
      return { ok: true, finished: true };
    }
    return result;
  }
}
