// Which of the player's items to mine a block with, from vanilla's tool components (azaleajs:registry `mining`): a tool
// the block drops with, the fastest of those; else the fastest tool; else the hand.
//   import { bestToolFor, equipBestTool } from 'azaleajs:skills';
//   bestToolFor(player, 'iron_ore')    // { item: 'stone_pickaxe', correct: true, ticks: 60 }, or null for the hand

import { registry } from 'azaleajs:registry';
import { counts } from 'azaleajs:skills/common';

function blockName(block) {
  return String(typeof block === 'string' ? block : block.kind).replace(/^minecraft:/, '');
}

// The best tool the player carries for the block: { item, correct, ticks } (`correct`: the block drops with it;
// `ticks`: an unenchanted dig on the ground), or null when the hand is as good. `have` defaults to the player's items.
export function bestToolFor(player, block, have = null) {
  const mining = registry().mining(blockName(block));
  if (mining === null) {
    return null;
  }
  const carried = have ?? counts(player);
  // `mining.tools` is ordered correct first, then fastest.
  const tool = mining.tools.find((candidate) => (carried.get(candidate.item) ?? 0) > 0);
  return tool ? { item: tool.item, correct: tool.correct, ticks: tool.ticks } : null;
}

// Whether the block drops anything with what the player carries (no tool needed, or a correct one on hand).
export function canHarvest(player, block, have = null) {
  const mining = registry().mining(blockName(block));
  if (mining === null) {
    return false;
  }
  return !mining.requiresTool || bestToolFor(player, block, have)?.correct === true;
}

// The weakest tools that harvest the block (for a goal to obtain one): ['wooden_pickaxe'], or [] when none is needed.
export function toolsNeededFor(block) {
  const mining = registry().mining(blockName(block));
  if (mining === null || !mining.requiresTool) {
    return [];
  }
  const correct = mining.tools.filter((tool) => tool.correct);
  const slowest = Math.min(...correct.map((tool) => tool.speed));
  return correct.filter((tool) => tool.speed === slowest).map((tool) => tool.item);
}

// Puts the best tool for the block in the hand (nothing changes when the hand is best). Resolves the tool, or null.
export async function equipBestTool(player, block) {
  const tool = bestToolFor(player, block);
  if (tool !== null && player.heldItem() !== tool.item) {
    await player.client.equip(tool.item);
  }
  return tool;
}
