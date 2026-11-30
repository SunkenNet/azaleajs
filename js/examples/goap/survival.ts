// Eating is more urgent when starving, and a low-priority goal clears nearby mineable blocks with the mine controller.
import { Blackboard, GoalSpec, ActionSpec, Predicates, Facts, Controllers, PredicateRegistry } from 'azaleajs:goap';

export class EatWhenHungry {
  public id(): string {
    return 'eat_when_hungry';
  }

  public define(spec: GoalSpec): void {
    spec.requiresNot(Predicates.HUNGRY);
  }

  public insistence(bb: Blackboard): number {
    const reg = PredicateRegistry.shared();
    if (!bb.has(reg.id(Predicates.HUNGRY)) || !bb.has(reg.id(Predicates.HAS_FOOD))) {
      return 0.0;
    }
    if (bb.has(reg.id(Predicates.STARVING))) {
      return 0.85;
    }
    return 0.55;
  }
}

export class ClearNearbyBlocks {
  public id(): string {
    return 'clear_blocks';
  }

  public define(spec: GoalSpec): void {
    spec.requiresNot(Predicates.HAS_MINEABLE);
  }

  public insistence(bb: Blackboard): number {
    if (bb.has(PredicateRegistry.shared().id(Predicates.HAS_MINEABLE))) {
      return 0.15;
    }
    return 0.0;
  }
}

export class MineBlock {
  public id(): string {
    return 'mine_block';
  }

  public define(spec: ActionSpec): void {
    spec.requires(Predicates.HAS_MINEABLE);
    spec.deletes(Predicates.HAS_MINEABLE);
    spec.controller(Controllers.MINE);
  }

  public cost(bb: Blackboard): number {
    return 1.0 + bb.fact(Facts.DIST_TO_BLOCK, 2.0) * 0.1;
  }
}
