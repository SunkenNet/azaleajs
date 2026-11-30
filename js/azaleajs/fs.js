// The parts of Node's `fs` bot scripts use, synchronous, on the real file system.

import { native } from 'azaleajs:runtime';

export function readFileSync(path, encoding) {
  const text = native.readFile(String(path));
  if (text === null) {
    const error = new Error("ENOENT: no such file or directory, open '" + path + "'");
    error.code = 'ENOENT';
    throw error;
  }
  return text;
}

export function writeFileSync(path, text) {
  native.writeFile(String(path), String(text));
}

export function appendFileSync(path, text) {
  const before = native.readFile(String(path)) ?? '';
  native.writeFile(String(path), before + String(text));
}

export function existsSync(path) {
  if (native.readFile(String(path)) !== null) {
    return true;
  }
  return JSON.parse(native.listDir(String(path))).length > 0 || isDirectory(path);
}

function isDirectory(path) {
  const parent = String(path).replace(/\/+$/, '');
  const slash = parent.lastIndexOf('/');
  const name = parent.slice(slash + 1);
  const entries = JSON.parse(native.listDir(slash > 0 ? parent.slice(0, slash) : '/'));
  return entries.some((entry) => entry.name === name && entry.dir);
}

export function readdirSync(path, options) {
  const entries = JSON.parse(native.listDir(String(path)));
  if (options && options.withFileTypes) {
    return entries.map((entry) => ({ name: entry.name, isDirectory: () => entry.dir, isFile: () => !entry.dir }));
  }
  return entries.map((entry) => entry.name);
}

export function statSync(path) {
  const directory = isDirectory(path);
  return { isDirectory: () => directory, isFile: () => !directory };
}

export function mkdirSync() {
  // writeFileSync makes missing folders itself.
}

export default { readFileSync, writeFileSync, appendFileSync, existsSync, readdirSync, statSync, mkdirSync };
