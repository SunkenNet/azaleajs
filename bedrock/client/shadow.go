package main

import (
	"image"
	"math"
)

// Mobs cast a soft round shadow on the ground beneath them, half as wide as
// their collision box, as the game draws them.
const shadowOpacity = .5

func (s *session) drawShadows(im *image.RGBA, depth []float32, cam camera, ids []uint64) {
	type caster struct {
		x, z, ground, radius float32
	}
	var casters []caster
	for _, id := range ids {
		a := s.actors[id]
		if a.Width <= 0 {
			continue
		}
		casters = append(casters, caster{a.Position[0], a.Position[2], a.Position[1], a.Width / 2})
	}
	if s.freeCamera != nil && !s.hideBody {
		casters = append(casters, caster{s.pos[0], s.pos[2], s.pos[1] - playerEyeHeight, playerHalfWidth})
	}
	if len(casters) == 0 {
		return
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	for y := range h {
		base := cam.forward.Add(cam.up.Mul((float32(h-1)/2 - float32(y)) / cam.focal))
		for x := range w {
			i := y*w + x
			t := depth[i]
			if t <= 0 || t >= 64 {
				continue
			}
			p := cam.eye.Add(base.Add(cam.right.Mul((float32(x) - float32(w-1)/2) / cam.focal)).Mul(t))
			dark := float32(0)
			for _, c := range casters {
				// Only flat ground at or just below the feet receives the shadow.
				if d := c.ground - p[1]; d < -.01 || d > .5 {
					continue
				}
				dx, dz := (p[0]-c.x)/c.radius, (p[2]-c.z)/c.radius
				if r := dx*dx + dz*dz; r < 1 {
					fade := 1 - (c.ground-p[1])*2
					dark = max(dark, shadowOpacity*fade*(1-float32(math.Sqrt(float64(r)))))
				}
			}
			if dark > 0 {
				for k := range 3 {
					im.Pix[4*i+k] = byte(float32(im.Pix[4*i+k]) * (1 - dark))
				}
			}
		}
	}
}
