// Trading with a villager or wandering trader as a player does: a right click opens its offers, an offer is picked
// (the server moves what it costs from the inventory into the trade slots), the result is taken from slot 2.
//   import { openTrades, trade, priceOf } from 'azaleajs:skills';
//   const { offers } = await openTrades(player, villager);               // [{ costA, costB, result, outOfStock, ... }]
//   await trade(player, villager, (offer) => offer.result.item === 'emerald', { times: 2 });
//
// What an offer costs now is its base cost with the villager's special price (a cured villager's discount, a
// player's reputation) and demand added: priceOf reads it as the server will.

import { currentMenu, waitUntil, failed, PICKUP, QUICK_MOVE, countOf, counts } from 'azaleajs:skills/common';
import { useOnEntity } from 'azaleajs:skills/use';

const RESULT = 2;

// The cost A of an offer as the server charges it now (vanilla's MerchantOffer.getCostA): base, plus demand times the
// price multiplier, plus the special price; at least 1, at most the stack.
export function priceOf(offer) {
  const base = offer.costA.count;
  const demand = Math.max(0, Math.floor(base * (offer.demand ?? 0) * (offer.priceMultiplier ?? 0)));
  return Math.max(1, Math.min(64, base + demand + (offer.specialPriceDiff ?? 0)));
}

// Whether the player carries what the offer costs, `times` over.
export function canAfford(player, offer, times = 1) {
  const have = counts(player);
  if ((have.get(offer.costA.item) ?? 0) < priceOf(offer) * times) {
    return false;
  }
  return !offer.costB || (have.get(offer.costB.item) ?? 0) >= offer.costB.count * times;
}

// Opens the merchant's offers (a right click with an empty hand, or whatever is held when it is not a thing it would
// use on the merchant). Resolves { ok, offers, menu, level } or a failure.
export async function openTrades(player, merchant, { timeoutMillis = 15000 } = {}) {
  const client = player.client;
  const opened = await useOnEntity(player, merchant, null, {
    timeoutMillis,
    ticks: 30,
    expect: () => client.openedContainer()?.kind === 'merchant' && client.openedContainer().offers !== null,
  });
  const menu = client.openedContainer();
  if (!opened.ok || !menu || menu.kind !== 'merchant') {
    if (menu) {
      client.closeContainer();
    }
    return failed(opened.reason === 'nothing happened' ? 'it would not trade' : opened.reason ?? 'no menu');
  }
  await waitUntil(client, () => Array.isArray(client.openedContainer()?.offers), 20);
  return { ok: true, offers: client.openedContainer()?.offers ?? [], menu: client.openedContainer() };
}

// Makes the trade `pick` chooses (an offer index, or a test on each offer), `times` times while it can afford it and
// the offer is in stock. Leaves the menu closed. Resolves { ok, made, got: { item: count }, offer, reason? }.
export async function trade(player, merchant, pick, { times = 1 } = {}) {
  const client = player.client;
  const open = await openTrades(player, merchant);
  if (!open.ok) {
    return { ...open, made: 0, got: {} };
  }
  try {
    const offers = open.offers;
    const index = typeof pick === 'number' ? pick : offers.findIndex((offer) => !offer.outOfStock && pick(offer));
    const offer = offers[index];
    if (!offer) {
      return failed('no such offer', { made: 0, got: {}, offers });
    }
    if (offer.outOfStock) {
      return failed('out of stock', { made: 0, got: {}, offer });
    }
    const before = countOf(player, offer.result.item);
    let made = 0;
    for (let round = 0; round < times && canAfford(player, offer); round++) {
      client.selectTrade(index);
      const shown = await waitUntil(client, () => currentMenu(client).slots[RESULT]?.kind === offer.result.item, 20);
      if (!shown) {
        break;
      }
      // Into the inventory: a click picks the result up, a click on an empty slot puts it down.
      await client.containerClick(RESULT, 0, PICKUP);
      const empty = currentMenu(client).firstEmptySlot();
      if (empty === null) {
        await client.containerClick(RESULT, 0, QUICK_MOVE);
      } else {
        await client.containerClick(empty, 0, PICKUP);
      }
      await client.waitTicks(2);
      made++;
    }
    const gained = countOf(player, offer.result.item) - before;
    return made > 0 && gained > 0 ? { ok: true, made, got: { [offer.result.item]: gained }, offer }
      : failed(canAfford(player, offer) ? 'the trade did not go through' : 'cannot afford it', { made, got: {}, offer });
  } finally {
    if (client.openedContainer()) {
      client.closeContainer();
    }
  }
}
