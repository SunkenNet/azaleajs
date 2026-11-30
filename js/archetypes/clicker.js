// A player trying every interface: holds each hotbar item and uses it, right-clicks the NPCs and interactive blocks
// around it, and in every menu that opens reads the title and items (run through the chat checks, so a !key! in a
// lore line fails the run) and clicks a few of them, following menus that open further menus. It tests the
// gamemode's hotbar items, NPCs and GUIs: every verb the gamemode offers as an item, an NPC or a block.
import { Archetype, clamp } from 'azaleajs:archetype';
import { itemLabel } from 'azaleajs:player';

const BLOCKS = ['chest', 'barrel', 'crafting_table', 'anvil', 'enchanting_table', 'lectern', 'smithing_table',
  'ender_chest', 'stonecutter', 'loom', 'cartography_table', 'grindstone', 'note_block', 'oak_sign', 'lever',
  'stone_button', 'oak_button'];
const NPC_KINDS = ['villager', 'wandering_trader', 'armor_stand', 'mannequin', 'interaction'];

export class Clicker extends Archetype {

  static id = 'clicker';
  static description = 'uses hotbar items, NPCs and blocks, and clicks through every menu that opens';
  static defaults = { blocks: BLOCKS, npcs: NPC_KINDS, clicksPerMenu: 3, depth: 2, searchRadius: 12 };

  async setup() {
    this.slot = 0;
    this.used = new Set();
  }

  // A curious bot goes for the NPCs it has not tried yet; its hotbar is always there.
  utility(perception) {
    if (perception.threat !== null && perception.threat.visible) {
      return 0.02;
    }
    let untried = 0;
    for (const memory of perception.npcs.concat(perception.strangers)) {
      if (!this.used.has(memory.id)) {
        untried++;
      }
    }
    if (untried > 0) {
      return clamp(0.25 + 0.5 * this.traits.curiosity);
    }
    return 0.05 + 0.2 * this.traits.curiosity;
  }

  async step() {
    const choice = this.weighted({ hotbar: 3, npc: 2, block: 2 });
    let used = false;
    if (choice === 'hotbar') {
      used = await this.useHotbar();
    } else if (choice === 'npc') {
      used = await this.useNpc();
    } else {
      used = await this.useNearbyBlock();
    }
    if (!used && choice !== 'hotbar') {
      const point = this.player.randomPointNear(24, this.home);
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 15000));
    }
    await this.pauseBetween(1000, 2500);
  }

  async useHotbar() {
    // A menu that opened late (after the last wait for one) is not this item's.
    if (this.player.openedContainer) {
      this.player.closeContainer();
    }
    this.player.selectSlot(this.slot);
    this.slot = (this.slot + 1) % 9;
    const held = this.client.heldItem();
    if (!held) {
      return false;
    }
    this.checkText('item ' + held.kind, itemLabel(held));
    await this.act('use-item', async () => this.player.useHeldItem());
    await this.followMenus('item ' + itemLabel(held));
    return true;
  }

  async useNpc() {
    const npc = this.player.nearestEntity(entity => this.isNpc(entity), this.options.searchRadius);
    if (npc === null) {
      this.count('no-npc');
      return false;
    }
    this.used.add(npc.id);
    if (this.player.distanceTo(npc.position) > 3) {
      await this.act('approach', () => this.player.goto(npc.position, 2, 10000));
    }
    await this.act('use-npc', () => this.player.useEntity(npc));
    await this.followMenus('npc ' + (npc.username ?? npc.kind));
    return true;
  }

  isNpc(entity) {
    if (this.used.has(entity.id)) {
      return false;
    }
    if (this.options.npcs.includes(entity.kind)) {
      return true;
    }
    return entity.kind === 'player' && !this.run.botNames.includes(entity.username);
  }

  async useNearbyBlock() {
    const block = this.player.nearestBlock(this.options.blocks, this.options.searchRadius);
    if (block === null || this.used.has(block.position.toString())) {
      this.count('no-block');
      return false;
    }
    this.used.add(block.position.toString());
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.player.goto(block.position, 2, 10000));
    }
    await this.act('use-block', () => this.player.useBlock(block));
    await this.followMenus('block ' + block.kind);
    return true;
  }

  // Reads and clicks through the menu the last action opened, and the ones those clicks open, then closes it.
  async followMenus(source) {
    let menu = await this.player.waitForContainer(1500);
    for (let depth = 0; menu !== null && depth < this.options.depth; depth++) {
      this.count('menus');
      this.checkText(source + ' menu title', menu.title);
      const slots = this.player.containerSlots();
      if (slots.length === 0) {
        if (!source.startsWith('block')) {
          this.problem('empty-menu', source + ' opened a menu with nothing in it');
        }
        break;
      }
      for (const slot of slots) {
        this.checkText(source + ' slot ' + slot.slot, slot.label);
        for (const line of slot.lore) {
          this.checkText(source + ' slot ' + slot.slot + ' lore', line);
        }
      }
      const before = menu.id;
      for (let click = 0; click < this.options.clicksPerMenu; click++) {
        const slot = this.pick(slots);
        await this.act('click-slot', () => this.player.clickSlot(slot.slot));
        await this.pause(400);
        if (!this.player.openedContainer || this.player.openedContainer.id !== before) {
          break;
        }
      }
      if (this.player.openedContainer && this.player.openedContainer.id !== before) {
        menu = this.player.openedContainer;
        source = source + ' > ' + menu.title;
      } else {
        menu = null;
      }
    }
    this.player.closeContainer();
  }
}
