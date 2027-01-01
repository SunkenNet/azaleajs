package bedrock

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Mobs cast a soft round shadow on the ground beneath them, half as wide as
// their collision box, as the game draws them.
const shadowOpacity = .5

func (s *session) drawShadows(f *frame, ids []uint64) {
	cam := &f.cam
	type caster struct {
		x, z, ground, radius float32
	}
	var casters []caster
	for _, id := range ids {
		a := s.actors[id]
		if a.Width <= 0 || a.landed || a.flag(protocol.EntityDataFlagInvisible) || a.Kind == "minecraft:painting" {
			continue
		}
		at := s.feetOf(a)
		casters = append(casters, caster{at[0], at[2], at[1], a.Width / 2})
	}
	if s.freeCamera != nil && !s.hideBody {
		casters = append(casters, caster{s.pos[0], s.pos[2], s.pos[1] - eyeHeight, playerHalfWidth})
	}
	if len(casters) == 0 {
		return
	}
	rows(f.h, func(y int) {
		for x := range f.w {
			i := y*f.w + x
			t := f.depth[i]
			if t <= 0 || t >= viewDistance {
				continue
			}
			p := cam.eye.Add(cam.ray(float32(x), float32(y)).Mul(t))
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
					f.im.Pix[4*i+k] = byte(float32(f.im.Pix[4*i+k]) * (1 - dark))
				}
			}
		}
	})
}
