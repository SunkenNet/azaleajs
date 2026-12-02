// Chest: a chest at home (eight planks), the surplus put in when it is home or its pack is nearly full (what it does
// not keep on it: the stone it dug, ores, finds), and after a death what the chest holds of a kit (tools, weapon,
// armour, food, blocks) taken out again; the need-tree takes from it like any known chest. A player's first base.
import { Goal, obtain, carried, homeChest, stashSurplus, restock, freeSlots, noteChest } from 'azaleajs:goals';
import { putDown, contents } from 'azaleajs:skills';
import { counts } from 'azaleajs:skills/common';

const NEAR = 24;

export class Chest extends Goal {
  static id = 'chest';
  static facet = 'base';
  static description = 'keeps a chest at home: stores the surplus, takes its kit back out after a death';
  static defaults = { freeSlots: 6 };

  // A kit it lost (no pickaxe, no sword: a death) that the chest could give back.
  short(ctx) {
    const chest = homeChest(ctx);
    if (!chest) {
      return false;
    }
    const have = counts(ctx.player);
    const lost = ![...have.keys()].some((item) => item.endsWith('_pickaxe'));
    return lost && Object.keys(chest.items ?? {}).some((item) => /_(pickaxe|sword|axe)$|_ingot$|^cobblestone$/.test(item));
  }

  full(ctx) {
    return freeSlots(ctx) < this.params.freeSlots;
  }

  done(ctx) {
    const chest = homeChest(ctx);
    if (!chest) {
      return false;
    }
    return !this.full(ctx) && !this.short(ctx) && !(this.state.visit && ctx.player.distanceTo(chest.position) < NEAR);
  }

  reachability(ctx) {
    return ctx.progress.home ? 1 : 0;
  }

  // A full pack, or a death: the chest is what helps.
  opportunity(perception, ctx) {
    return this.full(ctx) || this.short(ctx) ? 6 : 1;
  }

  async run(ctx) {
    const player = ctx.player;
    let chest = homeChest(ctx);
    if (chest && player.blockAt(chest.position) && !/chest|barrel/.test(player.blockAt(chest.position).kind) && player.distanceTo(chest.position) < 32) {
      // Gone: another one.
      ctx.progress.chests = (ctx.progress.chests ?? []).filter((known) => known !== chest);
      chest = null;
    }
    if (!chest) {
      if (carried(ctx, 'chest') === 0) {
        const got = await obtain(ctx, 'chest', 1, { maxSteps: 20 });
        if (!got.ok) {
          return got;
        }
      }
      const home = ctx.progress.home;
      if (player.distanceTo(home) > 6) {
        await player.goto(home, 2, 90000);
      }
      const at = await putDown(player, 'chest');
      if (at === null) {
        return { ok: false, reason: 'nowhere to put the chest' };
      }
      chest = { position: { x: at.x, y: at.y, z: at.z }, items: {}, home: true };
      ctx.progress.chests = [...(ctx.progress.chests ?? []), chest];
      ctx.count('chest-placed');
    }
    if (player.distanceTo(chest.position) > 4) {
      await player.goto(chest.position, 2, 90000);
    }
    if (!chest.read) {
      // What is in it (a chest put down by another life of this bot, or the record lost).
      const inside = await contents(player, chest.position);
      if (inside !== null) {
        chest.items = inside;
        chest.read = true;
      }
    }
    if (this.short(ctx)) {
      const result = await restock(ctx);
      ctx.log('restocked from the home chest: ' + Object.entries(result.moved ?? {}).map(([item, count]) => item + ' x' + count).join(', '));
    }
    await stashSurplus(ctx);
    noteChest(ctx, chest.position, {}, 1);
    this.state.visit = false;
    return { ok: true, finished: true };
  }
}
