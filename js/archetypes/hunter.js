// A PvE player: goes after the nearest hostile mob (or the mob names in `mobs`) and fights it, wandering to find more
// when none are near. It tests mob spawning, mob AI, damage and the gamemode's drops and rewards.
import { Archetype, clamp } from 'azaleajs:archetype';

export class Hunter extends Archetype {

  static id = 'hunter';
  static description = 'hunts hostile mobs (or the named `mobs`), wandering to find them';
  static defaults = { mobs: null, searchRadius: 24, wanderRadius: 32 };

  findPrey() {
    if (this.options.mobs) {
      return this.player.nearestNamed(this.options.mobs, this.options.searchRadius);
    }
    return this.player.nearestHostile(this.options.searchRadius);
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
    if (this.player.distanceTo(prey.position) > 3) {
      await this.act('chase', () => this.player.goto(prey.position, 2, 8000));
      return;
    }
    const hit = await this.act('swing', () => this.player.attack(prey));
    if (hit) {
      this.count('hits');
    }
    if (!prey.alive) {
      this.count('kills');
    }
    await this.pause(600);
  }

  onDeath() {
    this.count('died');
  }
}
