package mesh

import "azaleajs/internal/core"

// Data is y-major, then z, then x around (CX, CZ); 0 is hidden. MinY is already divided by 16.
type VisibilitySnapshot struct {
	Radius, Height int32
	Data           []float32
	CX, CZ, MinY   int32
}

func (v *VisibilitySnapshot) Index(dx, dy, dz int32) (int, bool) {
	if dx < -v.Radius || dx > v.Radius || dz < -v.Radius || dz > v.Radius || dy < 0 || dy >= v.Height {
		return 0, false
	}
	side := int(v.Radius*2 + 1)
	return int(dy)*side*side + int(dz+v.Radius)*side + int(dx+v.Radius), true
}

func (v *VisibilitySnapshot) Depth(dx, dy, dz int32) (float32, bool) {
	i, ok := v.Index(dx, dy, dz)
	if !ok || i >= len(v.Data) {
		return 0, false
	}
	return v.Data[i], true
}

func (v *VisibilitySnapshot) IsVisible(dx, dy, dz int32) bool {
	depth, ok := v.Depth(dx, dy, dz)
	return ok && depth != 0
}

// SectionIsVisible divides MinY by 16 a second time, as Rust's section_is_visible does; SectionDepth does not.
func (v *VisibilitySnapshot) SectionIsVisible(spos core.ChunkSectionPos) bool {
	return v.IsVisible(spos.X-v.CX, spos.Y-v.MinY/16, spos.Z-v.CZ)
}

func (v *VisibilitySnapshot) SectionDepth(spos core.ChunkSectionPos) (float32, bool) {
	return v.Depth(spos.X-v.CX, spos.Y-v.MinY, spos.Z-v.CZ)
}

// AABBVisible is whether a box may be inside the view frustum of the column-major viewProj. Corners behind the
// camera are ignored, so a box entirely behind it is not visible.
func AABBVisible(viewProj [16]float32, minCorner, maxCorner [3]float32) bool {
	var clip [8][4]float32
	for i := range 8 {
		p := minCorner
		if i&1 != 0 {
			p[0] = maxCorner[0]
		}
		if i&2 != 0 {
			p[1] = maxCorner[1]
		}
		if i&4 != 0 {
			p[2] = maxCorner[2]
		}
		for row := range 4 {
			v := float32(viewProj[row] * p[0])
			v += float32(viewProj[4+row] * p[1])
			v += float32(viewProj[8+row] * p[2])
			v += viewProj[12+row]
			clip[i][row] = v
		}
	}
	for plane := range 6 {
		allOutside := true
		for _, c := range clip {
			x, y, z, w := c[0], c[1], c[2], c[3]
			if w <= 0 {
				continue
			}
			var inside bool
			switch plane {
			case 0:
				inside = x >= -w
			case 1:
				inside = x <= w
			case 2:
				inside = y >= -w
			case 3:
				inside = y <= w
			case 4:
				inside = z <= w
			case 5:
				inside = z >= 0
			}
			if inside {
				allOutside = false
				break
			}
		}
		if allOutside {
			return false
		}
	}
	return true
}
