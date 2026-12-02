// Hungry enough to matter (food at `starvingAt` or under, or hurt with a bar that no longer heals): eats what it
// carries, the most filling first.
import { Reaction } from 'azaleajs:reactions';
import { registry } from 'azaleajs:registry';

export class Starving extends Reaction {
  static id = 'starving';
  static description = 'eats what it carries when starving, or when hurt and the bar is too low to heal';
  static defaults = { starvingAt: 6, healAt: 18 };

  trigger(perception) {
    if (perception.foodItem === null || perception.food >= 20) {
      return 0;
    }
    if (perception.food <= this.options.starvingAt) {
      return 0.7 + 0.3 * (1 - perception.food / Math.max(1, this.options.starvingAt));
    }
    // Health only comes back with a bar of 18 or more.
    if (perception.health < 12 && perception.food < this.options.healAt && !perception.hurtRecently) {
      return 0.6;
    }
    return 0;
  }

  async run(ctx) {
    const client = ctx.client;
    let best = null;
    // The open menu's player part when a furnace or chest is open (the inventory's own copy is stale until it shuts:
    // the meat may be in the furnace).
    const menu = client.openedContainer?.() ?? client.inventory();
    for (const item of menu.playerItems()) {
      if (item.food === null || item.food === undefined || /rotten_flesh|spider_eye|poisonous_potato|pufferfish/.test(item.kind)) {
        continue;
      }
      if (best === null || item.food > best.food) {
        best = item;
      }
    }
    best = best ?? ctx.perception.foodItem;
    if (!best || !registry().item(best.kind)) {
      return;
    }
    const before = client.hunger().food;
    try {
      await client.equip(best.kind);
      await client.consumeHeld();
    } catch {
      // Gone from the pack between the look and the bite: the next think looks again.
      ctx.count('missed');
      return;
    }
    if (client.hunger().food > before) {
      ctx.count('ate');
    }
  }
}
