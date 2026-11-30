// Small random steps on the controls (no path finding), a new direction now and then. The cheapest bot that still
// moves: movement packets and the tracker.
import { Archetype } from 'azaleajs:archetype';

export class RandomWalk extends Archetype {
  static id = 'random-walk';
  static description = 'random short steps on the controls, no path finding';
  static defaults = { stepMillis: 750 };

  async step() {
    const yRot = this.random() * 360 - 180;
    const covered = await this.act('step', () => this.player.walkStraight(yRot, this.options.stepMillis * (0.5 + this.random()), false));
    this.count('blocks-walked', Math.round(covered ?? 0));
    await this.pause(100 + this.random() * 400);
  }
}
