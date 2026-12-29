// A block state at a position: azalea's BlockState (its id, its block's kind and properties) with what scripts ask
// of the block (hardness, whether it can be mined, its collision shape).
//   import { BlockState } from 'azaleajs:block'; BlockState.fromId(1).kind === 'stone'

import { native } from 'azaleajs:runtime';
import { Vec3 } from 'azaleajs:vec3';
import { registry } from 'azaleajs:registry';

const infoCache = new Map();
const AIR = new Set(['air', 'cave_air', 'void_air']);

function stateInfo(id) {
  let info = infoCache.get(id);
  if (info === undefined) {
    info = JSON.parse(native.stateInfo(id));
    if (info) {
      info.typed = typedProperties(info.properties);
    }
    infoCache.set(id, info);
  }
  return info;
}

function typed(value) {
  if (value === 'true' || value === 'false') {
    return value === 'true';
  }
  if (/^-?\d+$/.test(value)) {
    return Number(value);
  }
  return value;
}

function typedProperties(properties) {
  const out = {};
  for (const [key, value] of Object.entries(properties || {})) {
    out[key] = typed(value);
  }
  return out;
}

export class BlockState {
  constructor(info, position) {
    // The state id (azalea's BlockState) and the block's registry name (azalea's BlockKind).
    this.id = info.stateId;
    this.kind = info.name;
    this.position = position ? new Vec3(position.x, position.y, position.z) : new Vec3(0, 0, 0);
    this.properties = info.typed ? { ...info.typed } : typedProperties(info.properties);
    this.hardness = info.hardness;
    // Whether a survival player can mine it at all (bedrock and friends cannot be).
    this.diggable = info.diggable;
    // 'empty' when nothing collides with it (air, flowers, water), else 'block'.
    this.shape = info.boundingBox;
    this.fullCube = info.fullCube;
    this.liquid = info.liquid;
    this.requiresTool = info.needsTool;
  }

  static fromId(id) {
    const info = stateInfo(id);
    return info ? new BlockState(info, null) : null;
  }

  // From an op's block JSON (`blockAt`, `raycast`), which carries its position.
  static fromJson(info, position) {
    return info ? new BlockState(info, info.position ?? position) : null;
  }

  // mineflayer's names for the same: the registry name, and the numeric block id (prismarine-block's `type`).
  get name() {
    return this.kind;
  }

  get type() {
    return registry().block(this.kind)?.id ?? null;
  }

  isAir() {
    return AIR.has(this.kind);
  }

  toString() {
    return 'BlockState(' + this.kind + ' at ' + this.position.toString() + ')';
  }
}

export default BlockState;
