// Explore: walks `legs` long legs round home, loading new ground (and seeing what is on it).
import { Goal, explore } from 'azaleajs:goals';

export class Explore extends Goal {
  static id = 'explore';
  static facet = 'exploration';
  static description = 'walks `legs` legs of 40 to 110 blocks round home';
  static defaults = { legs: 3 };

  static covers() {
    return { dimension: ['overworld'] };
  }

  done() {
    return (this.state.legs ?? 0) >= this.params.legs;
  }

  async run(ctx) {
    const result = await explore(ctx);
    if (!ctx.stopping) {
      this.state.legs = (this.state.legs ?? 0) + 1;
    }
    return { ok: true, reason: result.reason };
  }
}
