// Squads: bots grouped by the order they joined (squadSize each), a shared blackboard, a squad
// goal and a role per bot. BuildBase gives half the squad (at least one) the builder role and the rest gatherers;
// DefendArea a third lookouts and the rest combatants. When a lookout spots an enemy the squad switches to DefendArea
// around its leader until it has been quiet for 20 s. Builders claim the blueprint's steps (lowest course first),
// so no two place the same block.

import { Archetype, pointOption } from 'azaleajs:archetype';
import { Vec3 } from 'azaleajs:vec3';
import { registry } from 'azaleajs:registry';

const QUIET_MILLIS = 20000;
const SQUAD_SPACING = 8;

// small_shelter: a 3x3x3 shell of 24 blocks round its anchor (the middle column left open).
export function smallShelter() {
  const steps = [];
  for (let y = 0; y < 3; y++) {
    for (let x = -1; x <= 1; x++) {
      for (let z = -1; z <= 1; z++) {
        if (x === 0 && z === 0) {
          continue;
        }
        steps.push({ x, y, z, item: 'cobblestone' });
      }
    }
  }
  return { id: 'small_shelter', steps };
}

export const Blueprints = { small_shelter: smallShelter };

export function rolesFor(goal, size) {
  const roles = [];
  if (goal === 'build') {
    const builders = Math.max(1, Math.floor(size / 2));
    for (let index = 0; index < size; index++) {
      roles.push(index < builders ? 'builder' : 'gatherer');
    }
  } else if (goal === 'defend') {
    const lookouts = Math.max(1, Math.floor(size / 3));
    for (let index = 0; index < size; index++) {
      roles.push(index < lookouts ? 'lookout' : 'combatant');
    }
  } else if (goal === 'gather') {
    for (let index = 0; index < size; index++) {
      roles.push('gatherer');
    }
  } else if (goal === 'raid') {
    for (let index = 0; index < size; index++) {
      roles.push('combatant');
    }
  } else {
    for (let index = 0; index < size; index++) {
      roles.push('idle');
    }
  }
  return roles;
}

export class SquadMember extends Archetype {
  static id = 'squad';
  static description = 'squads: builds a shelter together (builders and gatherers), defends it when a lookout spots an enemy';
  // anchor (x,y,z or x,z; anchorX/anchorY/anchorZ): where the first squad's shelter goes. goal 'idle' stands about.
  // anchorRadius: without an anchor, each squad's shelter goes within that many blocks of where its first bot stood.
  // With a fixed anchor the goal waits `planDelayMillis` (time for the world round the bots to load), and once the
  // shelter is built the bots leave and the run ends (`finish`, on with an anchor).
  static defaults = { squadSize: 4, goal: 'build', blueprint: 'small_shelter', anchorRadius: 12, buildItem: 'cobblestone', anchor: null,
    finish: null, planDelayMillis: 4000 };

  async setup() {
    const number = this.player.sharedIncrement('squad.members') - 1;
    this.squad = Math.floor(number / this.options.squadSize);
    this.slot = number % this.options.squadSize;
    this.key = 'squad.' + this.squad;
    const here = this.player.position();
    // `-o anchor=x,y,z` puts the first squad's shelter there, and each further squad 8 blocks east of the one before;
    // else near where the squad's first bot stood.
    const fixed = pointOption(this.options, 'anchor');
    let offered;
    if (fixed !== null) {
      offered = { x: Math.floor(fixed.x) + this.squad * SQUAD_SPACING, y: Math.floor(fixed.y ?? here.y), z: Math.floor(fixed.z) };
    } else {
      const offset = () => (this.random() * 2 - 1) * this.options.anchorRadius;
      const x = Math.floor(here.x + offset());
      const z = Math.floor(here.z + offset());
      // On the ground there, not at the height the first bot stood: up to 12 blocks off, that may be a hill or a dip.
      offered = { x, y: this.groundAt(x, Math.floor(here.y), z), z };
    }
    this.anchor = this.player.sharedSetIfAbsent(this.key + '.anchor', offered);
    this.blueprint = (Blueprints[this.options.blueprint] ?? smallShelter)();
    this.finishing = fixed !== null && this.options.goal === 'build' && this.options.finish !== false;
    this.startAt = fixed !== null ? Date.now() + Number(this.options.planDelayMillis) : 0;
    this.count('joined-squad');
  }

  // The first free cell above solid ground in the column x, z, searched from 8 above y to 16 below; y when none is
  // known (the column not loaded).
  groundAt(x, y, z) {
    for (let top = y + 8; top >= y - 16; top--) {
      const ground = this.player.blockAt(new Vec3(x, top, z));
      const above = this.player.blockAt(new Vec3(x, top + 1, z));
      if (ground && ground.shape === 'block' && above && above.shape !== 'block') {
        return top + 1;
      }
    }
    return y;
  }

  squadGoal() {
    const enemy = this.player.sharedGet(this.key + '.enemy');
    if (enemy && Date.now() - enemy.at < QUIET_MILLIS) {
      return 'defend';
    }
    if (this.player.sharedGet(this.key + '.complete')) {
      return 'idle';
    }
    return this.options.goal;
  }

  role() {
    return rolesFor(this.squadGoal(), this.options.squadSize)[this.slot];
  }

  async step() {
    if (Date.now() < this.startAt) {
      // Until the delay is up the bots stand.
      await this.pause(Math.min(1000, this.startAt - Date.now()));
      return;
    }
    if (this.finishing && this.player.sharedGet(this.key + '.complete')) {
      this.finish('shelter built');
      return;
    }
    const role = this.role();
    if (role !== this.lastRole) {
      this.count('role.' + role);
      this.lastRole = role;
    }
    if (role === 'builder') {
      await this.build();
    } else if (role === 'gatherer') {
      await this.gather();
    } else if (role === 'lookout') {
      await this.lookout();
    } else if (role === 'combatant') {
      await this.fight();
    } else {
      await this.act('idle', () => this.player.lookAround());
      await this.pause(2000);
    }
    this.watch();
  }

  // Any member that sees a hostile tells the squad.
  watch() {
    const hostile = this.player.nearestHostile(24);
    if (hostile !== null) {
      this.player.sharedSet(this.key + '.enemy', { at: Date.now(), x: hostile.position.x, y: hostile.position.y, z: hostile.position.z });
    }
  }

  async holdBlocks() {
    const item = this.options.buildItem;
    if (this.player.itemNamed(item) === null) {
      if (this.client.gameMode() === 'creative') {
        this.client.setCreativeSlot(36 + this.client.selectedHotbarSlot(), item, 64);
        await this.pause(300);
      } else {
        // In survival a builder places whatever block it has.
        for (const candidate of this.player.items()) {
          if (registry().block(candidate.kind)) {
            await this.client.equip(candidate.kind);
            return true;
          }
        }
        return false;
      }
    }
    return this.player.equip(item);
  }

  async build() {
    let index = -1;
    for (let candidate = 0; candidate < this.blueprint.steps.length; candidate++) {
      const done = this.player.sharedGet(this.key + '.done.' + candidate);
      if (done) {
        continue;
      }
      const claim = this.player.sharedSetIfAbsent(this.key + '.claim.' + candidate, this.name);
      if (claim === this.name) {
        index = candidate;
        break;
      }
    }
    if (index < 0) {
      this.player.sharedSet(this.key + '.complete', true);
      this.count('blueprint-complete');
      await this.pause(3000);
      return;
    }
    const step = this.blueprint.steps[index];
    const target = new Vec3(this.anchor.x + step.x, this.anchor.y + step.y, this.anchor.z + step.z);
    const existing = this.player.blockAt(target);
    if (existing && existing.shape === 'block') {
      this.player.sharedSet(this.key + '.done.' + index, true);
      return;
    }
    if (!(await this.holdBlocks())) {
      this.player.sharedSet(this.key + '.claim.' + index, null);
      this.count('no-blocks');
      await this.gather();
      return;
    }
    if (this.player.distanceTo(target) > 4) {
      await this.act('approach', () => this.player.goto(target.offset(2, 0, 2), 1.5, 10000));
    }
    const below = this.player.blockAt(target.offset(0, -1, 0));
    if (!below || below.shape !== 'block') {
      this.count('no-support');
      // The blueprint's block under this one is not placed yet (another builder has it): give the step back for later.
      const under = this.blueprint.steps.findIndex((other) => other.x === step.x && other.z === step.z && other.y === step.y - 1);
      if (under >= 0 && !this.player.sharedGet(this.key + '.done.' + under)) {
        this.player.sharedSet(this.key + '.claim.' + index, null);
        await this.pause(500);
        return;
      }
      this.player.sharedSet(this.key + '.done.' + index, true);
      return;
    }
    const placed = await this.act('place', () => this.player.placeOn(below));
    if (placed) {
      this.count('placed');
      this.player.sharedSet(this.key + '.done.' + index, true);
    } else {
      this.player.sharedSet(this.key + '.claim.' + index, null);
      await this.pause(500);
    }
  }

  async gather() {
    const block = this.player.nearestBlock(['dirt', 'grass_block', 'sand', 'gravel', 'stone', 'cobblestone'], 12);
    if (block === null) {
      const point = this.player.randomPointNear(12, new Vec3(this.anchor.x, this.anchor.y, this.anchor.z));
      await this.act('search', () => this.player.gotoXZ(point.x, point.z, 2, 10000));
      return;
    }
    if (!this.player.canReach(block)) {
      await this.act('approach', () => this.player.goto(block.position, 2, 10000));
    }
    if (await this.act('gather', () => this.player.dig(block))) {
      this.count('gathered');
      const drop = this.player.nearestDroppedItem(6);
      if (drop !== null) {
        await this.player.goto(drop.position, 0.5, 4000);
      }
    }
  }

  async lookout() {
    await this.act('scan', () => this.player.lookAround());
    this.watch();
    await this.pause(1000);
  }

  async fight() {
    const enemy = this.player.nearestHostile(24);
    if (enemy === null) {
      const point = new Vec3(this.anchor.x, this.anchor.y, this.anchor.z);
      if (this.player.distanceTo(point) > 6) {
        await this.act('regroup', () => this.player.goto(point, 3, 10000));
      } else {
        await this.pause(1000);
      }
      return;
    }
    if (this.player.distanceTo(enemy.position) > 3) {
      await this.act('chase', () => this.player.goto(enemy.position, 2, 6000));
      return;
    }
    if (await this.act('swing', () => this.player.attack(enemy))) {
      this.count('hits');
    }
    await this.pause(600);
  }
}
