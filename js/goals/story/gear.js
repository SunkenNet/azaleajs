// Gear: carries the `items` of a player's kit beyond its tools (a shield by default: one iron ingot and six planks),
// made by the need-tree, and wears any armour it carries (a right click with it in hand, as a player puts it on). What
// is in the off hand or worn counts as carried: the shield reflex moves the shield to the off hand.
import { Goal, obtain, carried } from 'azaleajs:goals';
import { registry } from 'azaleajs:registry';

// The inventory menu's armour slots (head to feet) and off hand.
const WORN_SLOTS = [5, 6, 7, 8, 45];
const ARMOUR = /_(helmet|chestplate|leggings|boots)$/;

// Kinds in the armour slots and the off hand.
function worn(ctx) {
  const out = new Set();
  try {
    const slots = ctx.client.inventory().slots ?? [];
    for (const slot of WORN_SLOTS) {
      if (slots[slot]) {
        out.add(slots[slot].kind);
      }
    }
  } catch {
    // no inventory yet
  }
  return out;
}

export class Gear extends Goal {
  static id = 'gear';
  static facet = 'story';
  static description = 'carries the `items` of its kit (a shield) and wears the armour it has';
  static defaults = { items: ['shield'] };

  static covers() {
    return { advancement: ['story/deflect_arrow', 'story/obtain_armor'] };
  }

  missing(ctx) {
    const on = worn(ctx);
    const items = Array.isArray(this.params.items) ? this.params.items : [this.params.items];
    return items.filter((item) => !on.has(item) && carried(ctx, item) === 0);
  }

  done(ctx) {
    return this.missing(ctx).length === 0;
  }

  async run(ctx) {
    for (const item of this.missing(ctx)) {
      const result = await obtain(ctx, item, 1);
      if (!result.ok) {
        return result;
      }
    }
    await this.wear(ctx);
    return { ok: this.done(ctx) };
  }

  // Puts on the armour it carries whose slot is empty.
  async wear(ctx) {
    const on = worn(ctx);
    const slotOf = (item) => ['helmet', 'chestplate', 'leggings', 'boots'].findIndex((part) => item.endsWith('_' + part));
    const taken = new Set([...on].filter((item) => ARMOUR.test(item)).map(slotOf));
    for (const item of ctx.client.inventory().playerItems().map((stack) => stack.kind)) {
      if (!ARMOUR.test(item) || taken.has(slotOf(item)) || !registry().item(item)) {
        continue;
      }
      await ctx.client.equip(item);
      ctx.client.useItem('main');
      await ctx.client.waitTicks(3);
      taken.add(slotOf(item));
      ctx.count('wore');
    }
  }
}
