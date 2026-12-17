// Included only in the disposable test world or the opt-in Entity Lab add-on.
import { system, world } from '@minecraft/server';

const scenes = ['front', 'profile', 'rear', 'walk', 'wave', 'scan', 'pair', 'occlusion'];
const duration = 160;
const run = new Map();
const type = 'azaleajs:probe';

function stage(player) {
  const { x, z } = player.location;
  const X = Math.floor(x), Z = Math.floor(z);
  const pos = (dx, dy, dz) => ({ x: X + 0.5 + dx, y: 201 + dy, z: Z + 0.5 + dz });
  const cmd = text => player.runCommand(text);
  const fill = (x1, y1, z1, x2, y2, z2, block) =>
    cmd('fill ' + [X+x1, y1, Z+z1, X+x2, y2, Z+z2, block].join(' '));
  const slate = block => fill(-9, 201, -2, 9, 210, -2, block);
  const camera = (dx, dy, dz, height = 1.55) => {
    player.camera.setCamera('minecraft:free', {
      location: pos(dx, dy, dz), facingLocation: pos(0, height, 0)
    });
  };
  const probes = [];
  function spawn(dx, mode) {
    const entity = player.dimension.spawnEntity(type, pos(dx, 0, 0));
    probes.push(entity);
    entity.setRotation({ x: 0, y: 180 });
    entity.triggerEvent('azaleajs:' + mode);
    return entity;
  }
  const clear = () => {
    for (const e of probes.splice(0)) if (e.isValid) e.remove();
  };
  function finish() {
    clear();
    // A new run builds around the player. Restore the same origin so the
    // stage walls cannot move into the next take's camera path.
    player.teleport(pos(0, 0, 0), { rotation: { x: 0, y: 0 } });
    player.camera.clear();
    cmd('hud @s reset all');
    slate('air');
    fill(0, 201, -1, 0, 205, -1, 'air');
  }
  let main;
  return {
    finish,
    tick(t) {
      if (t === -100) {
        cmd('gamerule sendcommandfeedback false');
        cmd('gamemode creative @s');
        cmd('time set noon');
        cmd('weather clear');
        cmd('gamerule dodaylightcycle false');
        cmd('gamerule doweathercycle false');
        cmd('hud @s hide all');
        // Earlier fixtures in the same world may have built here. A clean
        // world is already empty, so clearing keeps both runs identical.
        fill(-12, 201, -12, 12, 212, 12, 'air');
        fill(-12, 200, -12, 12, 200, 12, 'white_concrete');
        player.teleport(pos(0, 0, -4), { rotation: { x: 0, y: 0 } });
        for (const n of [-11, 11]) {
          fill(-11, 201, n, 11, 211, n, 'gray_concrete');
          fill(n, 201, -10, n, 211, 10, 'gray_concrete');
        }
        camera(0, 1.55, -3.5);
      }
      if (t === -60) slate('red_concrete');
      if (t === -40) slate('yellow_concrete');
      if (t === -20) slate('blue_concrete');
      if (t === 0) {
        slate('air');
        main = spawn(0, 'idle');
        camera(0, 1.55, -2.8);
      }
      if (t >= 0 && t < scenes.length * duration) {
        const i = Math.floor(t / duration), k = t % duration;
        if (k === 0) {
          switch (i) {
            case 1: camera(2.5, 2.2, -1.7); break;
            case 2: camera(-1.2, 2.8, 2.8); break;
            case 3:
              camera(0, 1.55, -3.5);
              main.triggerEvent('azaleajs:walk');
              break;
            case 4:
              main.teleport(pos(0, 0, 0), { rotation: { x: 0, y: 180 } });
              main.triggerEvent('azaleajs:grow');
              camera(0, 1.8, -3.2, 1.8);
              break;
            case 5:
              main.triggerEvent('azaleajs:sweep');
              camera(-1.6, 1.6, -2.5);
              break;
            case 6:
              main.teleport(pos(-1.4, 0, 0));
              spawn(1.4, 'idle');
              camera(0, 1.75, -3.7);
              break;
            case 7:
              clear();
              main = spawn(0, 'walk');
              camera(0, 1.65, -4.2);
              fill(0, 201, -1, 0, 205, -1, 'purple_concrete');
              break;
          }
        }
        if (i === 3 || i === 7) {
          const dx = -2.4 * Math.cos(k * Math.PI / 80);
          main.teleport(pos(dx, 0, 0), { rotation: { x: 0, y: k < 80 ? -90 : 90 } });
        }
        if (i === 4 && k === 120) main.triggerEvent('azaleajs:idle');
        if (i === 6 && k === 60) {
          probes[1].triggerEvent('azaleajs:raise');
          player.dimension.spawnParticle('azaleajs:orbit', pos(1.4, 1.6, -0.4));
        }
      }
      const end = scenes.length * duration;
      if (t === end) {
        clear();
        camera(0, 1.55, -3.5);
        slate('lime_concrete');
      }
      if (t === end + 20) slate('magenta_concrete');
      if (t === end + 40) {
        finish();
        return true;
      }
      return false;
    }
  };
}

system.runInterval(() => {
  for (const player of world.getAllPlayers()) {
    if (player.hasTag('az_lab_start')) {
      player.removeTag('az_lab_start');
      const previous = run.get(player.id);
      if (previous) previous.scene.finish();
      run.set(player.id, { scene: stage(player), t: -200 });
    }
    const entry = run.get(player.id);
    if (!entry) continue;
    try {
      if (entry.scene.tick(entry.t++)) run.delete(player.id);
    } catch (error) {
      console.error('[EntityLab] failed at ' + (entry.t - 1) + ' ' + error);
      run.delete(player.id);
      entry.scene.finish();
    }
  }
}, 1);
world.afterEvents.playerLeave.subscribe(event => run.delete(event.playerId));
