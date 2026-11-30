// A player placing blocks: holds a block from its inventory (`blocks`, else any block it has) and stacks a small
// pillar beside itself, then breaks everything it placed when the run ends, so a live map is left as it was. A
// placement the server refused is counted as protected. It tests block placing, protection and block updates.
//
// In a load run (`rules: 'load'`, its loadDefaults) it builds endlessly: with 8 blocks in its hotbar (any in creative,
// where it takes one stack of `buildItem` from the creative inventory) it picks a site 4 blocks round where it stands
// and a budget of 16-63 blocks, and builds a wall ring 2-3 blocks out and a pillar in the middle, the lowest course
// first, one block every 4-7 ticks; out of blocks it digs quick ground within 5 (then 10) blocks and walks onto the
// drop; with none near it heads out 16-40 blocks. It leaves what it built standing, and has no cap.
//
// Out of blocks, the default builder waits. `gather: true` makes it get some: a stack of `buildItem` (cobblestone) in
// creative, else ground blocks (`gatherFrom`) dug by hand.
import { Archetype } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';
import { registry } from 'azaleajs:registry';
import { TICK_MILLIS, blockGoal, digTask, exploreLeg, feetOf, findDig, findPlace, goRoute, lostWalk, terrainOf } from 'azaleajs:routines';

const BUILD_ITEM = 'cobblestone';
const GATHER_FROM = ['dirt', 'grass_block', 'sand', 'gravel', 'coarse_dirt', 'podzol', 'mud', 'snow_block'];

export class Builder extends Archetype {

  static id = 'builder';
  static description = 'places a few blocks near itself and removes them at the end';
  // blocks: the block kinds it builds with (null: any). height: the pillar's height. maxBlocks: how many it places in
  // all. rules: unset, or 'load' (see above). buildItem: the creative block. gather, gatherFrom: see above.
  static defaults = { blocks: null, height: 3, maxBlocks: 24 };
  static loadDefaults = { rules: 'load', buildItem: BUILD_ITEM };

  async setup() {
    this.placed = [];
  }

  async holdBlock() {
    for (const item of this.player.items()) {
      const wanted = this.options.blocks === null || this.options.blocks.includes(item.kind);
      if (wanted && registry().block(item.kind)) {
        await this.client.equip(item.kind);
        return true;
      }
    }
    return false;
  }

  async step() {
    if (this.options.rules === 'load') {
      await this.loadStep();
      return;
    }
    if (this.placed.length >= this.options.maxBlocks) {
      await this.pause(5000);
      return;
    }
    if (!(await this.holdBlock())) {
      if (this.options.gather && (await this.getBlocks())) {
        return;
      }
      this.count('no-blocks');
      await this.pause(10000);
      return;
    }
    const here = this.player.position().floored();
    let below = this.player.blockAt(here.offset(1, -1, 0));
    for (let level = 0; level < this.options.height && below; level++) {
      const placed = await this.act('place', () => this.player.placeOn(below));
      await sleep(200);
      // Refused when the block there is air (not one it could not read).
      if (!placed || this.player.blockAt(placed)?.name === 'air') {
        this.count('protected');
        break;
      }
      this.placed.push(placed);
      this.count('placed');
      below = this.player.blockAt(placed);
    }
    const point = this.player.randomPointNear(8, this.home);
    await this.act('move', () => this.player.gotoXZ(point.x, point.z, 1, 10000));
  }

  // Gets blocks: in creative a stack of `buildItem` from the creative inventory; in survival it digs ground
  // blocks by hand and picks them up. Resolves true when it did something.
  async getBlocks() {
    if (this.client.gameMode() === 'creative') {
      const slot = 36 + this.client.selectedHotbarSlot();
      this.client.setCreativeSlot(slot, this.options.buildItem ?? BUILD_ITEM, 64);
      this.count('creative-stack');
      await this.pause(500);
      return true;
    }
    const block = this.player.nearestBlock(this.options.gatherFrom ?? GATHER_FROM, 10);
    if (block === null) {
      const point = this.player.randomPointNear(16, this.home);
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 10000));
      return true;
    }
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.player.goto(block.position, 2, 10000));
    }
    const dug = await this.act('gather', () => this.player.dig(block));
    if (dug) {
      this.count('gathered');
      await sleep(300);
      const drop = this.player.nearestDroppedItem(6);
      if (drop !== null) {
        await this.act('collect', () => this.player.goto(drop.position, 0.5, 5000));
      }
    }
    return true;
  }

  // One load-run choice: build at the site while it has blocks, else gather ground blocks, else head out.
  async loadStep() {
    if (await lostWalk(this)) {
      return;
    }
    const creative = this.client.gameMode() === 'creative';
    if (creative && !this.stocked) {
      // The creative inventory's pick: a stack of the build block into hotbar slot 0 (inventory slot 36).
      this.client.setCreativeSlot(36, this.options.buildItem ?? BUILD_ITEM, 64);
      this.stocked = true;
      this.count('creative-stack');
      await this.pause(250);
    }
    const count = this.blockCount();
    const enough = creative || count >= 8 || (this.site && this.budget > 0 && count > 0);
    const slot = enough ? this.blockSlot() : null;
    if (slot !== null) {
      this.client.setSelectedHotbarSlot(slot);
      if (!this.site || this.budget === 0) {
        const feet = feetOf(this.player);
        this.site = feet.offset(Math.floor(this.random() * 9) - 4, 0, Math.floor(this.random() * 9) - 4);
        this.budget = 16 + Math.floor(this.random() * 48);
        this.count('site');
      }
      await this.buildTask(1200);
      return;
    }
    const ground = findDig(this, 5, 'ground') ?? findDig(this, 10, 'ground');
    if (ground !== null) {
      if (await digTask(this, ground, 600, { pickUp: true })) {
        this.count('gathered');
      }
      return;
    }
    await exploreLeg(this, 16, 40);
  }

  // A hotbar stack a load-run builder builds with: a block a body stands on (not a fluid, nothing that hurts).
  placeable(item) {
    const data = item ? registry().block(item.kind) : null;
    if (!data) {
      return false;
    }
    const t = terrainOf(data.defaultState);
    return !t.open && !t.tall && !t.danger && !t.water;
  }

  // The hotbar slot (0-8) of blocks to place, the held one first, or null.
  blockSlot() {
    const menu = this.client.inventory();
    const held = this.client.selectedHotbarSlot();
    if (this.placeable(menu.slots[36 + held])) {
      return held;
    }
    for (let slot = 0; slot < 9; slot++) {
      if (this.placeable(menu.slots[36 + slot])) {
        return slot;
      }
    }
    return null;
  }

  blockCount() {
    const menu = this.client.inventory();
    let count = 0;
    for (let slot = 0; slot < 9; slot++) {
      const item = menu.slots[36 + slot];
      if (this.placeable(item)) {
        count += item.count;
      }
    }
    return count;
  }

  // Places the site's next block every 4-7 ticks until the budget, the blocks or the site run
  // out (walking back to the site when it is out of reach), at most `ticks`.
  async buildTask(ticks) {
    const until = Date.now() + ticks * TICK_MILLIS;
    while (!this.stopping && Date.now() < until) {
      const slot = this.blockSlot();
      if (slot === null) {
        return;
      }
      if (slot !== this.client.selectedHotbarSlot()) {
        this.client.setSelectedHotbarSlot(slot);
      }
      if (this.budget <= 0) {
        this.site = null;
        return;
      }
      let place = findPlace(this, this.site);
      if (place === null) {
        const eye = this.client.eyePosition();
        if (eye.distanceTo(this.site.offset(0.5, 0.5, 0.5)) > 3) {
          await this.act('to-site', () => goRoute(this, blockGoal(this.site.x, this.site.y, this.site.z, 2), Math.max(1, Math.round((until - Date.now()) / TICK_MILLIS))));
          place = findPlace(this, this.site);
        }
        if (place === null) {
          // The site is done, or out of reach: the next choice starts another.
          this.count('site-done');
          this.site = null;
          this.budget = 0;
          return;
        }
      }
      this.client.setJumping(this.client.physics().inWater);
      // The click goes now; the server's answer (the block, or a refusal) comes while the hand gets ready again.
      this.client.placeBlock(place.against, place.face).then((state) => this.count(state ? 'placed' : 'refused'), () => {});
      this.count('place');
      this.actions++;
      this.budget--;
      await sleep((4 + Math.floor(this.random() * 4)) * TICK_MILLIS);
    }
  }

  async teardown() {
    if (this.options.rules === 'load') {
      // A load-run builder leaves its walls standing.
      return;
    }
    for (let index = this.placed.length - 1; index >= 0; index--) {
      const block = this.player.blockAt(this.placed[index]);
      if (!block || block.isAir()) {
        continue;
      }
      if (!this.player.canReach(block)) {
        await this.player.goto(block.position, 3, 8000);
      }
      await this.act('clean-up', () => this.player.dig(block));
    }
  }
}
