// Reaching the objective grows more insistent with distance, and a cheaper-when-near `wander_to_objective` competes
// with walking by A*.
import { Blackboard, GoalSpec, ActionSpec, Predicates, Facts, Controllers } from 'azaleajs:goap';

export class ReachObjective {
  public id(): string {
    return 'reach_objective';
  }

  public define(spec: GoalSpec): void {
    spec.requires(Predicates.AT_OBJECTIVE);
  }

  public insistence(bb: Blackboard): number {
    return 0.2 + bb.fact(Facts.DIST_TO_OBJECTIVE, 0.0) * 0.01;
  }
}

export class MoveToObjective {
  public id(): string {
    return 'move_to_objective';
  }

  public define(spec: ActionSpec): void {
    spec.adds(Predicates.AT_OBJECTIVE);
    spec.controller(Controllers.MOVE_TO);
  }

  public cost(bb: Blackboard): number {
    return 1.0 + bb.fact(Facts.DIST_TO_OBJECTIVE, 8.0) * 0.1;
  }
}

export class WanderToObjective {
  public id(): string {
    return 'wander_to_objective';
  }

  public define(spec: ActionSpec): void {
    spec.adds(Predicates.AT_OBJECTIVE);
    spec.controller(Controllers.WANDER);
  }

  public cost(bb: Blackboard): number {
    return 1.0 + bb.fact(Facts.DIST_TO_OBJECTIVE, 8.0) * 0.12;
  }
}
