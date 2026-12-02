// Enchant: an enchanting table at home (a book, two diamonds and four obsidian, which the need-tree gets: obsidian is
// dug with a diamond pickaxe where lava met water), lapis beside it, and the best tool or weapon it carries (else a
// book) enchanted with the dearest offer its levels buy. Bookshelves round the table (books from paper and leather)
// make the offers dearer when it has `shelves` to spare. Covers Enchanter.
import { Goal, obtain, carried, bestCarried } from 'azaleajs:goals';
import { enchant, putDown } from 'azaleajs:skills';
import { classesNow, FLAG } from 'azaleajs:classes';
import { counts } from 'azaleajs:skills/common';

export class Enchant extends Goal {
  static id = 'enchant';
  static facet = 'magic';
  static description = 'gets an enchanting table and lapis, and enchants the best tool or weapon it carries';
  static defaults = { lapis: 3, minLevel: 1, shelves: 0 };
  static advancement = 'story/enchant_item';

  static covers() {
    return { advancement: ['story/enchant_item'] };
  }

  done() {
    return Boolean(this.state.enchanted);
  }

  // Levels are what it pays with: none, and it waits.
  reachability(ctx) {
    return ctx.client.experience().level >= this.params.minLevel ? 1 : 0.1;
  }

  // The item to enchant: the best enchantable tool or weapon it carries (not one enchanted already), else a book.
  target(ctx) {
    const table = classesNow();
    let best = null;
    for (const [item] of counts(ctx.player)) {
      if (table && (table.itemRecord(item) & FLAG.item.enchantable) && /_(pickaxe|sword|axe|shovel|helmet|chestplate|leggings|boots)$|^bow$/.test(item)) {
        const tier = (table.itemRecord(item) >> 4) & 0xf;
        if (best === null || tier > best.tier) {
          best = { item, tier };
        }
      }
    }
    return best?.item ?? 'book';
  }

  async run(ctx) {
    const player = ctx.player;
    for (const [item, count] of [['enchanting_table', 1], ['lapis_lazuli', this.params.lapis]]) {
      const near = item === 'enchanting_table' && player.client.world().findBlocks(['enchanting_table'], { maxDistance: 24, count: 1 }).length > 0;
      if (!near && carried(ctx, item) < count) {
        const got = await obtain(ctx, item, count, { maxSteps: 60 });
        if (!got.ok) {
          return got;
        }
      }
    }
    if (player.client.world().findBlocks(['enchanting_table'], { maxDistance: 24, count: 1 }).length === 0) {
      if (ctx.progress.home && player.distanceTo(ctx.progress.home) > 12) {
        await player.goto(ctx.progress.home, 3, 90000);
      }
      if ((await putDown(player, 'enchanting_table')) === null) {
        return { ok: false, reason: 'nowhere to put the table' };
      }
    }
    const item = this.target(ctx);
    if (carried(ctx, item) === 0) {
      const got = await obtain(ctx, item, 1, { maxSteps: 20 });
      if (!got.ok) {
        return got;
      }
    }
    const result = await enchant(player, item);
    if (result.ok) {
      this.state.enchanted = true;
      ctx.count('enchanted');
      ctx.log('enchanted ' + item + ' (offer ' + result.offer.slot + ', ' + result.offer.cost + ' levels)');
      return { ok: true, finished: true };
    }
    return result;
  }
}
