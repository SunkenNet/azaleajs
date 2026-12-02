// A PvE player: goes after the nearest hostile mob its gear can take (by class and tier; or a class of mob, or the mob
// names in `mobs`) and fights it, wandering to find more when none are near. It tests mob spawning, mob AI, damage
// and the gamemode's drops and rewards.
import { Archetype, clamp } from 'azaleajs:archetype';
import { fightable, gearTier, inClass } from 'azaleajs:tactics';
import { classesNow } from 'azaleajs:classes';
import { chase } from 'azaleajs:skills';

export class Hunter extends Archetype {

  static id = 'hunter';
  static description = 'hunts hostile mobs it can take (or a class, or the named `mobs`), wandering to find them';
  // mobs: names; class and tier: a class of mob ({ class: 'friendly', tier: [3, 5] } for food); else hostiles its gear
  // can take, never one that explodes.
  static defaults = { mobs: null, class: null, tier: null, searchRadius: 24, wanderRadius: 32 };

  findPrey() {
    if (this.options.mobs) {
      return this.player.nearestNamed(this.options.mobs, this.options.searchRadius);
    }
    if (this.options.class) {
      return this.player.nearestEntity((entity) => entity.alive !== false && inClass(entity, { class: this.options.class, tier: this.options.tier, without: ['explodes'] }), this.options.searchRadius);
    }
    if (classesNow() === null) {
      return this.player.nearestHostile(this.options.searchRadius);
    }
    const gear = gearTier(this.player);
    return this.player.nearestEntity((entity) => entity.alive !== false && fightable(entity, gear), this.options.searchRadius);
  }

  // Mobs in sight draw an aggressive bot, a mob that hurt it more so; a wounded one leaves them be.
  utility(perception) {
    if (perception.hostiles.length === 0 && !this.hurtByMob(perception)) {
      return 0.03 + 0.1 * this.traits.aggression;
    }
    let want = 0.2 + 0.6 * this.traits.aggression;
    if (this.hurtByMob(perception)) {
      want += 0.3 * this.traits.courage;
    }
    return clamp(want * (0.2 + 0.8 * perception.healthFraction));
  }

  hurtByMob(perception) {
    return perception.attacker !== null && perception.attacker.kind === 'hostile';
  }

  async step() {
    const prey = this.findPrey();
    if (prey === null) {
      const point = this.player.randomPointNear(this.options.wanderRadius, this.home);
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 15000));
      return;
    }
    // Run it down and hit it with the swing charged (azaleajs:skills' chase), a few seconds at a time so the Brain
    // looks again in between.
    const result = await this.act('chase', () => chase(this.player, prey, { timeoutMillis: 6000, stopping: () => this.stopping }));
    if (result && result.hits > 0) {
      this.count('hits', result.hits);
    }
    if (result && result.ok) {
      this.count('kills');
    }
  }

  onDeath() {
    this.count('died');
  }
}
