// Tagged NBT values ({ type, value }) for code that needs the exact NBT type (dialogs). The engine hands NBT over as
// plain JSON; `toTagged` gives it tags back (whole numbers as ints, others as floats, booleans as bytes), and `toWire`
// turns tagged values into the typed JSON the engine writes as NBT ({ "$nbt": "float", "value": 1 }).

import { simplify } from 'azaleajs:text';

export { simplify };

export const byte = (value) => ({ type: 'byte', value });
export const short = (value) => ({ type: 'short', value });
export const int = (value) => ({ type: 'int', value });
export const long = (value) => ({ type: 'long', value });
export const float = (value) => ({ type: 'float', value });
export const double = (value) => ({ type: 'double', value });
export const string = (value) => ({ type: 'string', value: String(value) });
export const comp = (value) => ({ type: 'compound', value });
export const list = (inner) => ({ type: 'list', value: inner });

export function toTagged(value) {
  if (Array.isArray(value)) {
    const items = value.map(toTagged);
    const type = items.length > 0 ? items[0].type : 'end';
    return { type: 'list', value: { type, value: items.map((item) => item.value) } };
  }
  if (value !== null && typeof value === 'object') {
    const out = {};
    for (const [key, item] of Object.entries(value)) {
      out[key] = toTagged(item);
    }
    return { type: 'compound', value: out };
  }
  if (typeof value === 'boolean') {
    return byte(value ? 1 : 0);
  }
  if (typeof value === 'number') {
    return Number.isInteger(value) ? int(value) : float(value);
  }
  return string(value ?? '');
}

export function toWire(tag) {
  if (tag === null || tag === undefined) {
    return null;
  }
  if (tag.type === 'compound') {
    const out = {};
    for (const [key, item] of Object.entries(tag.value)) {
      out[key] = toWire(item);
    }
    return out;
  }
  if (tag.type === 'list') {
    return tag.value.value.map((item) => toWire({ type: tag.value.type, value: item }));
  }
  return { $nbt: tag.type, value: tag.value };
}

export default { simplify, byte, short, int, long, float, double, string, comp, list, toTagged, toWire };
