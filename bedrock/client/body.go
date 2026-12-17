package main

import (
	"image"
)

// The local player's own body. The game draws it once a camera instruction
// detaches the view, so free-camera shots can show the player standing in the
// scene.
const humanoidGeometry = `{"format_version": "1.12.0", "minecraft:geometry": [{
	"description": {"identifier": "geometry.humanoid.custom", "texture_width": 64, "texture_height": 32},
	"bones": [
		{"name": "root", "pivot": [0, 0, 0]},
		{"name": "body", "parent": "root", "pivot": [0, 24, 0], "cubes": [{"origin": [-4, 12, -2], "size": [8, 12, 4], "uv": [16, 16]}]},
		{"name": "head", "parent": "body", "pivot": [0, 24, 0], "cubes": [{"origin": [-4, 24, -4], "size": [8, 8, 8], "uv": [0, 0]}]},
		{"name": "rightArm", "parent": "body", "pivot": [-5, 22, 0], "cubes": [{"origin": [-8, 12, -2], "size": [4, 12, 4], "uv": [40, 16]}]},
		{"name": "leftArm", "parent": "body", "pivot": [5, 22, 0], "mirror": true, "cubes": [{"origin": [4, 12, -2], "size": [4, 12, 4], "uv": [40, 16]}]},
		{"name": "rightLeg", "parent": "root", "pivot": [-1.9, 12, 0], "cubes": [{"origin": [-3.9, 0, -2], "size": [4, 12, 4], "uv": [0, 16]}]},
		{"name": "leftLeg", "parent": "root", "pivot": [1.9, 12, 0], "mirror": true, "cubes": [{"origin": [-0.1, 0, -2], "size": [4, 12, 4], "uv": [0, 16]}]}
	]
}]}`

const (
	playerEyeHeight = 1.62
	playerScale     = .9375
	playerHalfWidth = .3
	playerHeight    = 1.8
)

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

var humanoid = func() *geometry {
	a := &assets{geometries: map[string]*geometry{}}
	if err := a.parseGeometry([]byte(humanoidGeometry)); err != nil {
		panic(err)
	}
	return a.geometries["geometry.humanoid.custom"]
}()

func bodyModel(eye vec, yaw float32, skin *image.NRGBA) posedModel {
	if skin == nil {
		skin = defaultSkin
	}
	g := *humanoid
	// UVs address a 64-wide skin; taller skins keep the same layout on top.
	g.texH = 64 * float64(skin.Rect.Dy()) / float64(skin.Rect.Dx())
	feet := eye.Sub(vec{0, playerEyeHeight, 0})
	m := g.pose(entityMatrix(feet, float64(yaw), playerScale), identityPose(&g), 0, skin, nil, .4)
	m.textures = []*image.NRGBA{skin}
	return m
}

func (s *session) drawBody(im *image.RGBA, depth []float32, mask []uint32, cam camera, params tuning) {
	if s.freeCamera == nil || s.hideBody {
		return
	}
	// A camera inside the player's own collision box would only see the
	// inside of the head and torso.
	rel := cam.eye.Sub(s.pos.Sub(vec{0, playerEyeHeight, 0}))
	if abs32(rel[0]) < playerHalfWidth && abs32(rel[2]) < playerHalfWidth && rel[1] >= 0 && rel[1] < playerHeight {
		return
	}
	body := bodyModel(s.pos, s.yaw, s.skin)
	// The body has no actor id, so it occludes actors without owning pixels.
	drawQuads(im, depth, mask, 0, cam, blockLit(body, params))
}
