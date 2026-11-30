// A player sticking to another: follows `leader` (a name) or the nearest other bot of the run, keeping a few blocks
// behind, and says something when it loses sight of it. It tests entity tracking and movement of groups, and is the
// starting point for party, duo and team checks.
//
// By default it follows the nearest other bot of the run until it is out of sight. With `leading: true` it keeps to
// bots that lead instead: by archetype and join order (not a follower, idle, idler or afk), the nearest earlier one
// first, a new leader followed when it changes, and a short walk about when there is none.
//
// In a load run (`load`) it is led only by the bots of its own thread (runtime): the nearest earlier one of the 32
// before it there that is in play and leads (not a follower, idle or afk), wherever it is. It walks a route to it,
// within 2.5 blocks, again when it moved 4 off, and stands looking at it within 3.5; after 60 s it chooses again. With
// no leader it wanders 5-15 s.
import { Archetype, clamp } from 'azaleajs:archetype';
import { sleep } from 'azaleajs:player';
import { TICK_MILLIS, blockGoal, lostWalk, mindOf, wanderTicks } from 'azaleajs:routines';

const NOT_LEADING = new Set(['follower', 'idle', 'idler', 'afk']);

export class Follower extends Archetype {

  static id = 'follower';
  static description = 'follows a leader (or the nearest bot of the run) around';
  // leader: the name of the player to follow (null: a bot of the run). distance: how far behind it keeps. searchRadius:
  // how far it looks. leading: keep to bots that lead (see above).
  static defaults = { leader: null, distance: 3, searchRadius: 64 };

  findLeader() {
    if (this.options.leader) {
      return this.player.nearestNamed([this.options.leader], this.options.searchRadius);
    }
    if (!this.options.leading) {
      return this.player.nearestPlayer(this.options.searchRadius, this.otherBots());
    }
    // `leading`: follow a bot that leads (not another follower, nor one that only stands about: idle, idler, afk), by
    // its archetype, not its name (--name gives bots plain numbered names). The nearest earlier bot by join order comes
    // first, so a group trails one leader instead of followers chasing each other; else the nearest leader in sight;
    // else, when no bot of the run leads, the nearest bot.
    const leaders = this.leaderNames();
    const radius = this.options.searchRadius;
    const mine = this.botInfo(this.name);
    if (mine !== null) {
      const earlier = [...leaders]
        .map((name) => ({ name, index: this.botInfo(name)?.index ?? Infinity }))
        .filter((entry) => entry.index < mine.index)
        .sort((a, b) => b.index - a.index);
      for (const entry of earlier) {
        const entity = this.player.nearestNamed([entry.name], radius);
        if (entity !== null) {
          return entity;
        }
      }
    }
    return this.player.nearestPlayer(radius, leaders.size > 0 ? leaders : this.otherBots());
  }

  // The other bots of the run that lead: any archetype but follower, idle, idler and afk.
  leaderNames() {
    const leaders = new Set();
    for (const name of this.otherBots()) {
      const info = this.botInfo(name);
      const archetype = info !== null ? info.archetype : null;
      if (archetype !== null ? !NOT_LEADING.has(archetype) : !/_(follow|idle|idler|afk)/.test(name)) {
        leaders.add(name);
      }
    }
    return leaders;
  }

  // A sociable bot keeps to its friends, and runs to them when it is threatened and not brave.
  utility(perception) {
    if (perception.friends.length === 0) {
      return 0.02;
    }
    let want = 0.1 + 0.3 * this.traits.sociability;
    if (perception.threat !== null) {
      want += 0.4 * (1 - this.traits.courage) * this.traits.sociability;
    }
    return clamp(want);
  }

  async enter() {
    this.following = false;
  }

  async step() {
    if (this.options.load) {
      await this.loadStep();
      return;
    }
    const leader = this.findLeader();
    if (leader === null) {
      if (this.following) {
        this.count('lost-leader');
        this.following = false;
      }
      if (!this.options.leading) {
        await this.pause(2000);
        return;
      }
      // Nobody to follow: wander a little.
      const point = this.player.randomPointNear(12, this.home);
      await this.act('wander', () => this.player.gotoXZ(point.x, point.z, 1.5, 8000));
      await this.pause(1000);
      return;
    }
    if (!this.following || (this.options.leading && this.leaderName !== leader.username)) {
      this.following = true;
      this.leaderName = leader.username;
      await this.act('follow', async () => this.player.follow(leader, this.options.distance));
    }
    await this.pause(1000);
  }

  // One load-run choice: follow the leader of its thread (the run's threadLeader()), else walk about.
  async loadStep() {
    if (await lostWalk(this)) {
      return;
    }
    const leader = typeof this.run.threadLeader === 'function' ? this.run.threadLeader() : null;
    if (leader === null) {
      this.count('no-leader');
      await this.act('wander', () => wanderTicks(this, 100 + Math.floor(this.random() * 200)));
      return;
    }
    this.leaderName = leader.name;
    await this.act('follow', () => this.followTask(leader, 1200));
  }

  // Follows `leader` for at most `ticks`; it ends when the leader leaves.
  async followTask(leader, ticks) {
    const client = this.client;
    const until = Date.now() + ticks * TICK_MILLIS;
    let goal = null;
    try {
      while (!this.stopping && Date.now() < until && leader.player.alive) {
        const lp = leader.player.position();
        const here = this.player.position();
        if (Math.hypot(lp.x - here.x, lp.z - here.z) < 3.5) {
          if (goal !== null) {
            client.stopPathfinding(true);
            goal = null;
          }
          await client.lookAt(lp.offset(0, 1.5, 0));
        } else {
          const gx = Math.floor(lp.x);
          const gz = Math.floor(lp.z);
          const state = client.pathfinderState();
          if (goal !== null && state.hasGoal && !state.calculating && (state.path ?? []).length === 0 && Date.now() - goal.at > 1000) {
            // No route to it: the task ends, a miss, and the next choice comes.
            this.count('no-route');
            mindOf(this).misses++;
            return;
          }
          if (goal === null || Math.abs(gx - goal.x) + Math.abs(gz - goal.z) > 4 || !state.hasGoal) {
            goal = { x: gx, z: gz, at: Date.now() };
            client.startGoto(blockGoal(gx, Math.floor(lp.y + 0.2), gz, 2.5));
            this.count('route');
          }
        }
        await sleep(250);
      }
    } finally {
      if (this.player.alive) {
        client.stopPathfinding(true);
      }
    }
  }

  async teardown() {
    this.player.stop();
  }
}
