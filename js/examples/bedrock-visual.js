// Bedrock visual calibration in a DISPOSABLE world. Replaces blocks around spawn at Y 200..207.
// Use with --edition bedrock, or copy through MCP and run with bots_play.
import { Client } from 'azaleajs:client';
import { report } from 'azaleajs:report';
import scene from 'azaleajs:examples/bedrock-scene.json';

const client = Client.join({ username: 'VisualTest' });
client.once('spawn', async () => {
  try {
    await client.waitTicks(20);
    for (const command of scene.setup) client.sendCommand(command);
    await client.waitTicks(40);
    const { x, y, z } = client.position();
    const floor = client.world().getBlockState({ x, y: 200, z });
    if (Math.abs(y - 201) > 0.1 || floor?.kind !== 'white_concrete') {
      throw new Error('Scene setup failed. Check operator permissions and terrain updates.');
    }
    const views = [];
    for (const [yaw, pitch] of scene.views) {
      client.setDirection(yaw, pitch);
      await client.waitTicks(Math.floor(scene.ticksPerView / 2));
      const path = '.azaleajs/media/view-' + views.length + '.png';
      client.screenshot({ path, trace: true, overlay: false });
      views.push({ path, yaw, pitch, frame: client.bedrockState().frame });
      await client.waitTicks(Math.ceil(scene.ticksPerView / 2));
    }
    report.section('views', views);
  } catch (error) {
    report.problem('views', client.username(), String(error));
    console.error(String(error));
  } finally {
    client.disconnect();
  }
});
