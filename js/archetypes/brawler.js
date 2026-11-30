// The aggressive player (SAIN's "chad"): goes for the run's other bots and hostile mobs, hits back whoever hits it,
// chases a lost attacker to where it last saw it and runs to every fight it hears; it only flees near death. It
// tests combat under pressure: damage, knockback, deaths, respawns and kill rewards. Like Fighter it attacks only
// bots of the run unless `targets: 'all'`.
import { Brain } from 'azaleajs:brain';
import { Fighter } from 'azaleajs:archetypes/fighter';
import { Hunter } from 'azaleajs:archetypes/hunter';
import { Investigate } from 'azaleajs:archetypes/investigate';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Gatherer } from 'azaleajs:archetypes/gatherer';
import { Eat } from 'azaleajs:archetypes/eat';
import { Flee } from 'azaleajs:archetypes/flee';

export class Brawler extends Brain {

  static id = 'brawler';
  static description = 'aggressive: fights bots and mobs, hits back, hunts down attackers by sound';
  static personality = { aggression: 0.9, courage: 0.85, curiosity: 0.4, sociability: 0.2, greed: 0.4, patience: 0.2 };
  static behaviours = [
    { archetype: Fighter, weight: 1.2 },
    { archetype: Hunter },
    { archetype: Investigate, weight: 1.2 },
    { archetype: Wanderer },
    { archetype: Gatherer, weight: 0.5 },
    { archetype: Eat },
    { archetype: Flee },
  ];
}
