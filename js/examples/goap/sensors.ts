// A sensor that marks the bot `swarmed` when it sees three or more hostiles.
import { Blackboard, Facts, PredicateRegistry } from 'azaleajs:goap';
import type { ControllerContext } from 'azaleajs:goap';
import type { Perception } from 'azaleajs:senses';

export class SwarmSensor {
  public sense(perception: Perception, ctx: ControllerContext, out: Blackboard): void {
    const hostiles = out.fact(Facts.VISIBLE_HOSTILES, 0.0);
    out.setFact('swarmSize', hostiles);
    out.set(PredicateRegistry.shared().id('swarmed'), hostiles >= 3.0);
  }
}
