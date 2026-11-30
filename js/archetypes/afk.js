// An away-from-keyboard player: stands for 10 to 60 s at a time (200-1199 ticks), and as each stand begins looks round
// (yaw within 60 degrees of where it faced, pitch within 20, turned to as a mouse turns: at most its turn speed a tick,
// in whole mouse counts) and one time in three jumps once. It never glances about otherwise, and swims up when it is in
// water. It tests rotation packets and anti-AFK checks.
import { Archetype } from 'azaleajs:archetype';
import { idleTicks } from 'azaleajs:routines';

export class Afk extends Archetype {
  static id = 'afk';
  static description = 'stands, now and then looks round or jumps (swims if it must)';
  static defaults = {};

  utility() {
    return 0.02;
  }

  async step() {
    // The draws, in order: the stand's length, the look, the jump.
    const ticks = 200 + Math.floor(this.random() * 1000);
    const yaw = this.client.direction().yRot + (this.random() - 0.5) * 120;
    const pitch = (this.random() - 0.5) * 40;
    this.count('look');
    this.actions++;
    if (this.chance(1 / 3)) {
      await this.act('jump', () => this.player.jump());
    }
    let swam = false;
    await idleTicks(this, ticks, {
      look: false,
      turnTo: { yaw, pitch },
      onTick: () => {
        swam = swam || this.client.physics().inWater || this.client.physics().inLava;
      },
    });
    if (swam) {
      this.count('swam');
    }
  }
}
