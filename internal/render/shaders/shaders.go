// Package shaders holds the renderer's SPIR-V, compiled from the GLSL beside it by `go generate` with a pinned
// glslang; the .spv files are committed, so building needs no shader compiler.
package shaders

import _ "embed"

//go:generate go run gen.go

var (
	//go:embed terrain_vert.spv
	TerrainVert []byte
	//go:embed block_frag.spv
	BlockFrag []byte
	//go:embed water_frag.spv
	WaterFrag []byte
	//go:embed entity_vert.spv
	EntityVert []byte
	//go:embed entity_frag.spv
	EntityFrag []byte
	//go:embed ui_vert.spv
	UIVert []byte
	//go:embed ui_frag.spv
	UIFrag []byte
	//go:embed hiz_copy_comp.spv
	HiZCopy []byte
	//go:embed hiz_reduce_comp.spv
	HiZReduce []byte
	//go:embed visibility_comp.spv
	Visibility []byte
	//go:embed aabb_vert.spv
	AABBVert []byte
	//go:embed aabb_frag.spv
	AABBFrag []byte
)
