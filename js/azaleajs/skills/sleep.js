// Sleeping in a bed: the nearest within 32 blocks (or `bed`), walked to and right-clicked. Lying down sets the respawn
// point; the night passes only when enough of the server's players sleep (the playersSleepingPercentage rule), so it
// waits in bed up to `waitMillis` for the morning, then gets up.
//   import { sleep } from 'azaleajs:skills';
//   await sleep(player);   // { ok: true, morning: false } when it lay down; { ok: false, reason } when the server said no
//
// The server's refusals come as action-bar lines: not at night, monsters nearby, too far, the bed taken or blocked.

import { registry } from 'azaleajs:registry';
import { Vec3 } from 'azaleajs:vec3';
import { approach, nearestOf, waitUntil, failed } from 'azaleajs:skills/common';

// The translation keys of the refusals, and the reason each gives.
const REFUSALS = [
  ['block.minecraft.bed.no_sleep', 'not night'],
  ['block.minecraft.bed.not_safe', 'monsters nearby'],
  ['block.minecraft.bed.too_far_away', 'too far'],
  ['block.minecraft.bed.obstructed', 'obstructed'],
  ['block.minecraft.bed.occupied', 'occupied'],
];

// The reason a chat line gives for not sleeping, or null.
function refusal(text) {
  for (const [key, reason] of REFUSALS) {
    let english = null;
    try {
      english = registry().translate(key);
    } catch {
      // no game data: the key itself may be what came
    }
    if (text.includes(key) || (english && text.includes(english.replace(/%s/g, '').trim()))) {
      return reason;
    }
  }
  return null;
}

// Options: `bed` (its position), `maxDistance` (32), `waitMillis` to lie in bed for the morning (10 s; 0 gets up at
// once). Resolves { ok, morning, bed, reason? }.
export async function sleep(player, options = {}) {
  const client = player.client;
  let bed = options.bed ? new Vec3(options.bed.x, options.bed.y, options.bed.z).floored() : null;
  if (bed === null) {
    const near = nearestOf(player, '#beds', options.maxDistance ?? 32);
    if (near === null) {
      return failed('no bed', { morning: false, bed: null });
    }
    bed = near.position;
  }
  if (!(await approach(player, bed))) {
    return failed('could not reach the bed', { morning: false, bed });
  }
  let refused = null;
  const onChat = (packet) => {
    refused = refused ?? refusal(String(packet.message ?? ''));
  };
  client.on('chat', onChat);
  try {
    await client.blockInteract(bed, 'up');
    const asleep = await waitUntil(client, () => client.sleepingPosition() !== null || refused !== null, 40);
    if (!asleep || refused !== null) {
      return failed(refused ?? 'did not lie down', { morning: false, bed });
    }
    const dayBefore = Math.floor(client.time.dayTime / 24000);
    const waitTicks = Math.round((options.waitMillis ?? 10000) / 50);
    // Woken by the morning (the server gets everyone up), or done waiting.
    await waitUntil(client, () => client.sleepingPosition() === null, waitTicks);
    const morning = client.sleepingPosition() === null && Math.floor(client.time.dayTime / 24000) > dayBefore;
    if (client.sleepingPosition() !== null) {
      client.leaveBed();
      await waitUntil(client, () => client.sleepingPosition() === null, 20);
    }
    return { ok: true, morning, bed };
  } finally {
    client.off('chat', onChat);
  }
}
