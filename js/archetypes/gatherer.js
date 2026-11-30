// A player collecting: picks up items on the ground and opens the containers around it (chests, barrels, shulker
// boxes) to look inside, taking nothing unless `take` is set, so it never empties a real player's chest. It tests item
// pickup, container menus and their contents.
import { Archetype, clamp } from 'azaleajs:archetype';

const CONTAINERS = ['chest', 'trapped_chest', 'barrel', 'shulker_box', 'ender_chest'];

export class Gatherer extends Archetype {

  static id = 'gatherer';
  static description = 'picks up dropped items and looks into nearby containers';
  static defaults = { containers: CONTAINERS, take: false, searchRadius: 16 };

  async setup() {
    this.opened = new Set();
  }

  // Loot in sight pulls a greedy bot; less so with danger in sight.
  utility(perception) {
    let want = 0.05 + 0.2 * this.traits.greed;
    if (perception.drops.length > 0) {
      want = 0.3 + 0.6 * this.traits.greed;
    }
    if (perception.threat !== null && perception.threat.visible) {
      want *= 0.3;
    }
    return clamp(want);
  }

  async step() {
    const drop = this.player.nearestDroppedItem(this.options.searchRadius);
    if (drop !== null) {
      await this.act('pick-up', () => this.player.goto(drop.position, 0.5, 8000));
      return;
    }
    const container = this.nextContainer();
    if (container !== null) {
      await this.openContainer(container);
      return;
    }
    const point = this.player.randomPointNear(24, this.home);
    await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 15000));
  }

  nextContainer() {
    const found = this.player.nearestBlock(this.options.containers, this.options.searchRadius);
    if (found === null || this.opened.has(found.position.toString())) {
      return null;
    }
    return found;
  }

  async openContainer(block) {
    this.opened.add(block.position.toString());
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.player.goto(block.position, 2, 10000));
    }
    await this.act('open', () => this.player.useBlock(block));
    const menu = await this.player.waitForContainer(3000);
    if (menu === null) {
      this.count('locked');
      return;
    }
    const slots = this.player.containerSlots();
    for (const slot of slots) {
      this.checkText(block.kind + ' slot ' + slot.slot, slot.label);
      for (const line of slot.lore) {
        this.checkText(block.kind + ' slot ' + slot.slot + ' lore', line);
      }
    }
    this.count('opened');
    this.count('items-seen', slots.length);
    if (this.options.take && slots.length > 0) {
      await this.act('take', () => this.player.clickSlot(slots[0].slot, 0, 1));
    }
    await this.pause(800);
    this.player.closeContainer();
  }
}
