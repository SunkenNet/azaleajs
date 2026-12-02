// Furnace: a furnace placed at home (made from cobblestone if it has none), remembered as its station.
import { Goal, obtain, carried } from 'azaleajs:goals';
import { placeFromInventory } from 'azaleajs:skills';

export class Furnace extends Goal {
  static id = 'furnace';
  static facet = 'story';
  static description = 'places a furnace at home';

  done(ctx) {
    const at = ctx.progress.stations.furnace;
    if (!at) {
      return false;
    }
    const block = ctx.player.blockAt(at);
    return block === null || block.kind === 'furnace';
  }

  async run(ctx) {
    if (carried(ctx, 'furnace') === 0) {
      ctx.noteStations();
      if (this.done(ctx)) {
        return { ok: true };
      }
      const result = await obtain(ctx, 'furnace', 1);
      if (!result.ok) {
        return result;
      }
    }
    const home = ctx.progress.home;
    if (home && ctx.player.distanceTo(home) > 6) {
      await ctx.player.goto(home, 3, 60000);
    }
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    const placed = await placeFromInventory(ctx.player, 'furnace');
    if (placed === null) {
      return { ok: false, reason: 'nowhere to place it' };
    }
    ctx.progress.stations.furnace = { x: placed.x, y: placed.y, z: placed.z };
    return { ok: true };
  }
}
