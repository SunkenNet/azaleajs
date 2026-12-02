// Burning, or standing in fire: into water when it knows some within reach, else off the fire and on the move until it
// goes out.
import { Reaction, runFrom } from 'azaleajs:reactions';
import { HAZARD } from 'azaleajs:senses';
import { sleep } from 'azaleajs:player';
import { Vec3 } from 'azaleajs:vec3';

export class Fire extends Reaction {
  static id = 'fire';
  static description = 'puts itself out in water, or steps off the fire';
  static defaults = { waterRange: 8, burnMillis: 5000 };

  trigger(perception) {
    if (perception.inLava) {
      return 0;
    }
    if (perception.hazards & HAZARD.FIRE) {
      return 0.8;
    }
    if (perception.onFire) {
      return perception.health < 8 ? 0.95 : 0.7;
    }
    return 0;
  }

  armed(perception) {
    return perception.onFire;
  }

  async run(ctx) {
    const player = ctx.player;
    const here = player.position();
    const water = ctx.perception.places.nearest('liquid', here, { accept: (x, y, z) => Math.hypot(x - here.x, z - here.z) <= this.options.waterRange });
    if (water !== null) {
      ctx.count('to-water');
      await player.goto(new Vec3(water.x + 0.5, water.y, water.z + 0.5), 0.5, 4000);
      return;
    }
    const hazard = ctx.perception.nearestHazard;
    const from = hazard.tier > 0 ? new Vec3(hazard.x + 0.5, hazard.y, hazard.z + 0.5) : here.offset(Math.random() - 0.5, 0, Math.random() - 0.5);
    await runFrom(player, from, 1200, true);
    const until = Date.now() + this.options.burnMillis;
    while (!ctx.stopping && Date.now() < until && player.client.onFire()) {
      await sleep(200);
    }
  }
}
