// A player felling trees: finds a tree within 12 blocks and fells it (the log it can reach, then the logs above it),
// picks up what drops, and explores 24-48 blocks out when there are no trees, up to `maxLogs` (0: no cap).
//
// In a load run (`rules: 'load'`, its loadDefaults) it chooses by findDig (azaleajs:routines): the best log with an
// open face within 12 blocks (2 below to 12 above), the nearer the better; a route into reach, the dig, then a walk
// onto where it was for the drop; with none, a leg of 24-48 blocks along its drifting heading. No cap.
import { Archetype } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';
import { digTask, exploreLeg, findDig, lostWalk } from 'azaleajs:routines';

const LOGS = ['oak_log', 'birch_log', 'spruce_log', 'jungle_log', 'acacia_log', 'dark_oak_log', 'mangrove_log',
  'cherry_log', 'pale_oak_log', 'crimson_stem', 'warped_stem'];

export class Lumberjack extends Archetype {
  static id = 'lumberjack';
  static description = 'finds trees within 12 blocks and fells them, picks up the logs, explores when there are none';
  // logs: the log kinds it fells. searchRadius: how far it looks for one. maxLogs: its cap (0: none). rules: unset, or
  // 'load' (see above).
  static defaults = { logs: LOGS, searchRadius: 12, maxLogs: 64 };
  static loadDefaults = { rules: 'load', maxLogs: 0 };

  async setup() {
    this.felled = 0;
  }

  // Whether it felled all it may (maxLogs; 0 or less is no cap).
  get done() {
    return this.options.maxLogs > 0 && this.felled >= this.options.maxLogs;
  }

  utility(perception) {
    if (perception.threat !== null || this.done) {
      return 0;
    }
    return 0.05 + 0.2 * this.traits.greed;
  }

  async step() {
    if (this.options.rules === 'load') {
      await this.loadStep();
      return;
    }
    if (this.done) {
      await this.pause(5000);
      return;
    }
    const log = this.player.nearestBlock(this.options.logs, this.options.searchRadius);
    if (log === null) {
      this.count('no-trees');
      const angle = this.random() * Math.PI * 2;
      const distance = 24 + this.random() * 24;
      const here = this.player.position();
      await this.act('explore', () => this.player.gotoXZ(here.x + Math.cos(angle) * distance, here.z + Math.sin(angle) * distance, 3, 20000));
      return;
    }
    if (!this.player.canReach(log)) {
      await this.act('approach', () => this.player.goto(log.position, 2, 15000));
    }
    // The log it reaches, then the trunk above it while it is in reach.
    let position = log.position.clone();
    for (let height = 0; height < 8 && !this.stopping; height++) {
      const block = this.player.blockAt(position);
      if (!block || !this.options.logs.includes(block.kind) || !this.player.canReach(block)) {
        break;
      }
      const dug = await this.act('chop', () => this.player.dig(block));
      if (!dug) {
        this.count('cut-short');
        break;
      }
      this.felled++;
      this.count('logs');
      position = position.offset(0, 1, 0);
    }
    await sleep(400);
    const drop = this.player.nearestDroppedItem(8);
    if (drop !== null) {
      await this.act('pick-up', () => this.player.goto(drop.position, 0.5, 5000));
    }
  }

  // One load-run choice: the best log near, else a leg out.
  async loadStep() {
    if (await lostWalk(this)) {
      return;
    }
    const log = findDig(this, 12, 'log');
    if (log === null) {
      this.count('no-trees');
      await exploreLeg(this, 24, 48);
      return;
    }
    if (await digTask(this, log, 800, { pickUp: true })) {
      this.felled++;
      this.count('logs');
    }
  }
}
