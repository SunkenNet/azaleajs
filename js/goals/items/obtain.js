// Obtain: has `count` of an item, by whatever way is cheapest from what the bot has and sees (the need-tree of
// azaleajs:obtain: recipes, drops, smelting, mobs, known chests). With a class instead of an item ({ class: 'food',
// tier: [5, 8] }) it settles on one member each time it is taken up, favouring items no bot of the run has obtained
// yet. It covers every item the need-tree can make from nothing in the overworld, and the advancements that are only
// about having such an item (Stone Age, Acquire Hardware, Isn't It Iron Pick ...).
import { Goal, obtain, carried, obtainable, advancementItems } from 'azaleajs:goals';
import { reachableItems } from 'azaleajs:obtain';
import { classesNow } from 'azaleajs:classes';

const PICK_CLASSES = ['tool', 'weapon', 'armour', 'food', 'block', 'material', 'utility'];

export class Obtain extends Goal {
  static id = 'obtain';
  static facet = 'items';
  static description = 'gets `count` of `item` (or of a member of an item class) the cheapest way it knows';
  static defaults = { item: null, count: 1, class: null, tier: null };

  static covers(data) {
    const items = new Set();
    const reachable = reachableItems();
    const out = { craft: [], smelt: [], advancement: [] };
    for (const recipe of data.registry.recipes()) {
      const item = recipe.result?.item;
      if (!item || items.has(item + ':' + recipe.type)) {
        continue;
      }
      items.add(item + ':' + recipe.type);
      if (!reachable.has(item)) {
        continue;
      }
      if (/^crafting_/.test(recipe.type)) {
        out.craft.push(item);
      } else if (['smelting', 'blasting', 'smoking'].includes(recipe.type)) {
        out.smelt.push(item);
      }
    }
    for (const advancement of data.registry.advancements()) {
      const wanted = advancementItems(advancement);
      if (wanted !== null && wanted.every((alternatives) => alternatives.some((item) => reachable.has(item)))) {
        out.advancement.push(advancement.id);
      }
    }
    return out;
  }

  // A class settles on one obtainable member, one no bot has obtained yet when there is one.
  static choose(params, ctx) {
    if (params.item) {
      return params;
    }
    const table = classesNow();
    if (table === null) {
      return { ...params, item: 'crafting_table' };
    }
    const className = params.class ?? PICK_CLASSES[Math.floor(ctx.random() * PICK_CLASSES.length)];
    const members = table.members('item', className, params.tier);
    let fallback = null;
    for (let tries = 0; tries < 12 && members.length > 0; tries++) {
      const item = members[Math.floor(ctx.random() * members.length)];
      if (!obtainable(item)) {
        continue;
      }
      fallback = fallback ?? item;
      if (!ctx.shared.get('done.obtain:' + item)) {
        return { ...params, item };
      }
    }
    return { ...params, item: fallback ?? 'crafting_table' };
  }

  done(ctx) {
    return this.params.item !== null && carried(ctx, this.params.item) >= this.params.count;
  }

  async run(ctx) {
    return obtain(ctx, this.params.item, this.params.count);
  }
}
