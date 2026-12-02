// Using an item on something, as a player right-clicks: a held item on a block (a hoe on dirt, an axe on a log, a seed
// on farmland, bone meal on a crop, shears on a pumpkin or a hive, honeycomb on copper), on an entity (shears on a
// sheep, a bucket on a cow, food on an animal, a lead, a name tag), or on what it looks at (a bucket on water, a bottle
// in water).
//   import { useOnBlock, useOnEntity, fillFrom } from 'azaleajs:skills';
//   await useOnBlock(player, dirt.position, 'wooden_hoe', { expect: (block) => block.kind === 'farmland' });
//   await useOnEntity(player, sheep, 'shears');
//   await fillFrom(player, 'water', 'bucket');     // { ok, made: 'water_bucket' }
//
// Each resolves { ok, reason? } once the server answered (the block changed, the item in hand changed), or after a
// short wait when it did not.

import { Vec3 } from 'azaleajs:vec3';
import { approach, countOf, counts, waitUntil, failed } from 'azaleajs:skills/common';

const ENTITY_REACH = 2.6;

// Puts `item` in the hand (null: an empty hand, as for riding or taming a horse, where the hotbar has a free slot).
// Resolves whether it is there.
export async function hold(player, item) {
  const client = player.client;
  if (client.openedContainer()) {
    client.closeContainer();
  }
  if (item === null) {
    if (player.heldItem() === null) {
      return true;
    }
    // A hotbar slot with nothing in it.
    const inventory = client.inventory();
    for (let slot = 0; slot < 9; slot++) {
      if (!inventory.slots[inventory.hotbarStart + slot]) {
        client.setSelectedHotbarSlot(slot);
        await client.waitTicks(2);
        return player.heldItem() === null;
      }
    }
    // A full hotbar: whatever is in hand (most right clicks do the same with it).
    return true;
  }
  if (countOf(player, item) === 0) {
    return false;
  }
  try {
    await client.equip(item);
  } catch {
    return false;
  }
  return player.heldItem() === item;
}

// Right-clicks the block at `position` (on `face`) holding `item`, walking into reach first. `expect(block)` says the
// click did what it was for (the block it became); without it, any change of the block or of what is in hand counts.
// Resolves { ok, block, reason? }.
// `watch` is the block `expect` looks at when it is not the one clicked (the crop over the farmland a seed went on).
export async function useOnBlock(player, position, item, { face = 'up', expect = null, watch = null, timeoutMillis = 15000, ticks = 20 } = {}) {
  const at = new Vec3(position.x, position.y, position.z).floored();
  if (!(await approach(player, at, timeoutMillis))) {
    return failed('out of reach');
  }
  if (!(await hold(player, item))) {
    return failed('no ' + item);
  }
  const client = player.client;
  const before = player.blockAt(at);
  const held = player.heldItem();
  const heldCount = held === null ? 0 : countOf(player, held);
  await client.blockInteract(at, face);
  const looked = watch ? new Vec3(watch.x, watch.y, watch.z).floored() : at;
  const changed = () => {
    const now = player.blockAt(at);
    if (expect !== null) {
      const seen = player.blockAt(looked);
      return Boolean(seen && expect(seen));
    }
    const hand = player.heldItem();
    return !now || !before || now.id !== before.id || hand !== held || (hand !== null && countOf(player, hand) !== heldCount);
  };
  const ok = await waitUntil(client, changed, ticks);
  return ok ? { ok: true, block: player.blockAt(at) } : failed('nothing happened', { block: player.blockAt(at) });
}

// Right-clicks the entity holding `item` (null: an empty hand), walking up to it first. `expect()` says it worked (a
// sheep sheared, a bucket that is a milk bucket now); without it, a change in what is held counts. Resolves { ok,
// reason? }.
export async function useOnEntity(player, entity, item, { expect = null, timeoutMillis = 15000, ticks = 20 } = {}) {
  const client = player.client;
  const until = Date.now() + timeoutMillis;
  while (Date.now() < until && player.alive) {
    const now = client.entity(entity.id);
    if (now === null || now.alive === false) {
      return failed('gone');
    }
    if (client.eyePosition().distanceTo(now.aimPoint()) <= ENTITY_REACH) {
      break;
    }
    // An animal wanders: a few steps at a time toward where it is now.
    await player.goto(now.position, 1.5, Math.min(4000, Math.max(500, until - Date.now())));
  }
  const target = client.entity(entity.id);
  if (target === null || client.eyePosition().distanceTo(target.aimPoint()) > ENTITY_REACH + 0.4) {
    return failed('out of reach');
  }
  if (!(await hold(player, item))) {
    return failed('no ' + item);
  }
  const before = counts(player);
  const held = player.heldItem();
  await client.lookAt(target.aimPoint());
  client.entityInteract(target);
  const changed = () => {
    if (expect !== null) {
      return Boolean(expect(client.entity(entity.id)));
    }
    const hand = player.heldItem();
    return hand !== held || (held !== null && countOf(player, held) !== (before.get(held) ?? 0));
  };
  const ok = await waitUntil(client, changed, ticks);
  return ok ? { ok: true } : failed('nothing happened');
}

// The nearest source block of `liquid` ('water', 'lava') within `maxDistance` with open air above it (a still
// source, level 0), or null.
export function liquidSource(player, liquid, maxDistance = 24) {
  let found = [];
  try {
    found = player.client.world().findBlocks([liquid], { maxDistance, count: 32 });
  } catch {
    return null;
  }
  for (const position of found) {
    const block = player.blockAt(position);
    const above = player.blockAt(position.offset(0, 1, 0));
    if (block && String(block.properties?.level ?? '0') === '0' && above && (above.isAir() || above.shape === 'empty') && !above.liquid) {
      return position;
    }
  }
  return null;
}

// Fills a bucket (or a glass bottle) from the nearest source of `liquid`: walks to it, looks at it and uses the item
// (the server traces the look to the fluid). Resolves { ok, made, reason? }.
export async function fillFrom(player, liquid, item = 'bucket', { maxDistance = 24, timeoutMillis = 20000 } = {}) {
  const source = liquidSource(player, liquid, maxDistance);
  if (source === null) {
    return failed('no ' + liquid + ' near', { made: null });
  }
  if (!(await approach(player, source, timeoutMillis))) {
    return failed('out of reach', { made: null });
  }
  if (!(await hold(player, item))) {
    return failed('no ' + item, { made: null });
  }
  const client = player.client;
  const before = counts(player);
  await client.lookAt(source.offset(0.5, 0.9, 0.5));
  client.useItem('main');
  const gained = () => {
    const now = counts(player);
    for (const [kind, count] of now) {
      if (kind !== item && count > (before.get(kind) ?? 0)) {
        return kind;
      }
    }
    return null;
  };
  await waitUntil(client, () => gained() !== null, 20);
  const made = gained();
  return made !== null ? { ok: true, made } : failed('nothing happened', { made: null });
}

// Empties a filled bucket onto the block at `position` (its top face): water to farm by, lava for a cobblestone
// generator, a fish released. Resolves { ok, reason? }.
export async function pour(player, position, item = 'water_bucket', { face = 'up' } = {}) {
  return useOnBlock(player, position, item, { face, expect: null });
}
