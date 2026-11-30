// An AFK player: stands where it spawned, turns its head now and then, and stays connected. It tests that idle
// players are kept (keep-alives, AFK rules) and costs the server almost nothing, so it fills a population cheaply.
import { Archetype } from 'azaleajs:archetype';

export class Idler extends Archetype {

  static id = 'idler';
  static description = 'stands still and looks around; stays online';
  static defaults = { lookEveryMillis: 8000 };

  // A patient bot stands about; nobody stands still while hurt or threatened.
  utility(perception) {
    if (perception.hurtRecently || perception.threat !== null) {
      return 0;
    }
    return 0.05 + 0.25 * this.traits.patience;
  }

  async step() {
    await this.act('look', () => this.player.lookAround());
    await this.pauseBetween(this.options.lookEveryMillis / 2, this.options.lookEveryMillis * 1.5);
  }
}
