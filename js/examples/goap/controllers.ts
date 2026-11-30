// A scripted controller (eat by holding use for 30 ticks) and the action that uses it.
import { Blackboard, ActionSpec, Predicates, ControllerStep } from 'azaleajs:goap';
import type { ControllerContext } from 'azaleajs:goap';

export class QuickEatController {
  private ticks: number = 0;

  public id(): string {
    return 'quickEat';
  }

  public start(ctx: ControllerContext): void {
    this.ticks = 0;
  }

  public tick(ctx: ControllerContext): string {
    if (this.ticks === 0) {
      ctx.client.useItem();
    }
    this.ticks = this.ticks + 1;
    if (this.ticks >= 30) {
      return ControllerStep.DONE;
    }
    return ControllerStep.RUNNING;
  }

  public stop(ctx: ControllerContext): void {}
}

export class QuickEat {
  public id(): string {
    return 'quick_eat';
  }

  public define(spec: ActionSpec): void {
    spec.requires(Predicates.HAS_FOOD);
    spec.deletes(Predicates.HUNGRY);
    spec.controller('quickEat');
  }

  public cost(bb: Blackboard): number {
    return 0.9;
  }
}
