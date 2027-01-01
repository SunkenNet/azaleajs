package bedrock

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
)

// Rods and lanterns are made of boxes whose sides have their own places in the
// texture, most of which is empty.

// A slimBox is a box in pixels. side is where the texture has its four sides, and
// end where it has the upper and the lower one.
type slimBox struct {
	lo, hi    [3]float64
	side, end [2]float64
}

var slimBlocks = []struct {
	name  string
	boxes []slimBox
}{
	{"lightning_rod", []slimBox{{[3]float64{6, 12, 6}, [3]float64{10, 16, 10}, [2]float64{0, 0}, [2]float64{0, 0}},
		{[3]float64{7, 0, 7}, [3]float64{9, 12, 9}, [2]float64{0, 4}, [2]float64{0, 4}}}},
	{"end_rod", []slimBox{{[3]float64{7, 1, 7}, [3]float64{9, 16, 9}, [2]float64{0, 0}, [2]float64{0, 0}},
		{[3]float64{6, 0, 6}, [3]float64{10, 1, 10}, [2]float64{2, 6}, [2]float64{2, 2}}}},
	{"lantern", []slimBox{{[3]float64{5, 0, 5}, [3]float64{11, 7, 11}, [2]float64{0, 2}, [2]float64{0, 9}},
		{[3]float64{6, 7, 6}, [3]float64{10, 9, 10}, [2]float64{1, 0}, [2]float64{1, 10}}}},
}

// slimQuads are the sides of such a block, or nil for another one.
func slimQuads(name string, props map[string]any, faces [6]facePaint) []drawQuad {
	for _, slim := range slimBlocks {
		if !strings.HasSuffix(name, slim.name) || faces[sideNorth].tex == nil {
			continue
		}
		turn := mgl64.Ident4()
		if nbtBool(props["hanging"], false) {
			turn = mgl64.Translate3D(0, 1./16, 0)
		}
		// They point away from the block that they stand on.
		switch facing := nbtInt(props["facing_direction"], sideUp); facing {
		case 0:
			turn = mgl64.HomogRotate3DX(math.Pi)
		case 2:
			turn = mgl64.HomogRotate3DX(-math.Pi / 2)
		case 3:
			turn = mgl64.HomogRotate3DX(math.Pi / 2)
		case 4:
			turn = mgl64.HomogRotate3DZ(math.Pi / 2)
		case 5:
			turn = mgl64.HomogRotate3DZ(-math.Pi / 2)
		}
		var out []drawQuad
		for _, b := range slim.boxes {
			size := [3]float64{b.hi[0] - b.lo[0], b.hi[1] - b.lo[1], b.hi[2] - b.lo[2]}
			for side := range 6 {
				c := sideCorners(side)
				for k := range c {
					for axis := range 3 {
						c[k][axis] = (b.lo[axis] + c[k][axis]*size[axis]) / 16
					}
				}
				at, w, h := b.side, size[0], size[1]
				if side == sideUp || side == sideDown {
					at, h = b.end, size[2]
				}
				// The texture of an animated block has its frames below each other.
				u0, v0, u1, v1 := float32(at[0]/16), float32(at[1]/16), float32((at[0]+w)/16), float32((at[1]+h)/16)
				f := faces[side]
				if f.mode == paintOpaque {
					f.mode = paintCutout
				}
				out = append(out, transformQuad(c, turn, [4][2]float32{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}, f, false))
			}
		}
		return out
	}
	return nil
}
