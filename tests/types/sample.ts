/// <reference path="../../js/types/azaleajs.d.ts" />
import { Client, RadiusGoal, XZRadiusGoal, WalkDirection, ChatPacket, Entity } from 'azaleajs:client';
import { Archetype } from 'azaleajs:archetype';
import { Scenario } from 'azaleajs:run';
import { Predicates, ActionSpec, Blackboard, Controllers } from 'azaleajs:goap';
import { Clicker } from 'azaleajs:bots';
import { craft, mineAndCollect, bestToolFor } from 'azaleajs:skills';
import { registry } from 'azaleajs:registry';
import { Player } from 'azaleajs:player';

const client: Client = Client.join({ username: 'x', address: 'localhost:25565' });
client.on('chat', (packet: ChatPacket) => {
  if (packet.content === 'come' && packet.sender) {
    const player: Entity | null = client.nearestEntity((entity) => entity.username === packet.sender);
    if (player) client.startGoto(new RadiusGoal(player.position, 2));
  }
});
client.once('spawn', async () => {
  await client.goto(new RadiusGoal({ x: 1, y: 2, z: 3 }, 1));
  await client.goto(new XZRadiusGoal(10, 10, 2), { allowMining: false });
  client.walk(WalkDirection.Forward);
  client.setDirection(90, 0);
  const block = client.world().findBlock(['stone'], { maxDistance: 8 });
  if (block && client.canMine(block)) await client.mine(block.position);
  const food = client.inventory().playerItems().find((item) => item.food !== null);
  if (food) await client.equip(food.kind);
});

export class Pacer extends Archetype {
  static id = 'pacer';
  static description = 'paces';
  async step(): Promise<void> {
    const outcome = await this.act('walk', () => this.player.gotoXZ(1, 2, 1, 5000));
    if (outcome === 'arrived') this.count('arrived');
    await this.pause(500);
  }
}

export class Dig {
  id(): string { return 'dig'; }
  define(spec: ActionSpec): void { spec.requires(Predicates.HAS_MINEABLE).controller(Controllers.MINE); }
  cost(bb: Blackboard): number { return 1 + bb.fact('distToBlock', 2); }
}

// An archetype that orders from an NPC's menu: the window and key verbs (waitForWindow, windowSlots, hold, closeWindow)
// and the mineflayer-style `bot` facade.
export class Customer extends Clicker {
  static id = 'customer';
  static description = 'orders a drink at the counter NPC';

  async step(): Promise<void> {
    const barista = this.player.nearestNamed(['Barista'], 24);
    if (barista === null) {
      await super.step();
      return;
    }
    await this.act('order', () => this.player.useEntity(barista));
    const menu = await this.player.waitForWindow(3000);
    this.expect(menu !== null, 'no-menu', 'the barista opened no menu');
    const names: string[] = this.player.windowSlots().map((entry) => entry.name);
    if (names.length > 0) await this.player.clickSlot(0);
    this.player.closeWindow();
    await this.player.hold('forward', 300);
    const yaw: number | undefined = this.player.bot?.entity.yaw;
    if (yaw !== undefined) await this.player.bot?.look(yaw, 0);
    await this.pause(2000);
  }
}

const scenario: Scenario = { duration: '2m', bots: [{ archetype: 'wanderer', count: 2 }, { archetype: Pacer }, { archetype: Customer }], allow: [] };
export default scenario;

// Skills and the game data: a crafting table from logs, an advancement as it happens.

export async function firstTable(player: Player): Promise<boolean> {
  const logs = await mineAndCollect(player, '#logs', 1);
  if (!logs.ok) return false;
  const planks = await craft(player, 'oak_planks', 4);
  const table = await craft(player, 'crafting_table');
  const tool = bestToolFor(player, 'stone');
  const needs: number = registry().recipesFor('crafting_table')[0]?.needs[0]?.count ?? 0;
  player.client.on('advancement', (advancement) => console.log(advancement.id, advancement.done));
  return planks.ok && table.ok && (tool === null || tool.correct) && needs === 4;
}

// Goals, reactions and classes: a goal of one's own, a reflex, a brain that leans on them.

import { Goal, GoalContext, obtain, carried } from 'azaleajs:goals';
import { Reaction, ReactionContext, runFrom } from 'azaleajs:reactions';
import { classes } from 'azaleajs:classes';
import { Perception } from 'azaleajs:senses';
import { Survival } from 'azaleajs:bots';

export class Torches extends Goal {
  static id = 'torches';
  static facet = 'items';
  static defaults = { count: 16 };
  done(ctx: GoalContext): boolean {
    return carried(ctx, 'torch') >= this.params.count;
  }
  async run(ctx: GoalContext) {
    return obtain(ctx, 'torch', this.params.count);
  }
}

export class Ranged extends Reaction {
  static id = 'ranged';
  trigger(perception: Perception): number {
    return perception.incoming !== null ? 0.8 : 0;
  }
  async run(ctx: ReactionContext): Promise<void> {
    const from = ctx.perception.incoming?.position;
    if (from) await runFrom(ctx.player, from, 600);
  }
}

export class Lamplighter extends Survival {
  static id = 'lamplighter';
  static goals = [{ goal: 'torches', weight: 5 }, { facet: 'story', weight: 10 }, { rest: 0.05 }];
  static reactions = ['explosive', Ranged];
}

export async function creeperTier(): Promise<number> {
  const table = await classes();
  return table.entity('creeper').tier + table.members('entity', 'hostile', [1, 4]).length;
}

// Sprint: a scenario that sprints, and the wall-clock timers a script keeps for what a real server takes.
import { wallSleep, wallTimeout, machineNow } from 'azaleajs:runtime';

export const sprinted: Scenario = { sprint: true, duration: '10m', bots: [{ archetype: 'wanderer', count: 3 }] };

export async function graceOnTheWall(): Promise<number> {
  const started = machineNow();
  wallTimeout(() => {}, 10);
  await wallSleep(20);
  return machineNow() - started;
}

// What a Bedrock player knows, and how it answers.
export async function bedrock(client: Client): Promise<string[]> {
  const { camera, sky, shapes } = client.bedrockState(['camera', 'sky', 'shapes']);
  const { packets, hud, disconnect } = client.bedrockState();
  const names: string[] = [camera.preset, sky.fog.using, hud.title.text, ...packets.ignored, ...shapes.map((shape) => shape.type)];
  const open = client.dialog();
  if (open !== null && open.kind === 'form') {
    names.push(client.answerDialog({ button: open.buttons[0]?.label ?? 0, values: { Name: 'Ada' } }).did);
    const layout = client.screenLayout({ name: 'button' });
    const { x, y, shown } = layout.parts[0];
    const over: string | undefined = client.pointAt(x, y).over?.button ?? shown;
    client.clickAt(x, y, { button: 'right', text: over });
    const stuck: boolean = !client.scrollAt(x, y, 20).scrolled;
    names.push(String(stuck), ...client.bedrockState(['asserts']).asserts.map((one) => one.reason));
  }
  client.closeDialog({ busy: true });
  const self = client.bedrockEntity();
  names.push(...(self?.flags ?? []), ...(client.bedrockEntity(7)?.equipment?.main_hand?.lore ?? []));
  client.moveItem({ container: 'inventory', slot: 0 }, { container: 'window', slot: 3 }, 2);
  const map = client.readMap({ id: '9', path: 'map.png' });
  return disconnect === null && map.known ? names : [disconnect?.message ?? ''];
}
