// Survival: plays vanilla from nothing on a stock server, with no commands. A Brain whose goal behaviour (Pursuit,
// azaleajs:pursuit) follows the story line, stage by stage:
//
//   1 walk to a home hashed from its name (the crowd leaves spawn)    6 an iron pickaxe (a staircase down to the iron,
//   2 wooden pickaxe and sword (logs, planks, a table, sticks)          smelted with coal or planks)
//   3 stone pickaxe and sword                                         7 an iron sword and a shield (and armour it has)
//   4 food: runs down friendly mobs that drop it, cooks the meat      8 a shelter of 20 blocks
//   5 a furnace at home                                               9 a bed in it (any colour of wool)
//
// while the night goal (on a schedule: home toward evening, under cover from dusk to dawn, into the shelter and bed or
// dug in) breaks into whatever it is doing, the recover goal goes back for its things after a death, and the living
// of the overworld fills the days in between: a chest at home for the surplus (and the kit after a death), a field,
// fishing, trading, looting what structures it came upon, breeding and taming, enchanting, the base's fixtures, new
// biomes and structures, an advancement's feat. Every other goal there is gets a small weight (`rest`), so a crowd of
// them, given time, tries everything the goals cover. Under
// the goals: the tactics (flee from what outclasses it, take cover from what shoots, fight what it can take, eat,
// look into noises) and the reflexes (run from a fuse, out of lava, up for air, off the fire, eat when starving,
// stop at an edge, a shield up at an arrow, dig out fallen gravel, fight back at what hits it at arm's length). A bot that stays in one state without progress is counted
// (`survival.stuck.<state>`) and its goal put aside (azaleajs:brain). Copy it to change the weights; a short file can
// lean the same brain another way:
//
//   export class Miner extends Survival {
//     static id = 'miner-smith';
//     static goals = [...Survival.goals, { goal: 'obtain', weight: 6, params: { class: 'treasure', tier: [6, 9] } }];
//   }
import { Brain } from 'azaleajs:brain';
import { Pursuit } from 'azaleajs:pursuit';
import { classes } from 'azaleajs:classes';
import { registry } from 'azaleajs:registry';
import { Flee } from 'azaleajs:archetypes/flee';
import { Hide } from 'azaleajs:archetypes/hide';
import { Hunter } from 'azaleajs:archetypes/hunter';
import { Eat } from 'azaleajs:archetypes/eat';
import { Investigate } from 'azaleajs:archetypes/investigate';

// The statistics the report keeps (azaleajs:facets).
const STAT_TYPES = new Set(['crafted', 'killed', 'killed_by', 'mined']);

export class Survival extends Brain {
  static id = 'survival';
  static description = 'plays survival from nothing: home, tools of wood, stone and iron, food, a furnace, a shield, a shelter and a bed';
  static personality = { aggression: 0.4, courage: 0.5, curiosity: 0.4, sociability: 0.3, greed: 0.6, patience: 0.7, skill: 0.6 };
  static goals = [
    { goal: 'settle', weight: 10, params: { stage: 1 } },
    { goal: 'tools', weight: 10, params: { tier: 'wooden', stage: 2 } },
    { goal: 'tools', weight: 10, params: { tier: 'stone', stage: 3 } },
    { goal: 'food', weight: 10, params: { points: 8, stage: 4, soft: true } },
    { goal: 'furnace', weight: 10, params: { stage: 5 } },
    { goal: 'tools', weight: 10, params: { tier: 'iron', kit: ['pickaxe'], stage: 6 } },
    { goal: 'gear', weight: 10, params: { items: ['iron_sword', 'shield'], stage: 7 } },
    { goal: 'shelter', weight: 10, params: { stage: 8 } },
    { goal: 'bed', weight: 10, params: { stage: 9 } },
    { goal: 'night', weight: 5 },
    { goal: 'recover', weight: 8 },
    { goal: 'food', weight: 1, params: { points: 10 } },
    // The overworld's living, once it has iron tools (a chest and a field once it has a furnace): before that the story
    // is what keeps it alive.
    { goal: 'chest', weight: 2, params: { after: 5 } },
    { goal: 'farm', weight: 1.2, params: { after: 5 } },
    { goal: 'fish', weight: 0.5, params: { after: 6 } },
    { goal: 'trade', weight: 0.6, params: { after: 6 } },
    { goal: 'loot', weight: 1, params: { after: 6 } },
    { goal: 'breed', weight: 0.4, params: { after: 6 } },
    { goal: 'tame', weight: 0.3, params: { after: 6 } },
    { goal: 'enchant', weight: 0.4, params: { after: 6 } },
    { goal: 'structure', weight: 0.3, params: { after: 6 } },
    { goal: 'biome', weight: 0.3, params: { after: 6 } },
    { goal: 'fixture', weight: 0.3, params: { after: 6 } },
    { goal: 'feat', weight: 0.3, params: { after: 6 } },
    { goal: 'hunt', weight: 0.5, params: { class: 'hostile', tier: [1, 5] } },
    { goal: 'explore', weight: 0.3 },
    { rest: 0.05 },
  ];
  static behaviours = [
    { archetype: Pursuit },
    { archetype: Flee, weight: 1.1 },
    { archetype: Hide },
    { archetype: Hunter, weight: 0.8, options: { searchRadius: 12 } },
    { archetype: Eat, options: { hungryAt: 14 } },
    { archetype: Investigate, weight: 0.3 },
  ];
  static reactions = ['explosive', 'lava', 'drowning', 'fire', 'starving', 'edge', 'shield', 'suffocation', 'counter'];
  static defaults = { ...Brain.defaults, senses: { scan: true }, noPathMillis: 5000 };

  async setup() {
    // A walk with no way there gives up after noPathMillis (else the path finder searches every tick).
    this.player.noPathMillis = this.options.noPathMillis;
    // The class table first: senses, tactics and goals read it.
    try {
      await classes();
    } catch (failure) {
      this.problem('error', 'class table: ' + (failure.message ?? String(failure)));
    }
    await super.setup();
  }

  // How far up the story line it got, for the report (`survival.furthest.<stage>`).
  async teardown() {
    const pursuit = this.behaviours?.find((behaviour) => behaviour.archetype instanceof Pursuit)?.archetype;
    if (pursuit) {
      // The furthest it got, deaths and all.
      this.count('furthest.' + pursuit.noteStages());
    }
    // The advancements it has, as the server reported them: how many (a distribution over the crowd) and which.
    const done = this.client?.advancements ? [...this.client.advancements.values()]
      .filter((advancement) => advancement.done && !advancement.id.startsWith('recipes/')) : [];
    this.count('advancements.' + done.length);
    for (const advancement of done) {
      this.count('advancement.' + advancement.id);
    }
    // Its statistics, asked for as it leaves (the statistics screen's packet): which items it crafted, mobs it killed,
    // blocks it mined, what killed it; a bot per entry, the evidence of the report's facets.
    if (this.player.alive) {
      const stats = await this.client.requestStats(2000).catch(() => null);
      let ate = false;
      for (const [key, value] of stats ?? []) {
        const [type, name] = key.split(':');
        if (value > 0 && STAT_TYPES.has(type)) {
          this.count('stat.' + type + '.' + name.replace(/^minecraft\./, ''));
        }
        ate = ate || (type === 'used' && value > 0 && registry().food(name) !== null);
      }
      // Whether it ate anything at all (the statistics' items used that are food): a bot per answer.
      if (stats) {
        this.count(ate ? 'ate' : 'never-ate');
      }
    }
    await super.teardown();
  }

  usePlayer(player) {
    super.usePlayer(player);
    player.noPathMillis = this.options.noPathMillis;
  }

  onDeath() {
    super.onDeath();
    const message = this.player.lastDeathMessage ?? '';
    this.count('death.' + deathCause(message));
    const killer = / by (?:an? )?([A-Z][A-Za-z ]+?)(?: using| whilst|$)/.exec(message);
    if (killer) {
      this.count('death-by.' + killer[1].toLowerCase().replace(/ /g, '_'));
    }
  }
}

// What killed it, from the death message vanilla sends ("<name> was blown up by Creeper").
export function deathCause(message) {
  const text = String(message);
  const causes = [
    [/blown up|blew up|explosion/, 'explosion'], [/lava/, 'lava'], [/burn|flames|fire/, 'fire'], [/drown/, 'drowning'],
    [/starve/, 'starving'], [/fell|hit the ground|fall/, 'fall'], [/suffocat|in a wall/, 'suffocation'],
    [/shot|arrow/, 'shot'], [/slain|killed/, 'mob'], [/froze/, 'freezing'], [/pricked|cactus|berry/, 'cactus'],
    [/magic|potion|withered/, 'magic'],
  ];
  for (const [pattern, cause] of causes) {
    if (pattern.test(text)) {
      return cause;
    }
  }
  return 'other';
}
