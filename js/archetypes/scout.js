// The curious player: heads out to see the map, goes to every sound it hears, tries every NPC, block and menu it
// finds and picks up what lies about; it takes cover rather than fight. It tests how far a gamemode holds up off
// its main path: far chunks, out-of-the-way NPCs and blocks, events nobody was meant to see.
import { Brain } from 'azaleajs:brain';
import { Explorer } from 'azaleajs:archetypes/explorer';
import { Investigate } from 'azaleajs:archetypes/investigate';
import { Clicker } from 'azaleajs:archetypes/clicker';
import { Gatherer } from 'azaleajs:archetypes/gatherer';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Eat } from 'azaleajs:archetypes/eat';
import { Flee } from 'azaleajs:archetypes/flee';
import { Hide } from 'azaleajs:archetypes/hide';

export class Scout extends Brain {

  static id = 'scout';
  static description = 'curious: explores, investigates sounds, tries every NPC, block and menu';
  static personality = { aggression: 0.25, courage: 0.5, curiosity: 0.95, sociability: 0.4, greed: 0.5, patience: 0.2 };
  static behaviours = [
    { archetype: Explorer, weight: 1.2 },
    { archetype: Investigate, weight: 1.2 },
    { archetype: Clicker },
    { archetype: Gatherer },
    { archetype: Wanderer, weight: 0.5 },
    { archetype: Eat },
    { archetype: Flee },
    { archetype: Hide },
  ];
}
