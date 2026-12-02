// Mining blocks and picking up what they drop, until the player has gained `count` of what it was after.
//   import { mineAndCollect } from 'azaleajs:skills';
//   await mineAndCollect(player, '#logs', 4);                         // any log, until 4 more logs are carried
//   await mineAndCollect(player, 'iron_ore', 3, { item: 'raw_iron' }); // counts raw iron, not iron ore
//
// Each round: the nearest block of the kinds within `maxDistance` that it has not given up on, a walk into reach, the
// best tool in hand (azaleajs:skills/tools), the dig, then a walk onto the drops. A block it cannot reach, or one that
// needs a tool it does not have, is skipped (`reason: 'needs a tool'` with `tools` when that is all there was).

import { registry } from 'azaleajs:registry';
import { approach, blockNames, counts, exposed, waitUntil, failed } from 'azaleajs:skills/common';
import { bestToolFor, canHarvest, equipBestTool, toolsNeededFor } from 'azaleajs:skills/tools';

// The items mining these blocks gives with the player's tools (dropsOf), for counting progress.
function dropsFrom(player, names) {
  const out = new Set();
  for (const name of names) {
    const tool = bestToolFor(player, name)?.item ?? null;
    for (const drop of registry().dropsOf(name, tool)) {
      if (drop.chance >= 0.5) {
        out.add(drop.item);
      }
    }
  }
  return out;
}

function total(player, items) {
  const have = counts(player);
  let sum = 0;
  for (const item of items) {
    sum += have.get(item) ?? 0;
  }
  return sum;
}

// Walks onto the dropped items within `radius` of `around` (where the block was) for up to `timeoutMillis`, so they
// are picked up. Resolves how many item entities it went to.
export async function collectDrops(player, around, { radius = 6, timeoutMillis = 6000 } = {}) {
  const until = Date.now() + timeoutMillis;
  const visited = new Set();
  let walked = 0;
  // A drop takes a few ticks to land.
  await player.client.waitTicks(6);
  while (Date.now() < until && player.alive) {
    const drop = player.nearestEntity((entity) => entity.kind === 'item' && entity.alive && !visited.has(entity.id) && entity.position.distanceTo(around) <= radius, radius + 4);
    if (drop === null) {
      break;
    }
    visited.add(drop.id);
    if (player.distanceTo(drop.position) > 1) {
      await player.goto(drop.position, 1, Math.max(500, until - Date.now()));
    }
    walked++;
    // Picked up when the server takes it out of the world.
    await waitUntil(player.client, () => player.client.entity(drop.id) === null, 20);
  }
  return walked;
}

// Mines `kinds` (block names or '#block_tag's) until the player has `count` more of `item` (or of anything those
// blocks drop, when no item is given). Options: `item`, `maxDistance` (32), `timeoutMillis` (120 s), `collect` (true),
// `exposedOnly` (true: only blocks with a face to the air, which a player can see; a buried ore is left to a dig),
// `allowMining` (false: the walk to a block may dig through what is in the way), `maxUnreached` (4: blocks it could not
// walk to before it gives up, 'out of reach'), `stopping` (a check that ends it).
// Resolves { ok, gained, mined, reason?, tools?, skipped? ('x,y,z' of blocks it gave up on: out of reach, wrong tool) }.
export async function mineAndCollect(player, kinds, count = 1, options = {}) {
  const names = blockNames(kinds);
  if (names.length === 0) {
    return failed('no such block', { gained: 0, mined: 0 });
  }
  const maxDistance = options.maxDistance ?? 32;
  const items = options.item ? new Set([String(options.item).replace(/^minecraft:/, '')]) : dropsFrom(player, names);
  const start = total(player, items);
  const until = Date.now() + (options.timeoutMillis ?? 120000);
  const skipped = new Set();
  const stopping = options.stopping ?? (() => false);
  const exposedOnly = options.exposedOnly ?? true;
  let mined = 0;
  let neededTools = null;
  let buried = 0;
  let unreached = 0;
  while (total(player, items) - start < count && Date.now() < until && player.alive && !stopping()) {
    let candidates = player.client.world().findBlocks(names, { maxDistance, count: 64 }).filter((candidate) => !skipped.has(candidate.toString()));
    // Near its own height first: a block up a cliff or down a ravine is a long way round.
    const feetY = player.position().y;
    candidates.sort((a, b) => (Math.abs(a.y - feetY) > 4) - (Math.abs(b.y - feetY) > 4));
    if (exposedOnly) {
      const nearest = candidates.slice(0, 16);
      const open = exposed(player, nearest);
      buried += open.filter((value) => !value).length;
      candidates = nearest.filter((_, index) => open[index]);
    }
    const position = candidates[0];
    if (!position) {
      break;
    }
    const key = position.toString();
    const block = player.blockAt(position);
    if (!block || !names.includes(block.kind)) {
      skipped.add(key);
      continue;
    }
    if (!canHarvest(player, block)) {
      neededTools = toolsNeededFor(block);
      skipped.add(key);
      continue;
    }
    if (!(await approach(player, position, options.approachMillis ?? 12000, { allowMining: options.allowMining ?? false }))) {
      skipped.add(key);
      // Blocks it cannot walk to (up a cliff, across water) are not tried one by one for ever.
      if (++unreached >= (options.maxUnreached ?? 4)) {
        break;
      }
      continue;
    }
    await equipBestTool(player, block);
    const fresh = player.blockAt(position);
    if (!fresh || !(await player.dig(fresh))) {
      skipped.add(key);
      continue;
    }
    mined++;
    if (options.collect !== false) {
      await collectDrops(player, position.offset(0.5, 0.5, 0.5));
    }
  }
  const gained = total(player, items) - start;
  if (gained >= count) {
    return { ok: true, gained, mined };
  }
  if (mined === 0 && neededTools !== null) {
    return failed('needs a tool', { gained, mined, tools: neededTools });
  }
  if (stopping()) {
    return failed('stopped', { gained, mined });
  }
  const reason = Date.now() >= until ? 'timeout' : unreached >= (options.maxUnreached ?? 4) ? 'out of reach'
    : mined === 0 ? (buried > 0 ? 'only buried' : 'none found') : 'ran out';
  return failed(reason, { gained, mined, buried, unreached, skipped: [...skipped].slice(0, 32) });
}
