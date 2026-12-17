// Run against scripts/bds.sh --accept-eula bedrock/fixtures/orbit
import { Client } from 'azaleajs:client';
import { report } from 'azaleajs:report';

const client = Client.join({ username: 'ParticleTest' });
const effect = 'azaleajs:orbit';
const media = '.azaleajs/media/';

client.once('spawn', async () => {
  let recording = false;
  try {
    client.sendCommand('time set day');
    client.setDirection(0, 0);
    await client.waitTicks(8);
    client.screenshot({ path: media + 'before.png' });
    if (process.env.AZALEAJS_RECORD === '1') {
      client.recordStart(media + 'orbit.mp4', 24);
      recording = true;
    }
    client.sendCommand('particle ' + effect + ' ~ ~2 ~4');

    const deadline = Date.now() + 10000;
    let first;
    while (Date.now() < deadline) {
      await client.waitTicks(1);
      const frame = client.bedrockState().particles;
      const emitter = frame.emitters.find(e => e.effect === effect);
      if (emitter?.count !== 48 || frame.instances < 48) continue;
      if (!first) {
        first = emitter;
        client.screenshot({ path: media + 'orbit.png' });
      } else if (emitter.id === first.id && emitter.age - first.age >= 0.5) {
        // The pack rotates each particle by 90 degrees per second at radius 1.2.
        const angle = (emitter.age - first.age) * Math.PI / 2;
        const [x, y, z] = emitter.position;
        const dx = first.sample[0][0] - x;
        const dy = first.sample[0][1] - y;
        const [a, b, c] = emitter.sample[0];
        const error = Math.hypot(a - x - dx * Math.cos(angle) + dy * Math.sin(angle),
          b - y - dx * Math.sin(angle) - dy * Math.cos(angle), c - z);
        if (!(Math.abs(Math.hypot(dx, dy) - 1.2) < 0.01 && error < 0.02)) {
          throw new Error('unexpected MoLang orbit, position error ' + error);
        }
        client.screenshot({ path: media + 'later.png' });
        report.section('particles', { effect, count: emitter.count, instances: frame.instances,
          dropped: frame.dropped, first: first.sample[0], later: emitter.sample[0], error });
        console.log('Verified MoLang orbit with ' + emitter.count + ' particles');
        return;
      }
    }
    throw new Error('No moving 48-particle orbit. Check the resource pack and operator permission.');
  } catch (error) {
    report.problem('particles', client.username(), String(error));
    console.error(String(error));
  } finally {
    if (recording) {
      try {
        await client.waitTicks(40);
        report.section('video', client.recordStop());
      } catch (error) {
        report.problem('video', client.username(), String(error));
      }
    }
    client.disconnect();
  }
});
