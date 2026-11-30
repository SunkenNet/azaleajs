// Chat components (azalea's FormattedText) as plain text.
//   import { FormattedText, textOf } from 'azaleajs:text';

function textOf(component) {
  if (component === null || component === undefined) {
    return '';
  }
  if (typeof component === 'string') {
    return component;
  }
  if (Array.isArray(component)) {
    return component.map(textOf).join('');
  }
  if (typeof component !== 'object') {
    return String(component);
  }
  if (component.type === 'compound' || component.type === 'string' || component.type === 'list') {
    return textOf(simplify(component));
  }
  let out = '';
  if (typeof component.text === 'string' || typeof component.text === 'number') {
    out += String(component.text);
  } else if (component[''] !== undefined) {
    out += String(component['']);
  } else if (component.translate !== undefined) {
    const parts = (component.with || []).map(textOf);
    if (component.fallback !== undefined) {
      out += component.fallback;
    } else if (parts.length > 0) {
      out += component.translate + '[' + parts.join(', ') + ']';
    } else {
      out += component.translate;
    }
  } else if (component.keybind !== undefined) {
    out += component.keybind;
  } else if (component.score !== undefined) {
    out += component.score.value ?? '';
  } else if (component.selector !== undefined) {
    out += component.selector;
  }
  if (Array.isArray(component.extra)) {
    out += component.extra.map(textOf).join('');
  }
  return out;
}

// NBT {type, value} trees to plain values.
export function simplify(tag) {
  if (tag === null || typeof tag !== 'object' || !('type' in tag) || !('value' in tag)) {
    return tag;
  }
  if (tag.type === 'compound') {
    const out = {};
    for (const [key, value] of Object.entries(tag.value)) {
      out[key] = simplify(value);
    }
    return out;
  }
  if (tag.type === 'list') {
    return (tag.value.value || []).map((value) => simplify({ type: tag.value.type, value }));
  }
  return tag.value;
}

// A chat component as the server sent it (JSON), azalea's FormattedText: `toString()` is its plain text.
export class FormattedText {
  constructor(json) {
    if (typeof json === 'string') {
      try {
        const parsed = JSON.parse(json);
        json = typeof parsed === 'object' ? parsed : { text: String(parsed) };
      } catch {
        json = { text: json };
      }
    }
    this.json = json ?? { text: '' };
  }

  toString() {
    return textOf(this.json);
  }
}

export { textOf };
