// Out of air: swims up (jump held, looking up, forward) until it breathes again or leaves the water.
import { Reaction } from 'azaleajs:reactions';
import { sleep } from 'azaleajs:player';
import { WalkDirection } from 'azaleajs:client';

export class Drowning extends Reaction {
  static id = 'drowning';
  static description = 'swims up for air when its breath runs low';
  static defaults = { lowAir: 10, swimMillis: 4000 };

  trigger(perception) {
    const underwater = perception.eyesInWater || perception.inWater;
    if (!underwater || perception.air >= this.options.lowAir) {
      return 0;
    }
    return 0.6 + 0.4 * (1 - perception.air / this.options.lowAir);
  }

  armed(perception) {
    return perception.eyesInWater && perception.air < 20;
  }

  async run(ctx) {
    const client = ctx.client;
    client.stopPathfinding?.(true);
    const { yRot } = client.direction();
    client.setDirection(yRot, -60);
    client.setJumping(true);
    client.walk(WalkDirection.Forward);
    const until = Date.now() + this.options.swimMillis;
    try {
      while (!ctx.stopping && Date.now() < until) {
        await sleep(100);
        if (client.airSupply() >= 18 || !client.physics().inWater) {
          break;
        }
      }
    } finally {
      client.setJumping(false);
      client.stopMoving();
      client.setDirection(yRot, 0);
    }
  }
}
