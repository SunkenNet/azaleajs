// A utility goal that swings the arm now and then (8 s cooldown). A GOAP brain runs utility goals when no GOAP goal
// wants anything.
import { Status } from 'azaleajs:goap';
import type { ControllerContext } from 'azaleajs:goap';

export class GreeterGoal {
  public id(): string {
    return 'scripted_greeter';
  }

  public utility(ctx: ControllerContext): number {
    return 0.04;
  }

  public applicable(ctx: ControllerContext): boolean {
    return true;
  }

  public start(ctx: ControllerContext): void {}

  public tick(ctx: ControllerContext): string {
    ctx.client.swingArm();
    return Status.COMPLETE;
  }

  public stop(ctx: ControllerContext): void {}

  public minCooldownMs(): number {
    return 8000;
  }
}
