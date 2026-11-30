// Walks by A* to a random target within `radius` of where it stands (a square), picking a new target every
// `changeMillis` or on arrival.
//
// With `target` (`-o target=x,y,z`, or x,z to keep its own height; or targetX/targetY/targetZ) it walks to that one
// point instead, within `arriveDistance`, after `planDelayMillis` (time for the world round the bot to load). Once
// there it leaves and its run ends (`finish`, on with a target; `-o finish=false` keeps it standing there, walked back
// if it is pushed away); it leaves after `timeoutMillis` if it has not got there.
import { Archetype, pointOption } from 'azaleajs:archetype';
import { Vec3 } from 'azaleajs:vec3';
import { roamTarget } from 'azaleajs:archetypes/survival';

export class Roam extends Archetype {
  static id = 'roam';
  static description = 'walks by A* to random targets within a radius, new target every 30 s; with target, to that point';
  static defaults = { radius: 32, changeMillis: 30000, target: null, arriveDistance: 1.5, finish: null, timeoutMillis: 300000, planDelayMillis: 2000 };

  async setup() {
    this.target = pointOption(this.options, 'target');
    this.arrived = false;
    // With a target the run ends there, unless told otherwise.
    this.finishing = this.target !== null && this.options.finish !== false;
    this.deadline = Date.now() + Number(this.options.timeoutMillis);
    if (this.target !== null && this.options.planDelayMillis > 0) {
      await this.pause(this.options.planDelayMillis);
    }
  }

  async step() {
    if (this.target !== null) {
      await this.walkToTarget();
      return;
    }
    // A target within `radius` of where the bot is now, on each axis (not round its spawn).
    const point = roamTarget(this, this.player.position(), this.options.radius);
    const outcome = await this.act('roam', () => this.player.gotoXZ(point.x, point.z, 1.5, this.options.changeMillis));
    this.count(outcome === 'arrived' ? 'arrived' : 'gave-up');
  }

  // To the target once, then it stands; walked again if it gets pushed away.
  async walkToTarget() {
    const target = this.target;
    const here = this.player.position();
    const away = target.y === null ? Math.hypot(here.x - target.x, here.z - target.z) : here.distanceTo(new Vec3(target.x, target.y, target.z));
    if (away <= this.options.arriveDistance + 0.5) {
      if (!this.arrived) {
        this.arrived = true;
        this.count('reached-target');
      }
      if (this.finishing) {
        this.finish('arrived');
        return;
      }
      await this.pause(1000);
      return;
    }
    this.arrived = false;
    if (this.finishing && Date.now() > this.deadline) {
      this.finish('timed out');
      return;
    }
    const range = this.options.arriveDistance;
    const outcome = await this.act('walk-to', () => (target.y === null
      ? this.player.gotoXZ(target.x, target.z, range, this.options.changeMillis)
      : this.player.goto(new Vec3(target.x, target.y, target.z), range, this.options.changeMillis)));
    this.count(outcome === 'arrived' ? 'arrived' : 'gave-up');
  }
}
