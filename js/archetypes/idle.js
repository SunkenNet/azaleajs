// Logs in and stands, swimming up when it is in water. The cost of a connected player: chunks, keepalives, the tab
// list. With `lookRound` (on in a load run) it glances round now and then while it stands (one tick in 80, up to 45
// degrees aside and 15 up or down, turned to as a mouse turns).
//
// With `keepaliveMillis` (a period in ms above 0) it is a player that only stands instead, with no glances and no
// swimming (it never holds jump): every period, at a fixed rate from its join, it moves with no keys held, counted as
// `idle.keepalive`; none in its first half second in the world. azalea runs the body's physics every tick and sends
// its position as vanilla does (when it moved, else at least every 20 ticks), so the period paces the moves, not the
// packets.
import { Archetype } from 'azaleajs:archetype';
import { idleTicks } from 'azaleajs:routines';

// How long the keepalive moves wait after spawning.
const SPAWN_PAUSE_MILLIS = 500;

export class Idle extends Archetype {
  static id = 'idle';
  static description = 'logs in and stands (swims if it must), glancing round now and then in a load run';
  // lookRound: glance round while standing. keepaliveMillis (unset): the period of a keepalive move instead of standing.
  static defaults = { lookRound: false };
  static loadDefaults = { lookRound: true };

  utility() {
    return 0.01;
  }

  async step() {
    if (this.keepaliveMillis > 0) {
      await this.keepaliveStep();
      return;
    }
    let swam = false;
    await idleTicks(this, 20, {
      look: Boolean(this.options.lookRound),
      onTick: () => {
        swam = swam || this.client.physics().inWater || this.client.physics().inLava;
      },
    });
    if (swam) {
      this.count('swam');
    }
    this.count('stood');
  }

  // The period of the keepalive moves in ms; 0 when there are none.
  get keepaliveMillis() {
    const every = Number(this.options.keepaliveMillis);
    return Number.isFinite(every) && every > 0 ? every : 0;
  }

  // The keepalive moves for a second's worth of periods (a period under the archetype loop's step is still kept).
  async keepaliveStep() {
    const every = this.keepaliveMillis;
    const started = Date.now();
    if (this.nextMove === undefined) {
      this.nextMove = started + every;
      this.movesFrom = started + SPAWN_PAUSE_MILLIS;
      this.client.stopMoving();
      this.client.setJumping(false);
    }
    while (!this.stopping && Date.now() - started < 1000) {
      await this.pause(Math.max(0, this.nextMove - Date.now()));
      if (this.stopping) {
        return;
      }
      // A fixed rate: the next period counts from this one's time, not from when this one ran.
      const due = this.nextMove;
      this.nextMove += every;
      if (due < this.movesFrom) {
        continue;
      }
      this.client.stopMoving();
      this.count('keepalive');
      this.actions++;
    }
  }
}
