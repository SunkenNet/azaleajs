// The `vec3` package's API.

export class Vec3 {
  constructor(x, y, z) {
    if (Array.isArray(x)) {
      [x, y, z] = x;
    } else if (x !== null && typeof x === 'object') {
      ({ x, y, z } = x);
    }
    this.x = Number(x) || 0;
    this.y = Number(y) || 0;
    this.z = Number(z) || 0;
  }

  isZero() {
    return this.x === 0 && this.y === 0 && this.z === 0;
  }

  at(index) {
    return this.toArray()[index];
  }

  xz() {
    return [this.x, this.z];
  }

  xy() {
    return [this.x, this.y];
  }

  yz() {
    return [this.y, this.z];
  }

  xzy() {
    return new Vec3(this.x, this.z, this.y);
  }

  set(x, y, z) {
    this.x = x;
    this.y = y;
    this.z = z;
    return this;
  }

  update(other) {
    this.x = other.x;
    this.y = other.y;
    this.z = other.z;
    return this;
  }

  rounded() {
    return new Vec3(Math.round(this.x), Math.round(this.y), Math.round(this.z));
  }

  round() {
    this.x = Math.round(this.x);
    this.y = Math.round(this.y);
    this.z = Math.round(this.z);
    return this;
  }

  floored() {
    return new Vec3(Math.floor(this.x), Math.floor(this.y), Math.floor(this.z));
  }

  floor() {
    this.x = Math.floor(this.x);
    this.y = Math.floor(this.y);
    this.z = Math.floor(this.z);
    return this;
  }

  offset(dx, dy, dz) {
    return new Vec3(this.x + dx, this.y + dy, this.z + dz);
  }

  translate(dx, dy, dz) {
    this.x += dx;
    this.y += dy;
    this.z += dz;
    return this;
  }

  add(other) {
    this.x += other.x;
    this.y += other.y;
    this.z += other.z;
    return this;
  }

  subtract(other) {
    this.x -= other.x;
    this.y -= other.y;
    this.z -= other.z;
    return this;
  }

  multiply(other) {
    this.x *= other.x;
    this.y *= other.y;
    this.z *= other.z;
    return this;
  }

  divide(other) {
    this.x /= other.x;
    this.y /= other.y;
    this.z /= other.z;
    return this;
  }

  plus(other) {
    return this.offset(other.x, other.y, other.z);
  }

  minus(other) {
    return this.offset(-other.x, -other.y, -other.z);
  }

  scaled(scalar) {
    return new Vec3(this.x * scalar, this.y * scalar, this.z * scalar);
  }

  abs() {
    return new Vec3(Math.abs(this.x), Math.abs(this.y), Math.abs(this.z));
  }

  volume() {
    return this.x * this.y * this.z;
  }

  modulus(other) {
    const mod = (a, b) => ((a % b) + b) % b;
    return new Vec3(mod(this.x, other.x), mod(this.y, other.y), mod(this.z, other.z));
  }

  distanceTo(other) {
    return Math.sqrt(this.distanceSquared(other));
  }

  distanceSquared(other) {
    const dx = other.x - this.x;
    const dy = other.y - this.y;
    const dz = other.z - this.z;
    return dx * dx + dy * dy + dz * dz;
  }

  xyDistanceTo(other) {
    return Math.hypot(other.x - this.x, other.y - this.y);
  }

  xzDistanceTo(other) {
    return Math.hypot(other.x - this.x, other.z - this.z);
  }

  yzDistanceTo(other) {
    return Math.hypot(other.y - this.y, other.z - this.z);
  }

  innerProduct(other) {
    return this.x * other.x + this.y * other.y + this.z * other.z;
  }

  dot(other) {
    return this.innerProduct(other);
  }

  manhattanDistanceTo(other) {
    return Math.abs(other.x - this.x) + Math.abs(other.y - this.y) + Math.abs(other.z - this.z);
  }

  cross(other) {
    return new Vec3(
      this.y * other.z - this.z * other.y,
      this.z * other.x - this.x * other.z,
      this.x * other.y - this.y * other.x,
    );
  }

  norm() {
    return Math.sqrt(this.x * this.x + this.y * this.y + this.z * this.z);
  }

  normalize() {
    const norm = this.norm();
    if (norm !== 0) {
      this.x /= norm;
      this.y /= norm;
      this.z /= norm;
    }
    return this;
  }

  unit() {
    return this.clone().normalize();
  }

  scale(scalar) {
    this.x *= scalar;
    this.y *= scalar;
    this.z *= scalar;
    return this;
  }

  equals(other, error = 0) {
    return Math.abs(this.x - other.x) <= error && Math.abs(this.y - other.y) <= error && Math.abs(this.z - other.z) <= error;
  }

  min(other) {
    return new Vec3(Math.min(this.x, other.x), Math.min(this.y, other.y), Math.min(this.z, other.z));
  }

  max(other) {
    return new Vec3(Math.max(this.x, other.x), Math.max(this.y, other.y), Math.max(this.z, other.z));
  }

  clone() {
    return new Vec3(this.x, this.y, this.z);
  }

  toArray() {
    return [this.x, this.y, this.z];
  }

  toString() {
    return '(' + this.x + ', ' + this.y + ', ' + this.z + ')';
  }
}

export function v(x, y, z) {
  if (x === undefined) {
    return new Vec3(0, 0, 0);
  }
  if (typeof x === 'string') {
    const match = x.match(/\(?\s*(-?[\d.]+)\s*,\s*(-?[\d.]+)\s*,\s*(-?[\d.]+)\s*\)?/);
    if (!match) {
      throw new Error('vec3: cannot parse ' + x);
    }
    return new Vec3(Number(match[1]), Number(match[2]), Number(match[3]));
  }
  return new Vec3(x, y, z);
}

v.Vec3 = Vec3;
export default v;
