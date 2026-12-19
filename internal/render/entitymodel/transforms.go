package entitymodel

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

type modelTransforms []Transform

func newModelTransforms(model *Model) modelTransforms {
	return slices.Clone(model.DefaultTransforms)
}

func (t modelTransforms) appendMatrices(dst []mgl32.Mat4, model *Model, world mgl32.Mat4) []mgl32.Mat4 {
	start := len(dst)
	for range t {
		dst = append(dst, mgl32.Ident4())
	}
	t.fill(dst[start:], world, model.Root)
	return dst
}

func (t modelTransforms) fill(out []mgl32.Mat4, parent mgl32.Mat4, part *Part) {
	transform := parent.Mul4(t[part.ID].Mat4())
	out[part.ID] = transform
	for _, child := range part.Children {
		t.fill(out, transform, child)
	}
}
