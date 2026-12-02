// Skills: the verbs goals are made of, each a short sequence of what the Player (azaleajs:player) already does, done the
// way a player does it on a stock server (clicks, digs, right-clicks; no commands). Each takes the player first and
// resolves { ok, ... } with a `reason` when it did not manage.
//   import { craft, smelt, mineAndCollect, bestToolFor, store, withdraw, sleep, digStairs, chase } from 'azaleajs:skills';
//   import { till, plant, harvest, fish, breed, tame, shear, milk, trade, enchant, anvil, brew, loot, ride } from 'azaleajs:skills';
//
// One file per skill under js/azaleajs/skills/ (`azaleajs:skills/craft`...); a file of the same path in a --scripts
// folder (azaleajs/skills/craft.js) replaces the bundled one.

export { craft, planCraft, chooseRecipes, missingFor, recipeCells } from 'azaleajs:skills/craft';
export { smelt, takeOutput, fuels, chooseCooking } from 'azaleajs:skills/smelt';
export { bestToolFor, canHarvest, toolsNeededFor, equipBestTool } from 'azaleajs:skills/tools';
export { mineAndCollect, collectDrops } from 'azaleajs:skills/mine';
export { store, withdraw, contents, loot, worthOf } from 'azaleajs:skills/chest';
export { sleep } from 'azaleajs:skills/sleep';
export { digStairs, digUp, tunnel } from 'azaleajs:skills/dig';
export { placeAt, buildingBlocks, BUILDING_BLOCKS } from 'azaleajs:skills/build';
export { chase, pickPrey, swingMillis } from 'azaleajs:skills/combat';
export { hold, useOnBlock, useOnEntity, fillFrom, pour, liquidSource } from 'azaleajs:skills/use';
export { till, plant, harvest, boneMeal, mature, cropOf, cropsFor, maxAge, farmSpots, bestHoe, tillable, SEEDS } from 'azaleajs:skills/farm';
export { fish, fishingSpot } from 'azaleajs:skills/fish';
export { breed, breedFood, tame, tamingOf, needsTaming, shear, milk, adults, TAMING } from 'azaleajs:skills/animals';
export { openTrades, trade, priceOf, canAfford } from 'azaleajs:skills/trade';
export { enchant, anvil, grindstone, brew, smith } from 'azaleajs:skills/stations';
export { putDown, writeSign, writeBook, pressBlock, ride, dismount, openSpot } from 'azaleajs:skills/place';
export { counts, countOf, approach, exposed, stationNear, placeFromInventory, overlapsBody, clickable } from 'azaleajs:skills/common';
