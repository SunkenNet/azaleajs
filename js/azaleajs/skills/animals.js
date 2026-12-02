// Animals as a player keeps them: fed to breed (two adults of a kind, each given its food, find each other and make a
// baby), tamed (fed what tames them, or ridden until they stop throwing the rider off), sheared, milked.
//   import { breedFood, breed, tame, shear, milk } from 'azaleajs:skills';
//   const food = breedFood('cow');                     // ['wheat']
//   await breed(player, 'cow');                         // { ok, baby }
//   await tame(player, wolf);                           // { ok }
//
// What each kind eats is the data's `<kind>_food` item tag; how a kind is tamed is a short table (vanilla's code).

import { registry } from 'azaleajs:registry';
import { countOf, failed } from 'azaleajs:skills/common';
import { useOnEntity, hold } from 'azaleajs:skills/use';
import { sleep } from 'azaleajs:player';

// How a kind is tamed: fed (the item tag or items; a try at a time, as vanilla's chance), or ridden.
export const TAMING = {
  wolf: { feed: ['bone'] },
  cat: { feed: '#cat_food' },
  ocelot: { feed: '#ocelot_food' },
  parrot: { feed: ['wheat_seeds', 'melon_seeds', 'pumpkin_seeds', 'beetroot_seeds'] },
  horse: { ride: true },
  donkey: { ride: true },
  mule: { ride: true },
  llama: { ride: true },
  trader_llama: { ride: true },
  nautilus: { feed: ['pufferfish'] },
};
// Kinds that breed only once tamed, and what breeds them beyond the tag (a horse eats wheat but breeds on golden
// carrots).
export const BREED_ITEMS = {
  horse: ['golden_carrot', 'golden_apple'],
  donkey: ['golden_carrot', 'golden_apple'],
  llama: ['hay_block'],
  trader_llama: ['hay_block'],
  wolf: ['beef', 'porkchop', 'chicken', 'mutton', 'rabbit', 'cooked_beef', 'cooked_porkchop', 'cooked_chicken'],
  mooshroom: ['wheat'],
};
const TAMED_FIRST = new Set(['wolf', 'cat', 'horse', 'donkey', 'llama', 'trader_llama']);
// Love lasts 30 s; the pair finds each other within that.
const LOVE_MILLIS = 12000;
const FEED_TRIES = 12;

function itemsOf(spec) {
  if (Array.isArray(spec)) {
    return spec;
  }
  if (typeof spec === 'string' && spec.startsWith('#')) {
    return registry().tag(spec.slice(1), 'item') ?? [];
  }
  return [];
}

// What breeds a kind: [items], empty when it does not breed this way.
export function breedFood(kind) {
  if (BREED_ITEMS[kind]) {
    return BREED_ITEMS[kind];
  }
  try {
    return registry().tag(kind + '_food', 'item') ?? [];
  } catch {
    return [];
  }
}

// What tames a kind: { feed: [items] } or { ride: true }, or null.
export function tamingOf(kind) {
  const spec = TAMING[kind];
  if (!spec) {
    return null;
  }
  return spec.ride ? { ride: true } : { feed: itemsOf(spec.feed) };
}

export function needsTaming(kind) {
  return TAMED_FIRST.has(kind);
}

// The first of `items` it carries, or null.
function carriedOf(player, items) {
  return items.find((item) => countOf(player, item) > 0) ?? null;
}

// Adults of `kind` within `maxDistance` (tamed ones only, or untamed only, when asked), nearest first.
export function adults(player, kind, { maxDistance = 24, tamed = null } = {}) {
  const here = player.position();
  return player.client.entities()
    .filter((entity) => entity.kind === kind && entity.alive !== false && !entity.baby && entity.position.distanceTo(here) <= maxDistance
      && (tamed === null || entity.tame === tamed))
    .sort((a, b) => a.position.distanceTo(here) - b.position.distanceTo(here));
}

// Feeds two adults of `kind` near it so they breed; resolves { ok, baby (its id), reason? } once a baby of the kind
// appears near them, or the love wore off.
export async function breed(player, kind, { maxDistance = 24, stopping = () => false } = {}) {
  const food = breedFood(kind);
  const item = carriedOf(player, food);
  if (item === null) {
    return failed('no food for ' + kind, { missing: [{ items: food, count: 2 }] });
  }
  if (countOf(player, item) < 2) {
    return failed('not enough ' + item, { missing: [{ items: food, count: 2 }] });
  }
  const pair = adults(player, kind, { maxDistance, tamed: needsTaming(kind) ? true : null }).slice(0, 2);
  if (pair.length < 2) {
    return failed('no pair of ' + kind);
  }
  const babiesBefore = new Set(player.client.entities().filter((entity) => entity.kind === kind && entity.baby).map((entity) => entity.id));
  for (const parent of pair) {
    if (stopping()) {
      return failed('stopped');
    }
    const fed = await useOnEntity(player, parent, item, { timeoutMillis: 12000 });
    if (!fed.ok) {
      return failed('could not feed it: ' + fed.reason);
    }
  }
  const until = Date.now() + LOVE_MILLIS;
  while (Date.now() < until && !stopping() && player.alive) {
    const baby = player.client.entities().find((entity) => entity.kind === kind && entity.baby && !babiesBefore.has(entity.id)
      && entity.position.distanceTo(pair[0].position) < 12);
    if (baby) {
      return { ok: true, baby: baby.id };
    }
    await sleep(500);
  }
  return failed('no baby');
}

// Tames the animal: feeds it until it is tamed (a few tries, each a chance), or rides it until it stops throwing the
// bot off. Resolves { ok, reason? }.
export async function tame(player, animal, { stopping = () => false } = {}) {
  const how = tamingOf(animal.kind);
  if (how === null) {
    return failed('not tameable');
  }
  const client = player.client;
  const isTame = () => Boolean(client.entity(animal.id)?.tame);
  if (how.ride) {
    for (let attempt = 0; attempt < FEED_TRIES && !stopping() && player.alive; attempt++) {
      if (isTame()) {
        return { ok: true };
      }
      // Mounted (an empty hand), it bucks a few times before it takes the rider.
      if (!(await hold(player, null))) {
        return failed('no empty hand');
      }
      await useOnEntity(player, animal, null, { timeoutMillis: 8000, ticks: 10, expect: () => true });
      await sleep(4000);
      client.setCrouching(true);
      await client.waitTicks(4);
      client.setCrouching(false);
    }
    return isTame() ? { ok: true } : failed('not tamed');
  }
  const item = carriedOf(player, how.feed);
  if (item === null) {
    return failed('no food to tame it', { missing: [{ items: how.feed, count: 4 }] });
  }
  for (let attempt = 0; attempt < FEED_TRIES && !stopping() && player.alive && countOf(player, item) > 0; attempt++) {
    if (isTame()) {
      return { ok: true };
    }
    const fed = await useOnEntity(player, animal, item, { timeoutMillis: 10000, ticks: 10 });
    if (!fed.ok && fed.reason === 'gone') {
      return failed('gone');
    }
    await client.waitTicks(10);
  }
  return isTame() ? { ok: true } : failed('not tamed');
}

// Shears a sheep (one that has wool). Resolves { ok }.
export async function shear(player, sheep) {
  if (countOf(player, 'shears') === 0) {
    return failed('no shears', { missing: [{ items: ['shears'], count: 1 }] });
  }
  if (sheep.sheared) {
    return failed('already sheared');
  }
  return useOnEntity(player, sheep, 'shears', { expect: (now) => Boolean(now?.sheared) });
}

// Milks a cow, mooshroom or goat into an empty bucket. Resolves { ok }.
export async function milk(player, animal) {
  if (countOf(player, 'bucket') === 0) {
    return failed('no bucket', { missing: [{ items: ['bucket'], count: 1 }] });
  }
  const before = countOf(player, 'milk_bucket');
  return useOnEntity(player, animal, 'bucket', { expect: () => countOf(player, 'milk_bucket') > before });
}
