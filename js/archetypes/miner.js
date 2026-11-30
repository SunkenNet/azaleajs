// A player digging: walks to the nearest block it wants (stone, ores, logs, dirt by default), breaks it and picks up
// what drops, up to `maxBlocks` so a run on a live map stays small. A block that comes back after it broke it was
// protected; that is counted, not reported. It tests block breaking, drops, tools and protection.
//
// By default (no `rules`) it takes the nearest block of `blocks` within `searchRadius`, walked to by an ordinary route,
// and a random walk near home when there is none.
//
// `rules: 'open'` chooses more like a player instead: ores first, then the rest, only blocks with an open face and
// quick enough to dig by hand (`maxDigSeconds`, 8), walked to by a route that digs through what is in the way, blocks
// it could not reach skipped; and when nothing it wants is near, it branch-mines a staircase down and on along one axis
// (`tunnelSteps`, 6) instead of only searching (`tunnel: false` turns that off).
//
// In a load run (`rules: 'load'`, its loadDefaults) it digs by findDig and tunnel (azaleajs:routines), with no cap
// (`maxBlocks: 0`): any block with an open face within 4 (then 9) blocks that a bare hand breaks within 160 ticks, ores
// first (12), then ground (5), logs (4), the rest (1), leaves last, the nearer and quicker the better; walked to by a
// route that digs its way; and when there is none, a tunnel along its heading, a step down a block until a depth of
// 12-51 (never within 6 of the world's floor), then level, 12 to 23 blocks, stopping short of holes, water and lava.
import { Archetype } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';
import { registry } from 'azaleajs:registry';
import { RadiusGoal } from 'azaleajs:client';
import { digTask, findDig, lostWalk, tunnel } from 'azaleajs:routines';

const NATURAL = ['stone', 'cobblestone', 'deepslate', 'dirt', 'grass_block', 'sand', 'gravel', 'oak_log', 'birch_log',
  'spruce_log', 'coal_ore', 'iron_ore', 'copper_ore', 'deepslate_iron_ore', 'deepslate_coal_ore'];
// The nearest blocks of the wanted kinds looked at for an open face; the surface round a player is in the first few.
const CANDIDATES = 256;
const UNREACHABLE_KEPT = 64;
const PICKUP_BLOCKS = 1;
const APPROACH_MILLIS = 15000;
const SIDES = [[0, 1, 0], [0, -1, 0], [1, 0, 0], [-1, 0, 0], [0, 0, 1], [0, 0, -1]];

// How long a bare hand takes to break the block (vanilla: hardness × 1.5 s, × 5 s when it needs a tool).
export function bareHandSeconds(data) {
  return data.hardness * (data.requiresTool ? 5 : 1.5);
}

export class Miner extends Archetype {

  static id = 'miner';
  static description = 'breaks nearby natural blocks and collects the drops (up to maxBlocks)';
  // blocks: the block kinds it digs. searchRadius: how far it looks for one. maxBlocks: its cap (0: none). rules:
  // unset, 'open' or 'load' (see above); the open rules' own options (tunnel, tunnelSteps, maxDigSeconds) apply only
  // to them.
  static defaults = { blocks: NATURAL, searchRadius: 16, maxBlocks: 32 };
  static loadDefaults = { rules: 'load', maxBlocks: 0 };

  async setup() {
    this.broken = 0;
    // Blocks it walked to and could not reach, skipped from then on (the oldest forgotten past UNREACHABLE_KEPT).
    this.unreachable = new Set();
  }

  // The nearest block of these kinds that a player can see, one with a face open to the air (not under water), and not
  // the block under its own feet. Otherwise the nearest ore is often one buried a few blocks under the grass, which no
  // walk reaches (the path finder would search the whole loaded world for it, every time). Outside creative it leaves
  // blocks a bare hand takes longer than `maxDigSeconds` on (8 s: stone yes, ores and deepslate no).
  nearestOpenBlock(kinds, maxDistance) {
    const creative = this.client.gameMode() === 'creative';
    const known = kinds.filter((kind) => {
      const data = registry().block(kind);
      return data !== null && (creative || bareHandSeconds(data) <= (this.options.maxDigSeconds ?? 8));
    });
    if (known.length === 0) {
      return null;
    }
    const under = this.player.position().floored().offset(0, -1, 0);
    const positions = this.client.world().findBlocks(known, { maxDistance, count: CANDIDATES });
    for (const position of positions) {
      if (position.equals(under) || this.unreachable.has(position.toString())) {
        continue;
      }
      if (this.isOpen(position)) {
        return this.player.blockAt(position);
      }
    }
    return null;
  }

  // A route to the block that digs what is in the way (an ore that opens into a cave under the grass is reached by
  // digging down to it); azalea's path finder with mining allowed. Resolves as Player.goto.
  async approach(position) {
    const timer = setTimeout(() => this.client.stopPathfinding(true), APPROACH_MILLIS);
    try {
      const result = await this.client.goto(new RadiusGoal(position, 2), { allowMining: true });
      return result.reached ? 'arrived' : 'not reached';
    } finally {
      clearTimeout(timer);
    }
  }

  isOpen(position) {
    for (const [dx, dy, dz] of SIDES) {
      const side = this.player.blockAt(position.offset(dx, dy, dz));
      if (side && side.shape === 'empty' && !side.liquid) {
        return true;
      }
    }
    return false;
  }

  remember(set, position) {
    if (set.size >= UNREACHABLE_KEPT) {
      set.delete(set.values().next().value);
    }
    set.add(position.toString());
  }

  // Whether it broke all it may (maxBlocks; 0 or less is no cap).
  get done() {
    return this.options.maxBlocks > 0 && this.broken >= this.options.maxBlocks;
  }

  utility(perception) {
    if (this.done || perception.threat !== null) {
      return 0;
    }
    return 0.05 + 0.25 * this.traits.greed;
  }

  async step() {
    if (this.options.rules === 'load') {
      await this.loadStep();
      return;
    }
    if (this.options.rules === 'open') {
      await this.openStep();
      return;
    }
    await this.nearestStep();
  }

  // The default rules: the nearest wanted block, walked to by an ordinary route.
  async nearestStep() {
    if (this.broken >= this.options.maxBlocks) {
      await this.pause(5000);
      return;
    }
    const block = this.player.nearestBlock(this.options.blocks, this.options.searchRadius);
    if (block === null) {
      this.count('nothing-to-mine');
      const point = this.player.randomPointNear(16, this.home);
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 15000));
      return;
    }
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.player.goto(block.position, 2, 15000));
      if (!this.player.canReach(block)) {
        this.count('unreachable');
        return;
      }
    }
    if (!this.bot.canDigBlock(block)) {
      this.count('undiggable');
      return;
    }
    const position = block.position.clone();
    const dug = await this.act('dig', () => this.player.dig(block));
    if (!dug) {
      this.count('cut-short');
      return;
    }
    await sleep(300);
    const after = this.player.blockAt(position);
    if (after && after.name === block.name) {
      this.count('protected');
      await this.pause(2000);
      return;
    }
    this.broken++;
    this.count('broken');
    const drop = this.player.nearestDroppedItem(6);
    if (drop !== null) {
      await this.act('collect', () => this.player.goto(drop.position, 0.5, 5000));
    }
  }

  // The open rules (see the top of this file).
  async openStep() {
    if (this.done) {
      await this.pause(5000);
      return;
    }
    const ores = this.options.blocks.filter((name) => name.endsWith('_ore'));
    let block = ores.length > 0 ? this.nearestOpenBlock(ores, Math.min(8, this.options.searchRadius)) : null;
    if (block === null) {
      block = this.nearestOpenBlock(this.options.blocks, this.options.searchRadius);
    }
    if (block === null && this.options.tunnel !== false) {
      this.count('nothing-to-mine');
      await this.branchMine();
      return;
    }
    if (block === null) {
      this.count('nothing-to-mine');
      const point = this.player.randomPointNear(16, this.home);
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 15000));
      return;
    }
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.approach(block.position));
      if (!this.player.canReach(block)) {
        this.unreachable.add(block.position.toString());
        this.count('unreachable');
        this.remember(this.unreachable, block.position);
        return;
      }
    }
    if (!this.client.canMine(block)) {
      this.count('undiggable');
      return;
    }
    const position = block.position.clone();
    const dug = await this.act('dig', () => this.player.dig(block));
    if (!dug) {
      this.count('cut-short');
      return;
    }
    await sleep(300);
    const after = this.player.blockAt(position);
    if (after && after.kind === block.kind) {
      this.count('protected');
      await this.pause(2000);
      return;
    }
    this.broken++;
    this.count('broken');
    await this.collectDrops();
  }

  // One load-run choice: the best block near, else a tunnel.
  async loadStep() {
    if (await lostWalk(this)) {
      return;
    }
    const position = findDig(this, 4, 'any') ?? findDig(this, 9, 'any');
    if (position !== null) {
      if (await digTask(this, position, 600, { allowMining: true })) {
        this.broken++;
        this.count('broken');
      }
      return;
    }
    this.count('nothing-to-mine');
    const minY = this.client.dimension() === 'minecraft:overworld' ? -64 : 0;
    await this.act('branch-mine', () => tunnel(this, { minY }));
  }

  // A branch mine along one axis, each step digs the two blocks in front (and the one below them while it goes
  // down), then walks in; down one block a step until 12 blocks below where it started, then level.
  async branchMine() {
    const axes = [[1, 0], [-1, 0], [0, 1], [0, -1]];
    if (this.tunnelAxis === undefined || this.chance(1 / 3)) {
      this.tunnelAxis = this.pick(axes);
      this.tunnelFloor = Math.floor(this.player.position().y) - 12;
    }
    const [dx, dz] = this.tunnelAxis;
    for (let step = 0; step < (this.options.tunnelSteps ?? 6) && !this.stopping; step++) {
      const feet = this.player.position().floored();
      const down = feet.y > this.tunnelFloor ? -1 : 0;
      const front = feet.offset(dx, down, dz);
      const cells = [front.offset(0, 1, 0), front];
      if (down < 0) {
        cells.unshift(feet.offset(dx, 1, dz));
      }
      for (const cell of cells) {
        const block = this.player.blockAt(cell);
        if (!block || block.isAir() || block.shape === 'empty') {
          continue;
        }
        if (block.liquid || block.kind === 'lava' || block.kind === 'water' || block.kind === 'bedrock') {
          this.count('tunnel-blocked');
          this.tunnelAxis = this.pick(axes);
          return;
        }
        const dug = await this.act('tunnel', () => this.player.dig(block));
        if (dug) {
          this.broken++;
          this.count('broken');
        }
      }
      const floor = this.player.blockAt(front.offset(0, -1, 0));
      if (!floor || floor.shape === 'empty') {
        this.count('tunnel-blocked');
        this.tunnelAxis = this.pick(axes);
        return;
      }
      await this.player.goto(front.offset(0.5, 0, 0.5), 0.8, 4000);
    }
  }

  async collectDrops() {
    const drop = this.player.nearestDroppedItem(6);
    if (drop === null || this.player.distanceTo(drop.position) <= PICKUP_BLOCKS) {
      return;
    }
    // Into the drop's block or one beside it: a player picks up what is within a block of it. azalea's goal of 0.5 is
    // that one block only, and a drop that lands in the hole it dug is often a block it can't stand in.
    await this.act('collect', () => this.player.goto(drop.position, 1, 5000));
  }
}
