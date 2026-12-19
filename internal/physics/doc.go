// Package physics is a port of azalea-physics (azalea, MIT licensed) for
// protocol 777: voxel shapes, block collisions, ray casts, fluid pushing and
// the movement systems of azalea's client, run in azalea's schedule order.
//
// The port keeps azalea's behavior where it differs from vanilla, so that a
// bot moves exactly as an azalea bot would: there is no block speed factor,
// gravity ignores slow falling and levitation, there is no world border,
// cobwebs do not slow movement, and steps up are limited to 0.6 blocks
// whatever the step height attribute says.
package physics
