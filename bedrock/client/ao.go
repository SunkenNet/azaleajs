package main

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Smooth lighting darkens each face corner by the solid blocks touching it,
// blended across the face. Levels follow the usual voxel occlusion curve.
var occlusionLight = [4]float64{.5, .7, .85, 1}

func (s *session) solid(x, y, z int, colors []uint32) bool {
	if y < -64 || y >= 320 {
		return false
	}
	col := s.columns[protocol.ChunkPos{int32(x >> 4), int32(z >> 4)}]
	if col == nil {
		return false
	}
	sub := col[(y+64)>>4]
	return sub != nil && colors[sub[(x&15)<<8|(z&15)<<4|y&15]] != 0
}

func (s *session) occlusion(p, ray vec, axis int, colors []uint32) float64 {
	var front [3]int
	for i := range 3 {
		front[i] = int(math.Floor(float64(p[i])))
	}
	// The face sits on an integer plane; the open cell is on the ray's side.
	plane := int(math.Round(float64(p[axis])))
	if ray[axis] > 0 {
		front[axis] = plane - 1
	} else {
		front[axis] = plane
	}
	u, v := (axis+1)%3, (axis+2)%3
	fu, fv := float64(p[u])-float64(front[u]), float64(p[v])-float64(front[v])
	at := func(du, dv int) bool {
		c := front
		c[u] += du
		c[v] += dv
		return s.solid(c[0], c[1], c[2], colors)
	}
	corner := func(du, dv int) float64 {
		a, b := at(du, 0), at(0, dv)
		if a && b {
			return occlusionLight[0]
		}
		n := 0
		for _, solid := range []bool{a, b, at(du, dv)} {
			if solid {
				n++
			}
		}
		return occlusionLight[3-n]
	}
	c00, c10, c01, c11 := corner(-1, -1), corner(1, -1), corner(-1, 1), corner(1, 1)
	return (c00*(1-fu)+c10*fu)*(1-fv) + (c01*(1-fu)+c11*fu)*fv
}
