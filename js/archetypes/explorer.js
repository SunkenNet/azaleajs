// A player that keeps heading out in one direction, loading chunks nobody has seen yet, and turns back when it is
// `maxDistance` from home (0: never). It tests chunk loading and world generation under a moving player.
//
// By default it walks legs of `legBlocks` (32) and turns back past 256 blocks. In a load run (`load`, its
// loadDefaults) it walks legs of 48 to 128 blocks (`legMin`..`legMax`), its heading drifting up to 40 degrees each
// leg, with no limit unless --explore-radius gives one, and turns back towards home give or take 30 degrees.
import { Archetype } from 'azaleajs:archetype';

// A load run's drift of the heading each leg, and its spread round home when it turns back (the whole range).
const LEG_DRIFT = (80 * Math.PI) / 180;
const HOMEWARD_SPREAD = (60 * Math.PI) / 180;

export class Explorer extends Archetype {

  static id = 'explorer';
  static description = 'heads outward to load new chunks, then turns back';
  // legBlocks: the length of a leg. maxDistance: how far from home it turns back (0: never). legMin..legMax: a range
  // of leg lengths that replaces legBlocks when both are given.
  static defaults = { legBlocks: 32, maxDistance: 256 };
  static loadDefaults = { legMin: 48, legMax: 128, maxDistance: 0 };

  async setup() {
    this.heading = this.random() * Math.PI * 2;
  }

  utility(perception) {
    if (perception.threat !== null) {
      return 0.03;
    }
    return 0.05 + 0.3 * this.traits.curiosity;
  }

  // How far the next leg goes: legMin..legMax when both are set, else legBlocks.
  legLength() {
    const min = Number(this.options.legMin);
    const max = Number(this.options.legMax);
    if (this.options.legMin !== null && this.options.legMin !== undefined && Number.isFinite(min) && Number.isFinite(max) && max >= min) {
      return min + this.random() * (max - min);
    }
    return this.options.legBlocks;
  }

  // The heading of the next leg: home when past maxDistance (0 or less: no limit), else a little drift.
  nextHeading(here) {
    const limit = Number(this.options.maxDistance) || 0;
    const fromHome = Math.hypot(here.x - this.home.x, here.z - this.home.z);
    if (limit > 0 && fromHome > limit) {
      const homeward = Math.atan2(this.home.z - here.z, this.home.x - here.x);
      this.count('turned-back');
      return homeward + (this.options.load ? (this.random() - 0.5) * HOMEWARD_SPREAD : 0);
    }
    if (this.options.load) {
      return this.heading + (this.random() - 0.5) * LEG_DRIFT;
    }
    if (this.chance(0.2)) {
      return this.heading + (this.random() - 0.5) * Math.PI / 2;
    }
    return this.heading;
  }

  async step() {
    const here = this.player.position();
    this.heading = this.nextHeading(here);
    const leg = this.legLength();
    const x = here.x + Math.cos(this.heading) * leg;
    const z = here.z + Math.sin(this.heading) * leg;
    // A load run gives a leg 12 ticks a block and 20 s more, and calls it reached within 4 blocks.
    const range = this.options.load ? 4 : 3;
    const timeout = this.options.load ? leg * 600 + 20000 : 30000;
    const outcome = await this.act('leg', () => this.player.gotoXZ(x, z, range, timeout));
    if (outcome !== 'arrived' && !this.interrupted) {
      this.heading += Math.PI / 2;
      this.count('blocked');
    }
    const after = this.player.position();
    this.count('blocks-travelled', Math.round(Math.hypot(after.x - here.x, after.z - here.z)));
  }
}
