// What the tactics (Flee, Hide, Fighter, Hunter) share: an entity's class, tier and flags (azaleajs:classes) and the
// bot's own gear, so they decide by "hostile, tier 6, ranged" against "a stone sword", not by a mob's name.
//   import { recordOf, gearTier, fightable, inClass } from 'azaleajs:tactics';

import { classesNow, classOf, tierOf, CLASS, FLAG } from 'azaleajs:classes';

// The class record of an entity type ('zombie'), or a stand-in from the engine's category before the table is ready.
export function recordOf(entity) {
  const table = classesNow();
  if (table !== null) {
    return table.entityRecord(entity.kind);
  }
  if (entity.category === 'hostile') {
    return CLASS.entity.hostile | (4 << 4);
  }
  if (entity.kind === 'player') {
    return CLASS.entity.player | (6 << 4);
  }
  return entity.category === 'animal' ? CLASS.entity.friendly | (2 << 4) : CLASS.entity.other;
}

export function hasFlag(entity, flag) {
  return (recordOf(entity) & FLAG.entity[flag]) !== 0;
}

// The best weapon or tool tier the player carries (wood 1 ... netherite 6), 0 for bare hands.
export function gearTier(player) {
  const table = classesNow();
  if (table === null) {
    return 0;
  }
  let best = 0;
  let items;
  try {
    items = player.client.inventory().playerItems();
  } catch {
    return 0;
  }
  for (const item of items) {
    const record = table.itemRecord(item.kind);
    const cls = classOf(record);
    if (cls === CLASS.item.weapon || cls === CLASS.item.tool) {
      best = Math.max(best, tierOf(record));
    }
  }
  return best;
}

// Whether a bot with gear of `gear` should take this mob on: a hostile (not one that explodes, unless asked) whose
// tier is within reach of its gear (tier <= 2 x gear + 3: bare hands take a zombie, a stone sword a skeleton).
export function fightable(entity, gear, { explosive = false } = {}) {
  const record = recordOf(entity);
  const cls = classOf(record);
  if (cls !== CLASS.entity.hostile) {
    return false;
  }
  if (!explosive && (record & FLAG.entity.explodes)) {
    return false;
  }
  return tierOf(record) <= 2 * gear + 3;
}

// Whether an entity is in a class ('hostile', 'friendly', ...), within a tier range ([low, high] or one tier), with
// every flag in `flags` and none in `without`.
export function inClass(entity, { class: className, tier = null, flags = [], without = [] }) {
  const record = recordOf(entity);
  if (className && classOf(record) !== CLASS.entity[className]) {
    return false;
  }
  if (tier !== null) {
    const [low, high] = Array.isArray(tier) ? tier : [tier, tier];
    if (tierOf(record) < low || tierOf(record) > high) {
      return false;
    }
  }
  for (const flag of flags) {
    if ((record & FLAG.entity[flag]) === 0) {
      return false;
    }
  }
  for (const flag of without) {
    if (record & FLAG.entity[flag]) {
      return false;
    }
  }
  return true;
}
