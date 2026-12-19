// Run against a disposable BDS with bedrock/fixtures/actors enabled. With the probe and lantern resource packs (and
// lantern-actors, lantern-override) it also checks the client model: pack geometry and textures, MoLang render and
// animation controllers, and what screenshots show of each actor.
import { Client } from 'azaleajs:client';
import { report } from 'azaleajs:report';

const client = Client.join({ username: 'ActorTest' });
const kind = 'azaleajs:probe';
const selector = '@e[type=' + kind + ',r=10,c=1]';

async function check(stage, predicate) {
  let actor;
  for (let tick = 0; tick < 100; tick++) {
    await client.waitTicks(1);
    actor = client.nearestEntity(e => e.kind === kind, 10);
    if (predicate(actor)) return actor;
  }
  throw new Error(stage + ' timed out, last observation ' + JSON.stringify(actor));
}

// Wait for an actor of `type` whose client model satisfies `predicate`.
async function model(stage, type, predicate, ticks = 100, id = null) {
  let actor;
  for (let tick = 0; tick < ticks; tick++) {
    await client.waitTicks(1);
    actor = id === null ? client.nearestEntity(e => e.kind === type, 10) : client.entity(id);
    if (actor?.model && predicate(actor.model, actor)) return actor;
  }
  throw new Error(stage + ' timed out, last model ' + JSON.stringify(actor?.model ?? null));
}

function shot(name, id) {
  const drawn = client.screenshot({ path: '.azaleajs/media/' + name + '.png' });
  const actor = (drawn.actors ?? []).find(a => a.runtime_id === id);
  if (!actor) throw new Error(name + ': actor ' + id + ' missing from the screenshot');
  const visible = Object.entries(actor.landmarks ?? {}).filter(([, l]) => l.visible).map(([bone]) => bone);
  return { pixels: actor.pixels, model: actor.model, visible, bounds: actor.bounds ?? null };
}

function expectModel(name, id, minimum = 300) {
  const seen = shot(name, id);
  if (!seen.model || seen.pixels < minimum || seen.visible.length < 2) {
    throw new Error(name + ': expected the pack model with visible landmarks, got ' + JSON.stringify(seen));
  }
  return seen;
}

const state = (m, alias) => m.controllers?.[alias]?.state;

async function lifecycle() {
  client.sendCommand('fill ~-2 210 ~-2 ~4 210 ~5 white_concrete');
  client.sendCommand('execute align xz run tp @s ~0.5 211 ~0.5 0 0');
  await client.waitTicks(15);
  client.setDirection(0, 0);
  client.sendCommand('summon ' + kind + ' ~ ~1 ~3');
  const entity = await check('spawn', e => e && Math.abs(e.width - 1.25) < 0.01
    && Math.abs(e.height - 1.5) < 0.01);
  const { id, width, height } = entity;
  const start = entity.position.clone();
  if (client.entityLookingAt(5)?.id !== id) throw new Error('Probe missing from crosshair');
  if (!client.entityInteract(entity)) throw new Error('Could not interact with probe');
  const grown = await check('component change', e => e?.id === id && Math.abs(e.height - 3) < 0.01);
  const grownHeight = grown.height;
  await check('add-on callback', e => e?.id === id && e.customName === 'Probe 1');
  if (!client.entityInteract(id)) throw new Error('Second interaction failed');
  await check('dynamic property', e => e?.id === id && e.customName === 'Probe 2');
  client.screenshot({ path: '.azaleajs/media/actor.png' });
  client.sendCommand('tp ' + selector + ' ~2 ~1 ~3');
  const moved = await check('movement', e => e?.id === id && e.position.distanceTo(start) > 1.9);
  const distance = moved.position.distanceTo(start);
  client.sendCommand('event entity ' + selector + ' azaleajs:remove');
  await check('despawn', e => !e && !client.entity(id));
  if (client.entityInteract(id)) throw new Error('Interaction succeeded after despawn');
  report.section('actorTest', { id, kind, width, height, grownHeight, interactions: 2, distance, removed: true });
  console.log('Verified add-on entity spawn, component change, movement and despawn');
}

// The primary fixture: variant-driven controller (idle, raise as growth, idle again as recovery).
async function probeModel() {
  client.sendCommand('execute align xz run tp @s ~0.5 211 ~0.5 0 0');
  await client.waitTicks(10);
  client.setDirection(0, 0);
  client.sendCommand('summon ' + kind + ' ~ ~1 ~3 180 0');
  const first = await model('probe model', kind, m => !m.fallback && m.geometry?.[0] === 'geometry.azaleajs.signal'
    && state(m, 'motion') === 'idle');
  const id = first.id;
  if (first.model.textures[0] !== 'textures/entity/signal') throw new Error('texture alias ' + first.model.textures);
  client.lookAt(first.position.offset(0, 0.9, 0));
  await client.waitTicks(3);
  const front = expectModel('model-front', id);
  // Second angle: from the probe's side.
  client.sendCommand('tp @s ~3 ~ ~3');
  await client.waitTicks(8);
  client.lookAt(first.position.offset(0, 0.9, 0));
  await client.waitTicks(3);
  const side = expectModel('model-side', id);
  // Terrain between camera and actor hides the model, but not its collision box for picking.
  client.sendCommand('fill ~-1 ~ ~-1 ~-1 ~3 ~1 purple_concrete');
  await client.waitTicks(10);
  const hidden = shot('model-occluded', id);
  if (hidden.pixels !== 0) throw new Error('model visible through terrain: ' + JSON.stringify(hidden));
  client.sendCommand('fill ~-1 ~ ~-1 ~-1 ~3 ~1 air');
  client.sendCommand('tp @s ~-3 ~ ~-3');
  await client.waitTicks(10);
  client.lookAt(first.position.offset(0, 0.9, 0));
  // A second actor beside it must stay idle throughout.
  client.sendCommand('summon ' + kind + ' ~2.5 ~1 ~3 180 0');
  await client.waitTicks(10);
  const other = client.nearestEntity(e => e.kind === kind && e.id !== id, 10);
  if (!other?.model || state(other.model, 'motion') !== 'idle') throw new Error('second probe missing');
  const rest = client.entity(id).model.landmarks;
  // Growth: a use-on-entity interaction triggers azaleajs:grow (variant 2).
  if (!client.entityInteract(id)) throw new Error('Could not interact with the probe');
  const raised = await model('growth', kind, m => state(m, 'motion') === 'raise', 100, id);
  const entered = raised.model.controllers.motion;
  if (entered.entered !== 1 || raised.variant !== 2) throw new Error('growth state ' + JSON.stringify(entered));
  const samples = [];
  for (const at of [0.25, 0.5, 1.0]) {
    const seen = await model('raise ' + at, kind, m => m.controllers.motion.time >= at, 60, id);
    const m = seen.model;
    if (state(m, 'motion') !== 'raise') throw new Error('left raise at ' + at);
    samples.push({ at: m.controllers.motion.time, mast: m.landmarks.mast, bounds: shot('model-raise-' + at, id).bounds });
  }
  const moved = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]);
  if (moved(samples[0].mast, rest.mast) < 0.02 || moved(samples[1].mast, samples[2].mast) < 0.02) {
    throw new Error('raise pose did not move the mast ' + JSON.stringify(samples));
  }
  if (JSON.stringify(samples[0].bounds) === JSON.stringify(samples[2].bounds)) {
    throw new Error('no visible motion in screenshots ' + JSON.stringify(samples));
  }
  const still = client.entity(other.id).model.controllers.motion;
  if (still.state !== 'idle' || still.entered !== 0) throw new Error('second probe changed ' + JSON.stringify(still));
  // Recovery: the server sets the variant back to 0.
  client.sendCommand('event entity @e[type=' + kind + ',name="Probe 1"] azaleajs:idle');
  const recovered = await model('recovery', kind, m => state(m, 'motion') === 'idle', 100, id);
  if (recovered.model.controllers.motion.entered !== 2) throw new Error('recovery ' + JSON.stringify(recovered.model.controllers));
  // Respawning gives a new actor whose controller starts from its initial state.
  client.sendCommand('event entity @e[type=' + kind + ',name="Probe 1"] azaleajs:remove');
  await client.waitTicks(10);
  client.sendCommand('summon ' + kind + ' ~ ~1 ~3 180 0');
  const respawned = await model('respawn', kind, (m, e) => e.id !== id && e.id !== other.id && state(m, 'motion') === 'idle');
  const fresh = respawned.model.controllers.motion;
  if (fresh.entered !== 0 || fresh.time > 2) throw new Error('respawn kept state ' + JSON.stringify(fresh));
  client.sendCommand('event entity @e[type=' + kind + '] azaleajs:remove');
  await client.waitTicks(10);
  return { front: front.pixels, side: side.pixels, frontLandmarks: front.visible.length, sideLandmarks: side.visible.length,
    occluded: hidden.pixels, raise: samples.map(s => s.at), secondActor: still.state, respawnEntered: fresh.entered };
}

// The second asset variant: property-driven controller with entry and exit actions and a texture override.
async function lanternModel() {
  const type = 'labtest:lantern';
  client.setDirection(0, 0);
  client.sendCommand('summon ' + type + ' ~ ~1 ~3 180 0');
  const first = await model('lantern model', type, m => !m.fallback && m.geometry?.[0] === 'geometry.labtest.lantern'
    && state(m, 'phases') === 'rest', 200);
  const id = first.id;
  if (first.properties?.['labtest:phase'] !== 0) throw new Error('synced property ' + JSON.stringify(first.properties));
  if (!/override/i.test(first.model.texture_packs?.[0] ?? '')) throw new Error('texture override lost: ' + first.model.texture_packs);
  client.lookAt(first.position.offset(0, 0.8, 0));
  await client.waitTicks(3);
  const seen = expectModel('lantern-rest', id, 150);
  if (!client.entityInteract(id)) throw new Error('Could not interact with the lantern');
  const growing = await model('lantern growth', type, m => state(m, 'phases') === 'growing', 100, id);
  const m = growing.model;
  if (m.variables.grow_count !== 1 || m.variables.sway_weight !== 0 || m.textures[0] !== 'textures/entity/lantern_glow') {
    throw new Error('on_entry or texture array ' + JSON.stringify(m));
  }
  if (growing.properties['labtest:phase'] !== 1) throw new Error('property ' + JSON.stringify(growing.properties));
  const held = await model('grow held', type, mm => mm.controllers.phases.time >= 1.2, 60, id);
  // Animation events: a timeline script, a sound and a particle at the lamp's wick locator, each once.
  const events = (held.model.events ?? []).map(e => e.kind + ':' + e.name).join(',');
  const { wick, lamp } = held.model.landmarks;
  if (events !== 'timeline:,sound:labtest.lantern.chime,particle:labtest:lantern_spark' || held.model.variables.grow_events !== 1
    || !wick || wick[1] <= lamp[1]) {
    throw new Error('animation events or locator ' + JSON.stringify({ events, variables: held.model.variables, wick, lamp }));
  }
  // The chime comes from the pack's sound_definitions.json and its WAV, and the client's mixer played it.
  const chime = held.model.events.find(e => e.kind === 'sound');
  const audio = client.bedrockState().audio;
  if (chime.file !== 'sounds/labtest/lantern_chime' || !chime.present || !chime.played || !(audio?.played >= 1)) {
    throw new Error('sound playback ' + JSON.stringify({ chime, audio }));
  }
  client.sendCommand('event entity @e[type=' + type + '] labtest:recover');
  const recovering = await model('lantern recovery', type, mm => state(mm, 'phases') === 'recovering', 100, id);
  if (recovering.model.variables.sway_weight !== 0.5) throw new Error('on_exit ' + JSON.stringify(recovering.model.variables));
  const rested = await model('lantern rest', type, mm => state(mm, 'phases') === 'rest', 100, id);
  const back = rested.model.controllers.phases;
  if (back.entered !== 3 || rested.properties['labtest:phase'] !== 2) throw new Error('finish ' + JSON.stringify(back));
  client.sendCommand('event entity @e[type=' + type + '] labtest:remove');
  await client.waitTicks(10);
  return { pixels: seen.pixels, landmarks: seen.visible.length, entered: back.entered, texturePack: first.model.texture_packs[0],
    events: (held.model.events ?? []).length };
}

client.once('spawn', async () => {
  try {
    await client.waitTicks(15);
    await lifecycle();
    const probe = await probeModel();
    const lantern = await lanternModel();
    report.section('modelTest', { probe, lantern });
    console.log('Verified pack models, landmarks, occlusion, animation controllers and the second asset variant');
  } catch (error) {
    report.problem('actorTest', client.username(), String(error));
    console.error(String(error));
  } finally {
    client.disconnect();
  }
});
