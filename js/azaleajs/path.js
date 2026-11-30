// The parts of Node's `path` bot scripts use (POSIX paths).

export const sep = '/';

export function join(...parts) {
  return normalize(parts.filter((part) => part !== '').join('/'));
}

export function normalize(path) {
  const absolute = path.startsWith('/');
  const out = [];
  for (const part of path.split('/')) {
    if (part === '' || part === '.') {
      continue;
    }
    if (part === '..') {
      if (out.length > 0 && out[out.length - 1] !== '..') {
        out.pop();
      } else if (!absolute) {
        out.push('..');
      }
      continue;
    }
    out.push(part);
  }
  return (absolute ? '/' : '') + out.join('/') || (absolute ? '/' : '.');
}

export function dirname(path) {
  const slash = path.replace(/\/+$/, '').lastIndexOf('/');
  if (slash < 0) {
    return '.';
  }
  return slash === 0 ? '/' : path.slice(0, slash);
}

export function basename(path, extension) {
  let base = path.replace(/\/+$/, '');
  base = base.slice(base.lastIndexOf('/') + 1);
  if (extension && base.endsWith(extension)) {
    base = base.slice(0, -extension.length);
  }
  return base;
}

export function extname(path) {
  const base = basename(path);
  const dot = base.lastIndexOf('.');
  return dot > 0 ? base.slice(dot) : '';
}

export function resolve(...parts) {
  let path = '';
  for (const part of parts) {
    if (part === '') {
      continue;
    }
    path = part.startsWith('/') || path === '' ? part : path + '/' + part;
  }
  return normalize(path.startsWith('/') ? path : globalThis.process.cwd() + '/' + path);
}

export function isAbsolute(path) {
  return path.startsWith('/');
}

export default { sep, join, normalize, dirname, basename, extname, resolve, isAbsolute };
