package bedrock

import (
	"encoding/base64"
	"encoding/json"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// The first-person empty right hand, which the game draws over the world with
// its own fixed field of view. The right arm of the humanoid geometry takes the
// vanilla first_person.empty_hand pose, seen from the eye of a player model
// rendered at scale 0.9375, and wears the skin the client logged in with.
const handFOV = 70

const handEye = 1.62 / .9375 * 16

// The pose of the right arm, in the space of a file mirrored on X.
var (
	handTurn = flipAngles([3]float64{95, -45, 115})
	handMove = mgl64.Vec3{-13.5, -10, 12}
)

// plainLogin gives the player a skin to log in with. The dialer's own is black.
func plainLogin() login.ClientData {
	size := plainSkin.Rect.Size()
	return login.ClientData{SkinData: base64.StdEncoding.EncodeToString(plainSkin.Pix), SkinImageWidth: size.X, SkinImageHeight: size.Y}
}

// loginSkin is the skin that the player logged in with.
func loginSkin(data login.ClientData) *image.NRGBA {
	raw, err := base64.StdEncoding.DecodeString(data.SkinData)
	w, h := data.SkinImageWidth, data.SkinImageHeight
	if err != nil || w < 64 || h < 32 || w > 512 || h > 512 || len(raw) != w*h*4 {
		return plainSkin
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(im.Pix, raw)
	return im
}

func handModel(skin *image.NRGBA) posedModel {
	arm, _ := buildCube(rawCube{Origin: [3]float64{-8, 12, -2}, Size: [3]float64{4, 12, 4}, UV: json.RawMessage("[40, 16]")}, false, 0)
	pivot := flipPoint([3]float64{-5, 22, 0})
	bone := mgl64.Translate3D(handMove[0], handMove[1], handMove[2]).Mul4(around(pivot, rotation(handTurn)))
	scale := float32(skin.Rect.Dx()) / 64
	out := posedModel{textures: []*image.NRGBA{skin}}
	// The camera looks along the model's +Z with the model's -X to its right.
	toCamera := func(p mgl64.Vec3) vec {
		q := bone.Mul4x1(p.Vec4(1))
		return vec{float32(-q[0] / 16), float32((q[1] - handEye) / 16), float32(q[2] / 16)}
	}
	center := toCamera(arm.from.Add(arm.to).Mul(.5))
	for face, f := range arm.faces {
		var q quad
		for k, p := range faceCorners(face, arm.from, arm.to) {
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

var defaultHand = handModel(plainSkin)

// drawFirstPerson draws the empty hand, or what the player holds, over the world.
func (s *session) drawFirstPerson(f *frame, light *lighting, params tuning) {
	hand := s.hand
	if hand == nil {
		hand = &defaultHand
	}
	cam := camera{forward: vec{0, 0, 1}, right: vec{1, 0, 0}, up: vec{0, 1, 0},
		focal: float32(float64(f.h) / 2 / math.Tan(handFOV*math.Pi/360)), width: float32(f.w), height: float32(f.h)}
	over := &frame{im: f.im, depth: make([]float32, f.w*f.h), mask: make([]uint32, f.w*f.h), cam: cam, w: f.w, h: f.h, heads: f.heads}
	for i := range over.depth {
		over.depth[i] = math.MaxFloat32
	}
	level := light.near(f.cam.eye)
	held := s.heldModels()
	if s.worn(s.self(), slotMainHand).Count == 0 && !s.self().flag(protocol.EntityDataFlagInvisible) {
		m := *hand
		m.quads = append([]quad(nil), hand.quads...)
		for i := range m.quads {
			m.quads[i].shade *= float32(level)
		}
		over.model(1, m)
	}
	for _, m := range held {
		over.model(1, blockLit(m, params, level))
	}
	over.composite()
	for i, c := range over.mask {
		if c != 0 {
			f.mask[i] = 0
		}
	}
}

// heldModels are the items in both hands as the player itself sees them: the
// body stands around the eyes, which look along the model's +Z.
func (s *session) heldModels() []posedModel {
	own := s.self()
	any := false
	for _, w := range own.items {
		any = any || w != nil
	}
	if !any || s.assets == nil {
		return nil
	}
	world := mgl64.Scale3D(-1./16, 1./16, 1./16).Mul4(mgl64.Translate3D(0, -handEye, 0))
	// Attachables hang on the arm in the pose that the empty hand has too.
	pose := identityPose(humanoid)
	arm := &pose[humanoid.index["rightarm"]]
	arm.rotation, arm.position = handTurn, handMove
	h := holderOf(humanoid, pose)
	var out []posedModel
	for _, m := range s.wornModels(own, world, h, true) {
		if len(m.quads) > 0 {
			out = append(out, m)
		}
	}
	return out
}
