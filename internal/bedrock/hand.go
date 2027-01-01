package bedrock

import (
	"encoding/base64"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// The first person: the own arm or what the hands hold, which the game draws
// over the world with its own fixed field of view, seen from the eye of a player
// model rendered at scale 0.9375.
const handFOV = 70

const handEye = 1.62 / .9375 * 16

// The pose of the right arm in the vanilla first_person.empty_hand, in the space
// of a file mirrored on X.
var (
	handTurn = flipAngles([3]float64{95, -45, 115})
	handMove = mgl64.Vec3{-13.5, -10, 12}
)

// beforeEyes brings a model to its own eyes, which look along +Z with +X to the
// right.
var beforeEyes = mgl64.Scale3D(-1./16, 1./16, 1./16).Mul4(mgl64.Translate3D(0, -handEye, 0))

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

// restingHands is how the vanilla animations pose the hands that do nothing.
func restingHands(g *geometry) []boneTransform {
	pose := identityPose(g)
	if i, ok := g.index["rightarm"]; ok {
		pose[i].rotation, pose[i].position = handTurn, handMove
	}
	// Items lie at the end of the arm, wherever a skin has the bone for them.
	for _, hand := range [][2]string{{"rightarm", "rightitem"}, {"leftarm", "leftitem"}} {
		arm, hasArm := g.index[hand[0]]
		item, hasItem := g.index[hand[1]]
		if hasArm && hasItem {
			at := g.bones[item].pivot
			pose[item].position = mgl64.Vec3{0, g.bones[arm].pivot[1] - at[1] - 7, -at[2]}
		}
	}
	return pose
}

// A view from the eyes: what the render controllers of the player show, and the
// skeleton that items hang on.
type firstPerson struct {
	bodies []renderedModel
	hands  *holder
	// breath is how far the right item is above its resting place.
	breath float64
	// eyes brings the skeleton before the eyes.
	eyes mgl64.Mat4
}

// firstPerson poses the own player by the client entity of the game's pack, or as
// that stands at rest when there is no copy of it.
func (s *session) firstPerson() firstPerson {
	own := s.self()
	look := s.looks(own)
	g := look.model()
	pose := restingHands(g)
	at := g.index["rightitem"]
	v := firstPerson{eyes: beforeEyes}
	if m := own.animator; m != nil && m.entity != playerEntity && len(m.pose) > 0 && s.assets != nil && s.assets.vanilla != nil {
		v.bodies = m.pose
		moved := m.pose[0]
		v.hands = holderOf(moved.geometry, moved.pose)
		// The vanilla pose turns the body with the view. The eyes are turned already.
		if moved.geometry.above("rightarm", "body") != nil {
			v.eyes = v.eyes.Mul4(v.hands.bones["body"].Inv())
		}
		if i, ok := moved.geometry.index["rightitem"]; ok && moved.geometry == g {
			v.breath = moved.pose[i].position[1] - pose[at].position[1]
		}
		return v
	}
	v.hands = holderOf(g, pose)
	if s.worn(own, slotMainHand).Count > 0 {
		return v
	}
	materials := make([]material, len(g.bones))
	for i, b := range g.bones {
		materials[i] = materialCutout
		pose[i].hidden = b.name != "rightarm" && b.name != "rightsleeve"
	}
	v.bodies = []renderedModel{{geometry: g, pose: pose, materials: materials, texture: skinResource}}
	return v
}

// arms are what shows of the own body.
func (s *session) arms(v firstPerson) posedModel {
	out := posedModel{}
	for _, r := range v.bodies {
		im := s.looks(s.self()).texture()
		if r.texture != skinResource {
			var err error
			if im, err = s.assets.texture(r.texture); err != nil {
				s.problem("the arm of the own player: %v", err)
				continue
			}
		}
		p := r.geometry.pose(v.eyes, r.pose, 0, im, r.materials, .6)
		p.textures = []*image.NRGBA{r.tint.apply(im)}
		for i := range p.quads {
			// Its light comes from behind the eyes.
			n := p.quads[i].normal
			p.quads[i].shade = shading(mgl64.Vec3{float64(n[0]), float64(n[1]), float64(-n[2])}, .6)
		}
		out.join(p)
	}
	return out
}

// handCamera looks at what the player holds.
func handCamera(w, h int) camera {
	return camera{forward: vec{0, 0, 1}, right: vec{1, 0, 0}, up: vec{0, 1, 0}, focal: float32(float64(h) / 2 / math.Tan(handFOV*math.Pi/360)), width: float32(w), height: float32(h)}
}

// drawFirstPerson draws the empty hand, or what the player holds, over the world.
func (s *session) drawFirstPerson(f *frame, light *lighting, params tuning) {
	cam := handCamera(f.w, f.h)
	over := &frame{im: f.im, depth: make([]float32, f.w*f.h), mask: make([]uint32, f.w*f.h), cam: cam, w: f.w, h: f.h, heads: f.heads}
	for i := range over.depth {
		over.depth[i] = math.MaxFloat32
	}
	level := light.near(f.cam.eye)
	v := s.firstPerson()
	if !s.self().flag(protocol.EntityDataFlagInvisible) {
		m := s.arms(v)
		for i := range m.quads {
			m.quads[i].shade *= float32(level)
		}
		over.model(1, m)
	}
	for _, m := range s.heldModels(v) {
		over.model(1, blockLit(m, params, level))
	}
	over.composite()
	for i, c := range over.mask {
		if c != 0 {
			f.mask[i] = 0
		}
	}
}

// heldModels are the items in both hands as the player itself sees them.
func (s *session) heldModels(v firstPerson) []posedModel {
	own := s.self()
	if s.assets == nil {
		return nil
	}
	var out []posedModel
	for _, m := range s.wornModels(own, v.eyes, v.hands, &v) {
		if len(m.quads) > 0 {
			out = append(out, m)
		}
	}
	return out
}

// The place of a flat item before the eyes, which is in none of the game's files.
// It is measured in pictures of a compass and a hoe, whose corners it meets
// within four pixels at a height of 1111: the middle of the item in blocks, how
// far a unit of breath lifts it, and its turns about Y and then Z. The size of a
// sixteenth of it is that of the older versions, which a picture does not tell.
var (
	flatMiddle = mgl64.Vec3{.494, -.293, .551}
	flatBreath = mgl64.Vec3{.013, .0475, -.005}
)

const (
	flatPixel = .0375
	flatYaw   = 85
	flatRoll  = 25
)

// itemBeforeEyes is an item without a model of its own in a hand of the player
// who looks: its icon, or the block it places.
func (s *session) itemBeforeEyes(stack itemStack, v *firstPerson, bone string) (posedModel, bool) {
	side, own := 1.0, 0.0
	if m := s.self().animator; m != nil {
		own = m.vars["attack_time"].n
	}
	if bone == "leftitem" {
		side, own = -1, 0
	}
	moved := swung(own, side)
	if _, block := s.blockOfItem(stack); block {
		at := beforeEyes.Mul4(mgl64.Translate3D(-side*9, 19.3, 11.5)).Mul4(mgl64.HomogRotate3DY(side * 45 * math.Pi / 180)).Mul4(mgl64.Scale3D(.4, .4, .4))
		return s.itemModel(stack, moved.Mul4(at), false)
	}
	at := flatMiddle
	if side > 0 {
		at = at.Add(flatBreath.Mul(v.breath))
	}
	place := mgl64.Translate3D(side*at[0], at[1], at[2]).Mul4(mgl64.HomogRotate3DY(side * flatYaw * math.Pi / 180)).Mul4(mgl64.HomogRotate3DZ(side * flatRoll * math.Pi / 180)).
		Mul4(mgl64.Scale3D(flatPixel, flatPixel, flatPixel))
	return s.itemModel(stack, moved.Mul4(place), false)
}

// swung is how the swing moves an item that is no attachable: as it did in older
// versions, which the one picture of a swing that was measured is close to.
func swung(t, side float64) mgl64.Mat4 {
	if t <= 0 || t >= 1 {
		return mgl64.Ident4()
	}
	turn := func(axis mgl64.Vec3, degrees float64) mgl64.Mat4 {
		return mgl64.HomogRotate3D(degrees*math.Pi/180, axis)
	}
	x, y, z := mgl64.Vec3{1, 0, 0}, mgl64.Vec3{0, 1, 0}, mgl64.Vec3{0, 0, 1}
	early, late := math.Sin(math.Sqrt(t)*math.Pi), math.Sin(t*t*math.Pi)
	// The depth grows away from the eyes, which turns X and Y the other way.
	about := mgl64.Translate3D(side*.56, -.52, .72).Mul4(turn(y, -side*45))
	return mgl64.Translate3D(-side*early*.4, math.Sin(math.Sqrt(t)*2*math.Pi)*.2, math.Sin(t*math.Pi)*.2).
		Mul4(about).Mul4(turn(y, side*late*20)).Mul4(turn(z, -side*early*20)).Mul4(turn(x, early*80)).Mul4(about.Inv())
}
