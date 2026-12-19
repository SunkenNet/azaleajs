// Package pathfinder is a port of azalea's pathfinder (azalea at protocol
// 777 with azaleajs's patches 0005, 0006, 0007, 0009 and 0012; MIT): an A*
// search over a cached, bit-packed view of the world, the moves it expands
// with their costs, the goals it searches for, and the executor that makes a
// bot follow the path it finds.
//
// The search is bit-exact with azalea's: the same f32 costs and heuristics,
// the same heap order and tie-breaking (a radix heap with a binary heap
// fallback), the same node limits and partial-path rules, so the same world,
// start and goal give the same path, cost and node count. Floating-point
// products that feed a sum are converted explicitly so that Go cannot fuse
// them into one rounding on FMA platforms, as Rust never does.
//
// The executor runs against the Bot interface, which a client implements; a
// client owns one Pathfinder per bot and calls Update once per frame and Tick
// once per game tick. SetSimulationExecution switches to azalea's simulation
// executor, which simulates the bot's movement to skip ahead along the path.
package pathfinder
