// Putting things in the world and using them, as a player does with the blocks and items of a base: a block or
// fixture put down beside it (a torch, a door, a sign, a lever, a jukebox, an item frame on a wall), a sign written, a
// book written and signed, a vehicle put down and ridden (a boat on water, a minecart on a rail), a block clicked to
// use it (a lever pulled, a button pressed, a note block played, a door opened).
//   import { putDown, writeSign, writeBook, ride, dismount, pressBlock } from 'azaleajs:skills';
//   const at = await putDown(player, 'oak_door');          // its position, or null
//   await writeSign(player, 'oak_sign', ['home of', player.name]);
//   await ride(player, 'oak_boat');                         // { ok, vehicle }

import { Vec3 } from 'azaleajs:vec3';
import { countOf, placeFromInventory, waitUntil, failed, approach } from 'azaleajs:skills/common';
import { useOnBlock, liquidSource, hold } from 'azaleajs:skills/use';
import { sleep } from 'azaleajs:player';

// Puts a block or fixture of `kind` down beside the bot. Resolves where it went, or null.
export async function putDown(player, kind) {
  if (countOf(player, kind) === 0) {
    return null;
  }
  try {
    return await placeFromInventory(player, kind);
  } catch {
    // It left the hand on the way (placed after all, or a resync): nothing put down this time.
    return null;
  }
}

// Puts a sign down and writes its front. Resolves { ok, position, reason? }.
export async function writeSign(player, kind, lines) {
  const client = player.client;
  let editor = null;
  const onOpen = (data) => {
    editor = data;
  };
  client.on('openSignEditor', onOpen);
  try {
    const position = await putDown(player, kind);
    if (position === null) {
      return failed('could not put it down');
    }
    // The server opens the editor after the place; the text goes back for that sign.
    await waitUntil(client, () => editor !== null, 20);
    client.signUpdate(position, lines);
    await client.waitTicks(4);
    return { ok: true, position };
  } finally {
    client.off('openSignEditor', onOpen);
  }
}

// Writes a book and quill it carries (moved to the hand first): `pages`, signed with `title` when given (a written
// book). Resolves { ok, reason? }.
export async function writeBook(player, pages, title = null) {
  const client = player.client;
  if (!(await hold(player, 'writable_book'))) {
    return failed('no writable_book', { missing: [{ items: ['writable_book'], count: 1 }] });
  }
  const before = countOf(player, 'written_book');
  client.editBook(client.selectedHotbarSlot(), pages, title);
  if (title === null) {
    await client.waitTicks(4);
    return { ok: true };
  }
  const signed = await waitUntil(client, () => countOf(player, 'written_book') > before, 20);
  return signed ? { ok: true } : failed('not signed');
}

// Right-clicks a block with an empty hand (a lever, a button, a door, a note block, a trapdoor, a bell). Resolves
// { ok, block }.
export async function pressBlock(player, position) {
  return useOnBlock(player, position, null, { face: 'up' });
}

// Puts a vehicle down and gets in: a boat on the nearest open water, a minecart on the nearest rail. Resolves { ok,
// vehicle (its entity), reason? }.
export async function ride(player, item, { maxDistance = 24 } = {}) {
  const client = player.client;
  const boat = /boat|raft/.test(item);
  let at = null;
  if (boat) {
    at = liquidSource(player, 'water', maxDistance);
  } else {
    const rail = client.world().findBlocks(['rail', 'powered_rail', 'detector_rail', 'activator_rail'], { maxDistance, count: 1 })[0];
    at = rail ?? null;
  }
  if (at === null) {
    return failed(boat ? 'no water' : 'no rail');
  }
  const kind = item.replace(/_with_chest$/, '');
  let spawned = null;
  const onAdd = (entity) => {
    if (entity.kind === kind || entity.kind === item) {
      spawned = entity;
    }
  };
  client.on('addEntity', onAdd);
  try {
    const put = await useOnBlock(player, at, item, { face: 'up', ticks: 20, expect: () => spawned !== null });
    if (!put.ok || spawned === null) {
      return failed('it would not go down: ' + (put.reason ?? '?'));
    }
  } finally {
    client.off('addEntity', onAdd);
  }
  await client.waitTicks(4);
  const vehicle = client.entity(spawned.id) ?? spawned;
  await approach(player, vehicle.position, 8000);
  await client.lookAt(vehicle.position.offset(0, 0.3, 0));
  client.entityInteract(vehicle);
  // In: the bot moves with it (its own position stays on the vehicle).
  const inside = await waitUntil(client, () => player.position().distanceTo(client.entity(spawned.id)?.position ?? vehicle.position) < 1.2, 30);
  return inside ? { ok: true, vehicle: spawned } : failed('could not get in', { vehicle: spawned });
}

// Gets out of a vehicle (sneak), and picks the vehicle up again when `collect` (a boat broken by hits, a minecart).
export async function dismount(player, vehicle = null, { collect = true } = {}) {
  const client = player.client;
  client.setCrouching(true);
  await client.waitTicks(4);
  client.setCrouching(false);
  await sleep(300);
  if (collect && vehicle) {
    for (let hit = 0; hit < 6; hit++) {
      const now = client.entity(vehicle.id);
      if (!now || now.alive === false) {
        break;
      }
      await client.lookAt(now.position.offset(0, 0.3, 0));
      client.attack(now);
      await client.waitTicks(5);
    }
    const { collectDrops } = await import('azaleajs:skills/mine');
    await collectDrops(player, vehicle.position, { radius: 4, timeoutMillis: 3000 });
  }
  return { ok: true };
}

// A spot on the ground a few blocks away from the bot (for a fixture that wants room round it).
export function openSpot(player, distance = 3) {
  const here = player.position();
  for (let look = 0; look < 8; look++) {
    const angle = (look * Math.PI) / 4;
    const ground = player.groundNear(new Vec3(here.x + Math.cos(angle) * distance, here.y, here.z + Math.sin(angle) * distance), 3);
    if (ground !== null) {
      return ground;
    }
  }
  return null;
}
