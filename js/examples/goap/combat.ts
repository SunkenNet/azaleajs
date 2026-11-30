// A stronger `defend` goal (more urgent when the bot is badly hurt or swarmed) and a `flee` action for when fighting is
// hopeless.
import { Blackboard, GoalSpec, ActionSpec, Predicates, Controllers, PredicateRegistry } from 'azaleajs:goap';

export class DefendAgainstHostiles {
  public id(): string {
    return 'defend';
  }

  public define(spec: GoalSpec): void {
    spec.requiresNot(Predicates.NEAR_HOSTILE);
  }

  public insistence(bb: Blackboard): number {
    const reg = PredicateRegistry.shared();
    if (!bb.has(reg.id(Predicates.NEAR_HOSTILE))) {
      return 0.0;
    }
    let urgency = 0.7;
    if (bb.has(reg.id(Predicates.CRITICAL_HEALTH))) {
      urgency = 1.0;
    }
    if (bb.has(reg.id('swarmed'))) {
      urgency = urgency + 0.2;
    }
    return urgency;
  }
}

export class FleeFromHostile {
  public id(): string {
    return 'flee';
  }

  public define(spec: ActionSpec): void {
    spec.requires(Predicates.NEAR_HOSTILE);
    spec.requires(Predicates.CRITICAL_HEALTH);
    spec.deletes(Predicates.NEAR_HOSTILE);
    spec.controller(Controllers.FLEE);
  }

  public cost(bb: Blackboard): number {
    return 0.5;
  }
}
