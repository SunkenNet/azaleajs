// A PvP player: picks the nearest player, closes in and swings at it, strafing and jumping like a player does, and
// takes the next target when that one dies or gets away. It only fights the other bots of the run unless
// `targets: 'all'`, so it never attacks a real player on a live network. It tests combat, damage, death and respawn.
//
// With `mobs` (on in a load run, with `bots` off) it hunts monsters within 24 blocks, players (anyone) within 24 only
// with `pvp` (--pvp 1), else animals within 16 two times in three, and roams when there is nothing to fight. `bots`
// and `mobs` together mix the two.
import { Archetype, clamp } from 'azaleajs:archetype';
import { hasFlag } from 'azaleajs:tactics';

const SWING_MILLIS = 600;
const TICK_MILLIS = 50;
// A fight on a mob lasts at most 600 ticks; while it roams it looks every 20 ticks for a monster within 16 blocks.
const FIGHT_MILLIS = 600 * TICK_MILLIS;
const WATCH_EVERY_MILLIS = 20 * TICK_MILLIS;
const WATCH_RADIUS = 16;

export class Fighter extends Archetype {

  static id = 'fighter';
  static description = 'fights the nearest bot of the run (targets: "all" for any player)';
  // targets: 'bots' (the run's bots) or 'all' (any player). searchRadius: how far it looks for a player. weapons: what
  // it holds, best first. bots (unset: on): fight players. mobs (off): fight monsters, players with pvp, animals. pvp
  // (off): with mobs, any player too.
  static defaults = { targets: 'bots', searchRadius: 32, weapons: ['netherite_sword', 'diamond_sword', 'iron_sword',
    'stone_sword', 'wooden_sword', 'netherite_axe', 'diamond_axe', 'iron_axe'] };
  static loadDefaults = { bots: false, mobs: true, targets: 'all' };

  async setup() {
    await this.equipBestWeapon();
  }

  async equipBestWeapon() {
    for (const weapon of this.options.weapons) {
      if (await this.player.equip(weapon)) {
        this.count('armed');
        return;
      }
    }
  }

  allowedTargets() {
    if (this.options.targets === 'all') {
      return null;
    }
    return this.otherBots();
  }

  onDeath() {
    this.count('died');
  }

  // A bot of the run in sight tempts an aggressive bot; one that hit it gets hit back, by a brave bot most of all.
  utility(perception) {
    const target = this.chooseTarget(perception);
    if (target === null) {
      return 0.02;
    }
    let want = 0.2 + 0.5 * this.traits.aggression;
    if (perception.attacker !== null && perception.attacker.entity === target) {
      want += 0.4 * this.traits.courage;
    }
    return clamp(want * (0.3 + 0.7 * perception.healthFraction));
  }

  // Whoever hit it last, when it may fight players and them; else the nearest player it may fight; else, with
  // `mobs`, a mob (or with pvp a player).
  chooseTarget(perception) {
    const attacker = perception.attacker;
    const bots = this.options.bots !== false;
    const fightsPlayers = bots || this.options.pvp;
    if (fightsPlayers && attacker !== null && attacker.kind === 'player' && attacker.entity.alive && this.mayFight(attacker.name)) {
      return attacker.entity;
    }
    if (bots) {
      const player = this.player.nearestPlayer(this.options.searchRadius, this.allowedTargets());
      if (player !== null) {
        return player;
      }
    }
    if (!this.options.mobs) {
      return null;
    }
    // The target it chose, until it is gone or the fight's 30 s are up (the watch for monsters only looks while it
    // roams).
    if (this.fight && this.fight.target.alive && Date.now() < this.fight.until) {
      return this.fight.target;
    }
    this.fight = null;
    // Monsters within 24 (not one that explodes: that is kept away from), players with pvp, animals (two times in
    // three) when there are none.
    let target = this.player.nearestHostile(24);
    if (target !== null && hasFlag(target, 'explodes')) {
      target = null;
    }
    if (target === null && this.options.pvp) {
      target = this.player.nearestPlayer(24, this.allowedTargets());
    }
    if (target === null && this.random() < 2 / 3) {
      target = this.player.nearestEntity((entity) => entity.category === 'animal', 16);
    }
    if (target !== null) {
      this.fight = { target, until: Date.now() + FIGHT_MILLIS };
    }
    return target;
  }

  mayFight(name) {
    const allowed = this.allowedTargets();
    return allowed === null || allowed.has(name);
  }

  async step() {
    const target = this.chooseTarget(this.perceive());
    if (target === null) {
      this.count('no-target');
      if (this.options.mobs) {
        await this.roam();
      } else {
        await this.pause(2000);
      }
      return;
    }
    if (this.player.distanceTo(target.position) > 3) {
      this.player.follow(target, 2);
      await this.pause(500);
      return;
    }
    const hit = await this.act('swing', () => this.player.attack(target));
    if (hit) {
      this.count('hits');
    }
    if (this.chance(0.3)) {
      const side = this.chance(0.5) ? 'left' : 'right';
      this.player.hold(side, 300);
    }
    if (this.chance(0.2)) {
      this.player.jump();
    }
    await this.pause(SWING_MILLIS);
  }

  // Nothing to fight: half the time a leg of 16-48 blocks, else a short wander. Meanwhile it keeps an eye out: once a
  // second, on a tick of its own (its index), a monster within 16 ends the walk, and the next step fights it.
  async roam() {
    const here = this.player.position();
    const heading = this.random() * Math.PI * 2;
    const distance = this.chance(0.5) ? 16 + this.random() * 32 : 4 + this.random() * 8;
    const stopWatching = this.watchForMonsters();
    let outcome;
    try {
      outcome = await this.act('roam', () => this.player.gotoXZ(here.x + Math.cos(heading) * distance, here.z + Math.sin(heading) * distance, 2, 15000));
    } finally {
      stopWatching();
    }
    if (outcome !== 'arrived' && !this.spotted) {
      await this.pause(1000);
    }
    this.spotted = false;
  }

  // The watch: every 20 ticks, on the tick its connection's index gives (index % 20), a monster within 16 is a
  // fight now. Returns the function that stops watching.
  watchForMonsters() {
    this.spotted = false;
    const index = this.botInfo(this.name)?.index ?? 0;
    let timer = null;
    const look = () => {
      if (this.stopping) {
        return;
      }
      const monster = this.player.nearestHostile(WATCH_RADIUS);
      if (monster !== null) {
        this.spotted = true;
        this.count('monster-seen');
        this.fight = { target: monster, until: Date.now() + FIGHT_MILLIS };
        this.player.stop();
        return;
      }
      timer = setTimeout(look, WATCH_EVERY_MILLIS);
    };
    timer = setTimeout(look, (index % 20) * TICK_MILLIS);
    return () => clearTimeout(timer);
  }

  async teardown() {
    this.player.stop();
  }
}
