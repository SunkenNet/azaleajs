package core

import (
	"fmt"
	"iter"
)

// CursorIterationType says how many of a cuboid's outer planes a position
// lies on.
type CursorIterationType uint8

const (
	CursorInside CursorIterationType = iota
	CursorFace
	CursorEdge
	CursorCorner
)

type CursorIteration struct {
	Pos  BlockPos
	Type CursorIterationType
}

// Cursor3D walks every position of the cuboid from origin to end, both
// included, x fastest, then y, then z, as vanilla's Cursor3D.
func Cursor3D(origin, end BlockPos) iter.Seq[CursorIteration] {
	width, height, depth := int(end.X-origin.X)+1, int(end.Y-origin.Y)+1, int(end.Z-origin.Z)+1
	if width < 0 || height < 0 || depth < 0 {
		panic(fmt.Sprintf("Impossible cuboid, origin: %v, end: %v", origin, end))
	}
	return func(yield func(CursorIteration) bool) {
		for i := range width * height * depth {
			x, rest := i%width, i/width
			y, z := rest%height, rest/height
			kind := CursorInside
			if x == 0 || x == width-1 {
				kind++
			}
			if y == 0 || y == height-1 {
				kind++
			}
			if z == 0 || z == depth-1 {
				kind++
			}
			pos := BlockPos{origin.X + int32(x), origin.Y + int32(y), origin.Z + int32(z)}
			if !yield(CursorIteration{Pos: pos, Type: kind}) {
				return
			}
		}
	}
}
