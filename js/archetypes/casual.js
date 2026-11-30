// The everyday player: wanders, stands about, chats, tries NPCs and menus, picks things up, fights a mob now and then,
// and reacts like a player when something happens: eats when hungry, runs when badly hurt, goes to look at a fight it
// heard. A Brain with middling traits, so a crowd of casuals is varied but unremarkable.
import { Brain } from 'azaleajs:brain';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Idler } from 'azaleajs:archetypes/idler';
import { Chatter } from 'azaleajs:archetypes/chatter';
import { Clicker } from 'azaleajs:archetypes/clicker';
import { Gatherer } from 'azaleajs:archetypes/gatherer';
import { Hunter } from 'azaleajs:archetypes/hunter';
import { Eat } from 'azaleajs:archetypes/eat';
import { Flee } from 'azaleajs:archetypes/flee';
import { Investigate } from 'azaleajs:archetypes/investigate';

export class Casual extends Brain {

  static id = 'casual';
  static description = 'a realistic player: wanders, chats, clicks, loots, fights mobs, reacts to what it senses';
  static personality = {};
  static behaviours = [
    { archetype: Wanderer, weight: 1.2 },
    { archetype: Idler },
    { archetype: Chatter },
    { archetype: Clicker },
    { archetype: Gatherer },
    { archetype: Hunter },
    { archetype: Eat },
    { archetype: Flee },
    { archetype: Investigate },
  ];
}
