// Package mesh is the CPU side of the world renderer, ported from the Rust crate azaleajs-render: the block atlas
// (MaxRects packing) and its texture animations, biome tints, the 18x18x18 local copy of a chunk section and its
// neighbours, the block and water mesher, and the worker pool that meshes dirty sections in the order the GPU
// visibility pass ranks them.
package mesh
