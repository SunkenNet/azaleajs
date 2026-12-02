// Loot: the containers of a structure it came upon (a temple's chests, a shipwreck's, a camp's barrels, a village
// house's), opened and emptied of what is worth carrying by item class and tier (treasure, gear, food, the materials
// goals need; azaleajs:skills worthOf), each container once. A desert temple's chests, round a pressure plate over
// TNT, are let be.
import { Goal } from 'azaleajs:goals';
import { lootable } from 'azaleajs:landmarks';
import { loot } from 'azaleajs:skills';
import { Vec3 } from 'azaleajs:vec3';

export class Loot extends Goal {
  static id = 'loot';
  static facet = 'exploration';
  static description = 'empties the containers of structures it found of what is worth carrying';
  static defaults = { minWorth: 3, maxDistance: 160 };

  static covers() {
    return { advancement: [] };
  }

  target(ctx) {
    const found = lootable(ctx);
    return found && ctx.player.distanceTo(found.container) < this.params.maxDistance ? found : null;
  }

  // Done when it took something: a container it could not get to, or that held nothing worth carrying, is no loot.
  done() {
    return Boolean(this.state.looted);
  }

  reachability(ctx) {
    return this.target(ctx) === null ? 0 : 1;
  }

  trapped(player, at) {
    try {
      return player.client.world().findBlocks(['tnt'], { maxDistance: 5, count: 1, origin: at }).length > 0
        && player.client.world().findBlocks(['stone_pressure_plate'], { maxDistance: 6, count: 1, origin: at }).length > 0;
    } catch {
      return false;
    }
  }

  // A chest it knows of and has not opened is worth the walk.
  opportunity() {
    return 3;
  }

  async run(ctx) {
    const found = this.target(ctx);
    if (found === null) {
      return { ok: false, reason: 'nothing left to loot' };
    }
    const { landmark, container } = found;
    const player = ctx.player;
    const at = new Vec3(container.x, container.y, container.z);
    const block = player.blockAt(at);
    if (block && /^suspicious_/.test(block.kind)) {
      // Brushed, not opened: the archaeology goal's.
      container.looted = true;
      return { ok: true };
    }
    // A desert temple's chests sit round a pressure plate over TNT: a bot has no way down that does not cross the
    // plate's room, so those chests are let be (counted); a jungle temple's tripwire only shoots arrows.
    if (this.trapped(player, at)) {
      container.looted = true;
      ctx.count('loot.trap-skipped');
      return { ok: true };
    }
    const outcome = await player.goto(at, 2, 90000);
    if (ctx.stopping) {
      return { ok: false, reason: 'stopped' };
    }
    if (outcome !== 'arrived' && player.distanceTo(at) > 4) {
      container.looted = true;
      return { ok: false, reason: 'could not get to it: ' + outcome };
    }
    const result = await loot(player, at, { minWorth: this.params.minWorth });
    container.looted = true;
    if (result.ok) {
      const taken = Object.entries(result.moved ?? {}).filter(([, count]) => count > 0);
      this.state.looted = this.state.looted || taken.length > 0;
      ctx.count('looted.' + landmark.structure);
      ctx.log('looted ' + landmark.structure + ': ' + taken.map(([kind, count]) => kind + ' x' + count).join(', '));
    }
    return result;
  }
}
