package main

import (
	"encoding/base64"
	"encoding/json"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// The first-person empty right hand, which the game draws over the world with
// its own fixed field of view. The right arm of the humanoid geometry takes the
// vanilla first_person.empty_hand pose, seen from the eye of a player model
// rendered at scale 0.9375, and wears the skin the client logged in with.
const handFOV = 70

const handEye = 1.62 / .9375 * 16

// The dialer logs in with an opaque black 64x32 skin unless given one, so a
// replay without login data draws the same arm.
var defaultSkin = func() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for i := 3; i < len(im.Pix); i += 4 {
		im.Pix[i] = 255
	}
	return im
}()

func loginSkin(data login.ClientData) *image.NRGBA {
	raw, err := base64.StdEncoding.DecodeString(data.SkinData)
	w, h := data.SkinImageWidth, data.SkinImageHeight
	if err != nil || w < 64 || h < 32 || w > 512 || h > 512 || len(raw) != w*h*4 {
		return defaultSkin
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(im.Pix, raw)
	return im
}

func handModel(skin *image.NRGBA) posedModel {
	arm, _ := buildCube(rawCube{Origin: [3]float64{-8, 12, -2}, Size: [3]float64{4, 12, 4}, UV: json.RawMessage("[40, 16]")}, false, 0)
	pivot := flipPoint([3]float64{-5, 22, 0})
	bone := mgl64.Translate3D(-13.5, -10, 12).Mul4(around(pivot, rotation(flipAngles([3]float64{95, -45, 115}))))
	scale := float32(skin.Rect.Dx()) / 64
	out := posedModel{textures: []*image.NRGBA{skin}}
	// The camera looks along the model's +Z with the model's -X to its right.
	toCamera := func(p mgl64.Vec3) vec {
		q := bone.Mul4x1(p.Vec4(1))
		return vec{float32(-q[0] / 16), float32((q[1] - handEye) / 16), float32(q[2] / 16)}
	}
	center := toCamera(arm.from.Add(arm.to).Mul(.5))
	for face, f := range arm.faces {
		corner, du, dv := faceFrame(face, arm.from, arm.to)
		pts := [4]mgl64.Vec3{corner, corner.Add(du), corner.Add(du).Add(dv), corner.Add(dv)}
		var q quad
		for k, p := range pts {
			q.corners[k] = toCamera(p)
		}
		u0, v0, u1, v1 := float32(f.u)*scale, float32(f.v)*scale, float32(f.u+f.w)*scale, float32(f.v+f.h)*scale
		q.uv = [4][2]float32{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}
		e1, e2 := q.corners[1].Sub(q.corners[0]), q.corners[3].Sub(q.corners[0])
		n := e2.Cross(e1)
		if n.Dot(q.corners[0].Add(q.corners[2]).Mul(.5).Sub(center)) < 0 {
			n = n.Mul(-1)
		}
		q.shade = shading(mgl64.Vec3{float64(n[0]), float64(n[1]), float64(-n[2])}.Normalize(), .6)
		q.cutout = true
		out.quads = append(out.quads, q)
	}
	return out
}

var defaultHand = handModel(defaultSkin)

func drawHand(im *image.RGBA, mask []uint32, hand *posedModel) {
	if hand == nil {
		hand = &defaultHand
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	cam := camera{forward: vec{0, 0, 1}, right: vec{1, 0, 0}, up: vec{0, 1, 0},
		focal: float32(float64(h) / 2 / math.Tan(handFOV*math.Pi/360)), width: float32(w), height: float32(h)}
	depth := make([]float32, w*h)
	for i := range depth {
		depth[i] = math.MaxFloat32
	}
	covered := make([]uint32, w*h)
	drawQuads(im, depth, covered, 1, cam, *hand)
	for i, c := range covered {
		if c != 0 {
			mask[i] = 0
		}
	}
}
