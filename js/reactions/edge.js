// An edge: moving fast toward a drop of more than three blocks (knocked back, running on the keys) it stops and
// crouches, which keeps a player from walking off; falling, with a water bucket, it aims at the ground and pours.
import { Reaction } from 'azaleajs:reactions';
import { sleep } from 'azaleajs:player';

// Edge bits of the scan (azaleajs_engine::classes): +z, -z, +x, -x, then the diagonals.
const DIRECTIONS = [[0, 1], [0, -1], [1, 0], [-1, 0], [1, 1], [1, -1], [-1, 1], [-1, -1]];

export class Edge extends Reaction {
  static id = 'edge';
  static description = 'stops and crouches at a cliff it is moving toward; pours water when falling with a bucket';
  static defaults = { fallBlocks: 4, crouchMillis: 700 };

  trigger(perception) {
    if (perception.falling && perception.fallDistance > this.options.fallBlocks && this.hasBucket()) {
      return 0.9;
    }
    if (perception.edges === 0 || perception.falling || perception.inWater) {
      return 0;
    }
    // Only when not on a path (the path finder plans its own drops); asked last, as the path is the dearest to read.
    return this.towardEdge(perception.edges) && !(this.client.pathfinderState?.()?.hasGoal ?? false) ? 0.75 : 0;
  }

  // Whether it moves toward one of the edges.
  towardEdge(edges) {
    const velocity = this.client.physics().velocity;
    const speed = Math.hypot(velocity.x, velocity.z);
    if (speed < 0.12) {
      return false;
    }
    for (let bit = 0; bit < DIRECTIONS.length; bit++) {
      if ((edges & (1 << bit)) === 0) {
        continue;
      }
      const [dx, dz] = DIRECTIONS[bit];
      if ((dx * velocity.x + dz * velocity.z) / (Math.hypot(dx, dz) * speed) > 0.7) {
        return true;
      }
    }
    return false;
  }

  armed(perception) {
    return perception.falling || perception.edges !== 0;
  }

  hasBucket() {
    try {
      return this.client.inventory().playerItems().some((item) => item.kind === 'water_bucket');
    } catch {
      return false;
    }
  }

  async run(ctx) {
    const client = ctx.client;
    if (ctx.perception.falling && this.hasBucket()) {
      ctx.count('bucket');
      await client.equip('water_bucket');
      const { yRot } = client.direction();
      client.setDirection(yRot, 90);
      while (!ctx.stopping && !client.physics().onGround && !client.physics().inWater) {
        client.useItem?.();
        await sleep(50);
      }
      return;
    }
    client.stopMoving();
    client.setCrouching(true);
    await sleep(this.options.crouchMillis);
    client.setCrouching(false);
  }
}
