// A block in its head (gravel or sand that fell on it on a staircase, a block it was pushed into): it digs it out at
// once, with whatever tool it has (by hand if it must), and the one at its feet too when that is solid.
import { Reaction } from 'azaleajs:reactions';
import { HAZARD } from 'azaleajs:senses';
import { equipBestTool } from 'azaleajs:skills';

export class Suffocation extends Reaction {
  static id = 'suffocation';
  static description = 'digs out the block in its head (fallen gravel or sand)';

  trigger(perception) {
    return perception.hazards & HAZARD.SUFFOCATING ? 0.95 : 0;
  }

  armed(perception) {
    return (perception.hazards & HAZARD.SUFFOCATING) !== 0;
  }

  async run(ctx) {
    const player = ctx.player;
    const here = player.position();
    const x = Math.floor(here.x);
    const y = Math.floor(here.y + 0.2);
    const z = Math.floor(here.z);
    for (const cell of [{ x, y: y + 1, z }, { x, y, z }]) {
      if (ctx.stopping) {
        return;
      }
      const block = player.blockAt(cell);
      if (!block || !block.fullCube || block.liquid || !block.diggable) {
        continue;
      }
      await equipBestTool(player, block);
      if (await player.dig(block)) {
        ctx.count('dug-out');
      }
    }
  }
}
