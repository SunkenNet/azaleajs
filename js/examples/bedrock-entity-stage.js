// Bedrock Entity Lab stage in a DISPOSABLE world: needs bedrock/fixtures/entity-stage merged into the actors behavior
// pack (scripts/bedrock-entity-world.py --unpacked) and the probe resource pack. The stage builds at Y 200..211 around
// the player and replays eight scenes. Every client tick is logged to a movie trace that
// `scripts/bedrock-visual.py entity` replays and scores.
import { Client } from 'azaleajs:client';
import { report } from 'azaleajs:report';

const TRACE = '.azaleajs/media/entity/stage.gob.gz';
const SCENES = ['front', 'profile', 'rear', 'walk', 'wave', 'scan', 'pair', 'occlusion'];
const client = Client.join({ username: 'StageTest' });

client.once('spawn', async () => {
  try {
    await client.waitTicks(20);
    client.traceStart(TRACE);
    client.sendCommand('function az_actors');
    // 200 ticks of setup, eight 160-tick scenes and 40 ticks of slates.
    let first = null;
    const states = {};
    for (let tick = 0; tick < 200 + SCENES.length * 160 + 80; tick++) {
      await client.waitTicks(1);
      const probes = client.entities().filter(e => e.kind === 'azaleajs:probe');
      if (first === null && probes.length > 0) first = tick;
      for (const p of probes) {
        const s = p.model?.controllers?.motion?.state;
        if (s) states[s] = (states[s] ?? 0) + 1;
        if (p.model?.fallback) throw new Error('probe drawn as a box: ' + p.model.fallback);
      }
    }
    const trace = client.traceStop();
    if (first === null) throw new Error('the stage never spawned a probe');
    for (const s of ['idle', 'walk', 'raise', 'sweep']) {
      if (!states[s]) throw new Error('the stage never showed controller state ' + s + ': ' + JSON.stringify(states));
    }
    report.section('stage', { frames: trace.frames, firstProbe: first, states });
    console.log('Recorded the entity stage: ' + trace.frames + ' ticks');
  } catch (error) {
    report.problem('stage', client.username(), String(error));
    console.error(String(error));
  } finally {
    client.disconnect();
  }
});
