package entitymodel

import (
	"maps"
	"slices"
)

type Range struct{ Offset, Count uint32 }

type VertexBuffer struct {
	Vertices []Vertex
	Models   map[string]Range
	Box      Range
}

func BuildVertexBuffer(models map[string]*Model) VertexBuffer {
	buffer := VertexBuffer{Models: make(map[string]Range, len(models))}
	for _, name := range slices.Sorted(maps.Keys(models)) {
		start := len(buffer.Vertices)
		buffer.Vertices = append(buffer.Vertices, models[name].Vertices...)
		buffer.Models[name] = Range{Offset: uint32(start), Count: uint32(len(buffer.Vertices) - start)}
	}
	start := len(buffer.Vertices)
	buffer.Vertices = append(buffer.Vertices, boxVertices()...)
	buffer.Box = Range{Offset: uint32(start), Count: uint32(len(buffer.Vertices) - start)}
	return buffer
}

// A unit box from (-0.5, 0, -0.5) to (0.5, 1, 0.5) whose face i samples texel
// i of a 6x1 shaded texture: down, up, north, south, west, east.
func boxVertices() []Vertex {
	faces := [6][4][3]float32{
		{{-0.5, 0, -0.5}, {0.5, 0, -0.5}, {0.5, 0, 0.5}, {-0.5, 0, 0.5}},
		{{-0.5, 1, -0.5}, {-0.5, 1, 0.5}, {0.5, 1, 0.5}, {0.5, 1, -0.5}},
		{{-0.5, 0, -0.5}, {-0.5, 1, -0.5}, {0.5, 1, -0.5}, {0.5, 0, -0.5}},
		{{-0.5, 0, 0.5}, {0.5, 0, 0.5}, {0.5, 1, 0.5}, {-0.5, 1, 0.5}},
		{{-0.5, 0, -0.5}, {-0.5, 0, 0.5}, {-0.5, 1, 0.5}, {-0.5, 1, -0.5}},
		{{0.5, 0, -0.5}, {0.5, 1, -0.5}, {0.5, 1, 0.5}, {0.5, 0, 0.5}},
	}
	out := make([]Vertex, 0, 36)
	for i, quad := range faces {
		uv := [2]float32{(float32(i) + 0.5) / 6, 0.5}
		for _, corner := range [6]int{0, 1, 2, 0, 2, 3} {
			out = append(out, Vertex{Pos: quad[corner], UV: uv})
		}
	}
	return out
}
