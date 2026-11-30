// An item stack: azalea's ItemStack (its kind and count) with the slot it is in and the components scripts read
// (custom name, lore, food points).
//   import { ItemStack } from 'azaleajs:item';

import { registry } from 'azaleajs:registry';

export class ItemStack {
  constructor(kind, count = 1) {
    const data = registry().item(kind);
    this.kind = data ? data.name : String(kind).replace(/^minecraft:/, '');
    this.count = count;
    this.displayName = data ? data.displayName : this.kind;
    this.maxStackSize = data ? data.stackSize : 64;
    this.slot = null;
    this.customName = null;
    this.lore = [];
    this.food = registry().food(this.kind)?.foodPoints ?? null;
  }

  // From the engine's item JSON (`{slot, name, count, displayName, customName, lore, food}`).
  static fromJson(json) {
    if (!json) {
      return null;
    }
    const item = new ItemStack(json.name, json.count);
    item.slot = json.slot ?? null;
    item.displayName = json.displayName ?? item.displayName;
    item.customName = json.customName ?? null;
    item.lore = json.lore ?? [];
    item.food = json.food ?? item.food;
    return item;
  }

  // mineflayer's names for the same: the registry name, and the numeric item id (prismarine-item's `type`).
  get name() {
    return this.kind;
  }

  get type() {
    return registry().item(this.kind)?.id ?? null;
  }

  toString() {
    return 'ItemStack(' + this.kind + ' x' + this.count + ')';
  }
}

export default ItemStack;
