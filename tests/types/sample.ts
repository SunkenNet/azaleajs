/// <reference path="../../js/types/azaleajs.d.ts" />
import { Client, RadiusGoal, XZRadiusGoal, WalkDirection, ChatPacket, Entity } from 'azaleajs:client';
import { Archetype } from 'azaleajs:archetype';
import { Scenario } from 'azaleajs:run';
import { Predicates, ActionSpec, Blackboard, Controllers } from 'azaleajs:goap';
import { Clicker } from 'azaleajs:bots';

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
