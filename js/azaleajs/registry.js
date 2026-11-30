// azalea's registries for the one version this client speaks: blocks, items, foods and entities by name.
//   import { registry } from 'azaleajs:registry';
//   registry().block('stone').hardness; registry().item('bread').stackSize; registry().food('bread').foodPoints

import { native } from 'azaleajs:runtime';

let cached = null;

function withoutNamespace(name) {
  return String(name).replace(/^minecraft:/, '');
}

function build() {
  const raw = JSON.parse(native.registry());
  const index = (list) => new Map(list.map((entry) => [entry.name, entry]));
  const blocks = index(raw.blocks);
  const items = index(raw.items);
  const foods = index(raw.foods);
  const entities = index(raw.entities);
  const blockById = new Map(raw.blocks.map((block) => [block.id, block]));
  return {
    // The Minecraft version and protocol number.
    version: raw.version,
    protocol: raw.protocol,
    blocks: raw.blocks,
    items: raw.items,
    foods: raw.foods,
    entities: raw.entities,
    block: (name) => blocks.get(withoutNamespace(name)) ?? null,
    blockById: (id) => blockById.get(id) ?? null,
    item: (name) => items.get(withoutNamespace(name)) ?? null,
    food: (name) => foods.get(withoutNamespace(name)) ?? null,
    entity: (name) => entities.get(withoutNamespace(name)) ?? null,
  };
}

export function registry() {
  if (cached === null) {
    cached = build();
  }
  return cached;
}

export default registry;
