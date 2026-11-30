// The careful player (SAIN's "rat"): loots and explores, eats before it is hungry, takes cover the moment it is seen
// by something dangerous and runs once it is hurt; it fights only mobs that corner it. It tests a gamemode for players
// who avoid its fights: hiding spots, escape routes, loot away from the action.
import { Brain } from 'azaleajs:brain';
import { Gatherer } from 'azaleajs:archetypes/gatherer';
import { Explorer } from 'azaleajs:archetypes/explorer';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Hunter } from 'azaleajs:archetypes/hunter';
import { Eat } from 'azaleajs:archetypes/eat';
import { Flee } from 'azaleajs:archetypes/flee';
import { Hide } from 'azaleajs:archetypes/hide';
import { Investigate } from 'azaleajs:archetypes/investigate';

export class Survivor extends Brain {

  static id = 'survivor';
  static description = 'cautious: loots, explores, hides when seen and flees when hurt';
  static personality = { aggression: 0.15, courage: 0.2, curiosity: 0.5, sociability: 0.3, greed: 0.8, patience: 0.6 };
  static behaviours = [
    { archetype: Gatherer, weight: 1.2 },
    { archetype: Explorer },
    { archetype: Wanderer },
    { archetype: Hunter, weight: 0.5 },
    { archetype: Eat, options: { hungryAt: 18 } },
    { archetype: Flee, weight: 1.2 },
    { archetype: Hide, weight: 1.2 },
    { archetype: Investigate, weight: 0.5 },
  ];
}
