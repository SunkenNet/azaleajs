// Every premade archetype, in the order `azaleajs list` shows them: the personalities (Brains that choose between
// behaviours by what they sense), then the single play styles, then the reactive behaviours brains are built from.
import { Brawler } from 'azaleajs:archetypes/brawler';
import { Builder } from 'azaleajs:archetypes/builder';
import { Casual } from 'azaleajs:archetypes/casual';
import { Chaos } from 'azaleajs:archetypes/chaos';
import { Chatter } from 'azaleajs:archetypes/chatter';
import { Clicker } from 'azaleajs:archetypes/clicker';
import { Commander } from 'azaleajs:archetypes/commander';
import { Eat } from 'azaleajs:archetypes/eat';
import { Explorer } from 'azaleajs:archetypes/explorer';
import { Fighter } from 'azaleajs:archetypes/fighter';
import { Flee } from 'azaleajs:archetypes/flee';
import { Follower } from 'azaleajs:archetypes/follower';
import { Fuzzer } from 'azaleajs:archetypes/fuzzer';
import { Gatherer } from 'azaleajs:archetypes/gatherer';
import { Hide } from 'azaleajs:archetypes/hide';
import { Hopper } from 'azaleajs:archetypes/hopper';
import { Hunter } from 'azaleajs:archetypes/hunter';
import { Idler } from 'azaleajs:archetypes/idler';
import { Investigate } from 'azaleajs:archetypes/investigate';
import { Miner } from 'azaleajs:archetypes/miner';
import { Scout } from 'azaleajs:archetypes/scout';
import { Socialite } from 'azaleajs:archetypes/socialite';
import { Survivor } from 'azaleajs:archetypes/survivor';
import { Wanderer } from 'azaleajs:archetypes/wanderer';
import { Idle } from 'azaleajs:archetypes/idle';
import { Afk } from 'azaleajs:archetypes/afk';
import { Lumberjack } from 'azaleajs:archetypes/lumberjack';
import { Crowd } from 'azaleajs:archetypes/crowd';
import { Survival } from 'azaleajs:archetypes/survival';
import { Drifter } from 'azaleajs:archetypes/drifter';

export const PREMADE = [Survival, Casual, Survivor, Brawler, Scout, Socialite, Idler, Wanderer, Explorer, Chatter,
  Commander, Fuzzer, Clicker, Fighter, Hunter, Miner, Builder, Gatherer, Follower, Hopper, Chaos, Flee, Hide, Investigate,
  Eat, Idle, Afk, Lumberjack, Crowd, Drifter];
