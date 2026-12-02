// Running away: sprints from the most dangerous thing the bot knows about (whoever hurt it, or a hostile mob close
// by) until it is `safeDistance` away, zig-zagging a little, then looks back at it. The threat's class, tier and flags
// decide how much: one that explodes is kept away from whatever the bot's courage, one far above its gear's tier is
// run from sooner, a ranged one less (cover is Hide's job). Under a Brain it takes over when
// the bot is hurt and frightened; a brave bot at full health hardly ever runs, and a bot with nowhere to run (its
// legs fail `triesBeforeGivingUp` times running) stops trying for a while and fights or hides instead. It tests
// chasing, knockback, mob pathing after a target and what a gamemode does with players that leave a fight.
import { Archetype, clamp } from 'azaleajs:archetype';
import { gearTier } from 'azaleajs:tactics';

export class Flee extends Archetype {

  static id = 'flee';
  static description = 'runs from whoever hurt it or the nearest hostile mob (under a Brain: when hurt and afraid)';
  static defaults = { safeDistance: 24, legBlocks: 12, triesBeforeGivingUp: 3, giveUpMillis: 5000 };

  async setup() {
    this.failedLegs = 0;
    this.noRunUntil = 0;
  }

  utility(perception) {
    const threat = perception.threat;
    if (threat === null || perception.threatDistance > this.options.safeDistance || Date.now() < this.noRunUntil) {
      return 0;
    }
    const fear = 1 - this.traits.courage;
    const wounded = 1 - perception.healthFraction;
    const panic = clamp((0.45 - perception.healthFraction) / 0.45);
    let want = threat.danger * (0.6 * wounded + 0.4 * fear) + panic * (0.3 + 0.5 * fear);
    if (typeof threat.has === 'function') {
      // Outclassed: the threat's tier against twice its gear's.
      const outclassed = clamp((threat.tier - 2 * gearTier(this.player)) / 8);
      want *= 0.7 + 0.6 * outclassed;
      if (threat.has('ranged')) {
        want *= 0.7;
      }
      if (threat.has('explodes') && perception.threatDistance < 7) {
        want = Math.max(want, 0.6 + 0.3 * fear);
      }
    }
    // Full urge within half the safe distance, fading to none at it, so the bot does not flick at the edge.
    const closeness = clamp((this.options.safeDistance - perception.threatDistance) / (this.options.safeDistance / 2));
    return clamp(want * closeness);
  }

  async step() {
    const perception = this.perceive();
    const threat = perception.threat;
    if (threat === null) {
      await this.pause(500);
      return;
    }
    const here = perception.position;
    let away = Math.atan2(here.z - threat.position.z, here.x - threat.position.x);
    away += (this.random() - 0.5) * Math.PI / 3;
    const x = here.x + Math.cos(away) * this.options.legBlocks;
    const z = here.z + Math.sin(away) * this.options.legBlocks;
    const outcome = await this.act('run', () => this.player.gotoXZ(x, z, 2, 8000));
    if (outcome === 'arrived') {
      this.failedLegs = 0;
    } else if (!this.interrupted) {
      this.count('cornered');
      this.failedLegs++;
    }
    if (this.failedLegs >= this.options.triesBeforeGivingUp) {
      this.count('nowhere-to-run');
      this.failedLegs = 0;
      this.noRunUntil = Date.now() + this.options.giveUpMillis;
      await this.pause(this.options.giveUpMillis);
      return;
    }
    if (this.player.distanceTo(threat.position) >= this.options.safeDistance) {
      this.count('escaped');
      await this.act('look-back', () => this.player.lookAt(threat.position));
    }
  }
}
