// A player walking about near where it spawned: random points within a radius, sometimes sprinting or jumping,
// stopping to look around. It tests movement, collision and path finding over the map the gamemode built.
//
// By default (no `style`) a route that does not get there is given up. With `style: 'mixed'` it walks a
// straight leg on the controls for 2-10 s instead, sprinting now and then, jumping whatever blocks it; `style: 'legs'`
// walks only such legs.
//
// In a load run (`style: 'load'`, its loadDefaults) it has no routes and no home, only the keys: a heading held 2-10 s
// (40-199 ticks), turned to as a mouse turns, a stop of 1-4 s before one heading in four, sprinting tick by tick with
// its own sprintiness (0.1-0.7) but not in a heading's last second, jumping whatever blocks it and in water, for as
// long as the run lasts.
import { Archetype } from 'azaleajs:archetype';
import { wanderTicks } from 'azaleajs:routines';

export class Wanderer extends Archetype {

  static id = 'wanderer';
  static description = 'walks to random points near its spawn, sprinting and jumping now and then';
  // radius: how far from home its points lie. restMillis: the rest between walks, give or take half. style: unset,
  // 'mixed', 'legs' or 'load' (see above).
  static defaults = { radius: 24, restMillis: 2000 };
  static loadDefaults = { style: 'load' };

  // The default pastime of a restless bot; less while something dangerous is in sight.
  utility(perception) {
    if (perception.threat !== null && perception.threat.visible) {
      return 0.05;
    }
    return 0.15 + 0.15 * (1 - this.traits.patience);
  }

  async step() {
    if (this.options.style === 'load') {
      // The wander has no end; it is walked 10 s (200 ticks) a step, its heading carried over.
      const covered = await this.act('wander', () => wanderTicks(this, 200));
      this.count('blocks-walked', Math.round(covered ?? 0));
      return;
    }
    if (this.options.style === 'legs') {
      await this.straightLeg();
    } else {
      const point = this.player.randomPointNear(this.options.radius, this.home);
      const outcome = await this.act('walk', () => this.player.gotoXZ(point.x, point.z, 1.5, 20000));
      if (outcome === 'arrived') {
        this.count('arrived');
      } else if (!this.interrupted) {
        this.count('gave-up');
        if (this.options.style === 'mixed') {
          await this.straightLeg();
        }
      }
    }
    if (this.chance(0.3)) {
      await this.act('jump', () => this.player.jump());
    }
    if (this.chance(0.5)) {
      await this.act('look', () => this.player.lookAround());
    }
    await this.pauseBetween(this.options.restMillis / 2, this.options.restMillis * 1.5);
  }

  async straightLeg() {
    if (this.stopping) {
      return;
    }
    const yRot = this.random() * 360 - 180;
    const millis = 2000 + this.random() * 8000;
    const covered = await this.act('leg', () => this.player.walkStraight(yRot, millis, this.chance(this.traits.patience < 0.5 ? 0.6 : 0.3)));
    this.count('blocks-walked', Math.round(covered ?? 0));
  }
}
