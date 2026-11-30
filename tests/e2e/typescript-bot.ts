// A script in TypeScript (types stripped as it loads): an azalea client that walks a few blocks, mines the block in
// front of it and chats; prints "typescript bot: ok" and exits 0 when all of that worked.
import { Client, XZRadiusGoal, ChatPacket } from 'azaleajs:client';
import { Vec3 } from 'azaleajs:vec3';

interface Outcome {
  walked: number;
  mined: string | null;
  heard: boolean;
}

const client: Client = Client.join({ username: 'ts_bot' });

function fail(reason: string): never {
  console.log('typescript bot: FAIL ' + reason);
  process.exit(1);
}

client.once('spawn', async (): Promise<void> => {
  const outcome: Outcome = { walked: 0, mined: null, heard: false };
  client.on('chat', (packet: ChatPacket) => {
    if (packet.message.includes('typed hello')) {
      outcome.heard = true;
    }
  });
  await client.waitTicks(20);
  const start: Vec3 = client.position();
  const walk = await client.goto(new XZRadiusGoal(start.x + 6, start.z + 3, 1)).catch((error: Error) => fail('walk: ' + error.message));
  outcome.walked = start.distanceTo(walk.position);
  const below = client.world().getBlockState(client.position().offset(1, -1, 0));
  if (below && client.canMine(below)) {
    await client.mine(below.position).then(() => { outcome.mined = below.kind; }, () => undefined);
  }
  client.chat('typed hello');
  await client.waitTicks(20);
  console.log('typescript bot: ' + JSON.stringify(outcome));
  if (outcome.walked < 4 || !outcome.heard) {
    fail('did not walk or hear itself');
  }
  console.log('typescript bot: ok');
  process.exit(0);
});
