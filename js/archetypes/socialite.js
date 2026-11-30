// The social player: sticks with the other bots of the run, chats and answers its name at once, tries the NPCs the
// group passes, and runs to its friends when it is threatened. It tests parties, groups moving together, chat
// with many players and anything a gamemode does for players who play together.
import { Brain } from 'azaleajs:brain';
import { Follower } from 'azaleajs:archetypes/follower';
import { Chatter } from 'azaleajs:archetypes/chatter';
import { Clicker } from 'azaleajs:archetypes/clicker';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Idler } from 'azaleajs:archetypes/idler';
import { Eat } from 'azaleajs:archetypes/eat';
import { Flee } from 'azaleajs:archetypes/flee';

export class Socialite extends Brain {

  static id = 'socialite';
  static description = 'social: keeps to the other bots, chats, answers mentions, regroups when threatened';
  static personality = { aggression: 0.3, courage: 0.4, curiosity: 0.5, sociability: 0.95, greed: 0.3, patience: 0.6 };
  static behaviours = [
    { archetype: Follower, weight: 1.2 },
    { archetype: Chatter, options: { everyMillis: 8000 } },
    { archetype: Clicker },
    { archetype: Wanderer },
    { archetype: Idler },
    { archetype: Eat },
    { archetype: Flee },
  ];
}
