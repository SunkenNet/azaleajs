// A crowd: gathers at the rally point (the `rally` option, --rally X,Y,Z; else where the first bot of the process, of
// any archetype, was placed) and mills about: a spot up to `spread` (8) blocks from it (whole blocks), walked to
// within 1.5 (2 from its middle) for at most 30 s (600 ticks), then a stand of 2-10 s (40-199 ticks) glancing round,
// and the next spot. It tests many players in sight of each other: the entity tracker's n^2.
import { Archetype } from 'azaleajs:archetype';
import { blockGoal, goRoute, idleTicks, lostWalk } from 'azaleajs:routines';

// Where every bot of the process offers its first position (run.js); the first offer stays.
export const RALLY_KEY = 'crowd.rally';

export class Crowd extends Archetype {
  static id = 'crowd';
  static description = 'gathers at the rally point (--rally X,Y,Z, or where the first bot was placed) and mills about';
  static defaults = { rally: null, spread: 8 };

  async setup() {
    if (this.options.rally) {
      this.rally = this.options.rally;
      return;
    }
    const here = this.player.position();
    this.rally = this.player.sharedSetIfAbsent(RALLY_KEY, { x: Math.floor(here.x), y: Math.floor(here.y + 0.2), z: Math.floor(here.z) });
  }

  utility() {
    return 0.1 + 0.3 * this.traits.sociability;
  }

  async step() {
    if (await lostWalk(this)) {
      return;
    }
    if (!this.rally) {
      await idleTicks(this, 40);
      return;
    }
    const spread = Math.floor(this.options.spread);
    const x = Math.floor(this.rally.x) + Math.floor(this.random() * (2 * spread + 1)) - spread;
    const z = Math.floor(this.rally.z) + Math.floor(this.random() * (2 * spread + 1)) - spread;
    const outcome = await this.act('mill', () => goRoute(this, blockGoal(x, 0, z, 1.5, true), 600));
    this.count(outcome === 'arrived' ? 'arrived' : 'gave-up');
    await idleTicks(this, 40 + Math.floor(this.random() * 160));
  }
}
