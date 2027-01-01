package bedrock

import (
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Players are drawn without a pack: with the skin that the server sent for
// them, and with simple poses of this project's own.

// What has looks here even when no pack describes it.
var drawnWithoutPack = map[string]bool{"minecraft:player": true, "minecraft:item": true, "minecraft:painting": true}

// playerEntity stands in for the player of the game's own pack.
var playerEntity = &clientEntity{id: "minecraft:player", animations: map[string]string{}, textures: map[string]string{}, geometry: map[string]string{},
	materials: map[string]string{}, particles: map[string]string{}, sounds: map[string]string{}, wears: true}

const (
	playerScale     = .9375
	playerHalfWidth = .3
	playerHeight    = 1.8
)

// playerVariables are those that the game sets on players for their animations.
func (s *session) playerVariables(a *actor) {
	v := a.animator.vars
	swing := 0.0
	if a.swingTicks > 0 && s.tick-a.swing < a.swingTicks {
		swing = float64(s.tick-a.swing) / float64(a.swingTicks)
	}
	first := a == s.own && s.freeCamera == nil
	v["attack_time"] = num(swing)
	v["is_first_person"] = boolean(first)
	v["is_paperdoll"] = num(0)
	v["player_x_rotation"] = num(float64(a.Pitch))
	v["is_holding_right"] = boolean(s.worn(a, slotMainHand).Count > 0)
	v["is_holding_left"] = boolean(s.worn(a, slotOffHand).Count > 0)
	v["is_sneaking"] = boolean(a.flag(protocol.EntityDataFlagSneaking) || a == s.own && s.sneak)
	v["has_target"], v["charge_amount"] = num(0), num(0)
	v["head_position_y"] = num(24)
	// Hands that took their item long ago, and a game that moves with the view.
	v["player_arm_height"], v["bob_animation"] = num(1), num(1)
	a.animator.context = map[string]value{"player_offhand_arm_height": num(1)}
}

type peoplePose struct {
	walk, speed          float64
	headYaw, pitch       float64
	swing                float64
	sneak, ride          bool
	swim, glide          bool
	sleep                bool
	right, left, hasCape bool
	dead                 float64
}

func (s *session) poseOf(a *actor) peoplePose {
	p := peoplePose{headYaw: wrapDegrees(float64(a.HeadYaw - a.shownYaw)), pitch: float64(a.Pitch), sneak: a.flag(protocol.EntityDataFlagSneaking),
		ride: a.Riding != "" || a.InBlock != nil || a.flag(protocol.EntityDataFlagRiding), swim: a.flag(protocol.EntityDataFlagSwimming) || a.flag(protocol.EntityDataFlagCrawling),
		glide: a.flag(protocol.EntityDataFlagGliding), sleep: a.flag(protocol.EntityDataFlagSleeping),
		right: s.worn(a, slotMainHand).Count > 0, left: s.worn(a, slotOffHand).Count > 0, hasCape: s.looks(a).cape != nil}
	if b := a.block; b != nil && b.EmoteType == protocol.PassengerOfBlockEmoteLaying {
		p.sleep, p.ride = true, false
	} else if b != nil && b.EmoteType == protocol.PassengerOfBlockEmoteStanding {
		p.ride = false
	}
	if a == s.own {
		p.headYaw, p.pitch, p.sneak = 0, float64(s.pitch), s.sneak
	}
	if m := a.animator; m != nil {
		p.walk, p.speed = m.distance, min(1, m.speed/4.3)
	}
	if a.swingTicks > 0 && s.tick-a.swing < a.swingTicks {
		p.swing = float64(s.tick-a.swing+1) / float64(a.swingTicks+1)
	}
	if a.died > 0 {
		p.dead = min(1, float64(s.tick-a.died)/deathTicks)
	}
	return p
}

// humanPose turns the bones of a humanoid, in the space of its file mirrored on X.
func humanPose(g *geometry, p peoplePose) []boneTransform {
	pose := identityPose(g)
	turn := func(name string, x, y, z float64) {
		if i, ok := g.index[name]; ok {
			pose[i].rotation = pose[i].rotation.Add(mgl64.Vec3{-x, -y, z})
		}
	}
	move := func(name string, x, y, z float64) {
		if i, ok := g.index[name]; ok {
			pose[i].position = pose[i].position.Add(mgl64.Vec3{-x, y, z})
		}
	}
	stride := math.Sin(p.walk*2.2) * 50 * p.speed
	if !p.ride && !p.swim && !p.glide && !p.sleep {
		turn("rightarm", -stride, 0, 0)
		turn("leftarm", stride, 0, 0)
		turn("rightleg", stride, 0, 0)
		turn("leftleg", -stride, 0, 0)
	}
	if !p.sleep {
		turn("head", p.pitch, p.headYaw, 0)
	}
	if p.right {
		turn("rightarm", -18, 0, 0)
	}
	if p.left {
		turn("leftarm", -18, 0, 0)
	}
	if p.swing > 0 {
		f := math.Sin(p.swing * math.Pi)
		turn("rightarm", -80*f, 25*f, 0)
		turn("body", 0, 12*f, 0)
	}
	switch {
	case p.ride:
		turn("rightarm", -36, 0, 0)
		turn("leftarm", -36, 0, 0)
		turn("rightleg", -81, 18, 0)
		turn("leftleg", -81, -18, 0)
	case p.sneak:
		turn("body", 28, 0, 0)
		turn("head", -28, 0, 0)
		move("body", 0, -3, -2)
		move("rightleg", 0, 0, 3)
		move("leftleg", 0, 0, 3)
	case p.swim:
		f := math.Sin(p.walk * 2)
		turn("rightarm", -170+20*f, 0, 10)
		turn("leftarm", -170-20*f, 0, -10)
		turn("rightleg", 15*f, 0, 0)
		turn("leftleg", -15*f, 0, 0)
		turn("head", -60, 0, 0)
	case p.glide:
		turn("rightarm", 10, 0, 20)
		turn("leftarm", 10, 0, -20)
		turn("head", -50, 0, 0)
	}
	return pose
}

// standing keeps how a person stands at this tick: the simple pose with the
// animations of the packs and of the server on top.
func (s *session) standing(a *actor) {
	g := s.looks(a).model()
	a.pose, a.poseFor = humanPose(g, s.poseOf(a)), g
	a.animator.move(a.pose, g, &actorHost{m: a.animator, a: a.animator.view})
}

// personMatrix places a person, lying down for the poses that do.
func (s *session) personMatrix(a *actor, p peoplePose) mgl64.Mat4 {
	yaw := a.shownYaw
	if a == s.own {
		yaw = s.yaw
	}
	scale := playerScale * a.scale()
	if a.flag(protocol.EntityDataFlagBaby) {
		scale *= .5
	}
	m := entityMatrix(s.feetOf(a), float64(yaw), scale)
	switch {
	case p.swim || p.glide:
		m = m.Mul4(mgl64.Translate3D(0, 6, 8)).Mul4(mgl64.HomogRotate3DX(-math.Pi / 2)).Mul4(mgl64.Translate3D(0, -4, 0))
	case p.sleep:
		m = m.Mul4(mgl64.Translate3D(0, 3, -12)).Mul4(mgl64.HomogRotate3DX(math.Pi / 2))
	case p.dead > 0:
		m = m.Mul4(mgl64.HomogRotate3DZ(p.dead * math.Pi / 2))
	}
	return m
}

// person is the model of a player with what it holds and wears.
func (s *session) person(a *actor) posedModel {
	looks := s.looks(a)
	g := looks.model()
	p := s.poseOf(a)
	pose := a.pose
	if a.poseFor != g {
		pose = humanPose(g, p)
	}
	world := s.personMatrix(a, p)
	skin := looks.texture()
	materials := make([]material, len(g.bones))
	for i := range materials {
		materials[i] = materialCutout
	}
	t := tint{color: [4]float64{1, 1, 1, 0}}
	if a.hurtUntil > s.tick || a.died > 0 {
		t.overlays, t.set = append(t.overlays, defaultHurtColor), true
	}
	m := g.pose(world, pose, 0, skin, materials, .4)
	m.textures = append(m.textures, t.apply(skin))
	h := holderOf(g, pose)
	if looks.cape != nil && a.equipment[slotChest].Stack.Count == 0 {
		cape := identityPose(capeModel)
		// It hangs on the back with its outside away from the body.
		cape[0].rotation = mgl64.Vec3{-(6 + 40*p.speed), 180, 0}
		back := world
		if body, ok := h.bones["body"]; ok {
			back = world.Mul4(body)
		}
		c := capeModel.poseBones(back, capeModel.boneMatrices(cape), cape, len(m.textures), looks.cape, []material{materialCutout}, .4)
		m.textures = append(m.textures, looks.cape)
		m.quads = append(m.quads, c.quads...)
	}
	m.join(s.wornModels(a, world, h, nil)...)
	s.armour(a, &m, g, pose, world)
	return m
}

func (m *posedModel) join(others ...posedModel) {
	for _, o := range others {
		base := len(m.textures)
		m.textures = append(m.textures, o.textures...)
		for _, q := range o.quads {
			q.texture += base
			m.quads = append(m.quads, q)
		}
	}
}

var armourColors = []struct {
	part  string
	color uint32
}{{"leather", 0x8a5a38}, {"chain", 0x8d8f94}, {"iron", 0xd8d8d8}, {"gold", 0xf2d14b}, {"diamond", 0x5fe0d3}, {"netherite", 0x443c42}, {"turtle", 0x47bf4a}, {"copper", 0xd07a52}, {"elytra", 0x9a9ab0}}

// armour draws pieces without an attachable as coloured shells over the body.
func (s *session) armour(a *actor, m *posedModel, g *geometry, pose []boneTransform, world mgl64.Mat4) {
	parts := map[int][]string{slotHead: {"head"}, slotChest: {"body", "rightarm", "leftarm"}, slotLegs: {"rightleg", "leftleg"}, slotFeet: {"rightleg", "leftleg"}}
	bones := g.boneMatrices(pose)
	for _, slot := range []int{slotHead, slotChest, slotLegs, slotFeet} {
		w := a.items[slot]
		if w == nil || w.animator != nil {
			continue
		}
		tone := nameColor(w.name)
		for _, c := range armourColors {
			if containsFold(w.name, c.part) {
				tone = c.color
				break
			}
		}
		if c := nbtInt(w.stack.NBTData["customColor"], 0); c != 0 {
			tone = uint32(c) & 0xffffff
		}
		c := rgb(tone)
		for _, name := range parts[slot] {
			i, ok := g.index[name]
			if !ok || len(g.bones[i].cubes) == 0 {
				continue
			}
			box := g.bones[i].cubes[0]
			grow := mgl64.Vec3{.7, .5, .7}
			lo, hi := box.from.Sub(grow), box.to.Add(grow)
			switch slot {
			case slotHead:
				// The face stays free.
				lo[1] += 5
			case slotFeet:
				hi[1] = lo[1] + 5
			case slotLegs:
				lo[1] += 4
			}
			cm := world.Mul4(bones[i])
			for face := range 6 {
				q := quad{texture: len(m.textures), color: [4]float32{c[0], c[1], c[2], 1}}
				for k, p := range faceCorners(face, lo, hi) {
					q.corners[k] = transform(cm, p)
				}
				n := q.corners[3].Sub(q.corners[0]).Cross(q.corners[1].Sub(q.corners[0]))
				if n.Len() == 0 {
					continue
				}
				q.normal, q.shade = n.Normalize(), 1
				m.quads = append(m.quads, q)
			}
		}
		m.textures = append(m.textures, whitePixel)
	}
}

// drawBody draws the local player, whom the game shows once a camera of the
// server detaches the view.
func (s *session) drawBody(f *frame, light *lighting, params tuning) {
	if s.freeCamera == nil || s.hideBody || s.rig.kind == "minecraft:first_person" {
		return
	}
	// A camera inside the player's own collision box would only see the
	// inside of the head and torso.
	rel := f.cam.eye.Sub(s.pos.Sub(vec{0, eyeHeight, 0}))
	if max(rel[0], -rel[0]) < playerHalfWidth && max(rel[2], -rel[2]) < playerHalfWidth && rel[1] >= 0 && rel[1] < playerHeight {
		return
	}
	own := s.self()
	if own.flag(protocol.EntityDataFlagInvisible) {
		return
	}
	// The body has no actor id, so it occludes actors without owning pixels.
	if own.posed != nil && own.animator != nil && own.animator.entity != playerEntity {
		f.model(0, blockLit(*own.posed, params, light.near(s.pos)))
		return
	}
	f.model(0, blockLit(s.person(own), params, light.near(s.pos)))
}

// nameTag is the text over an entity and when it shows.
type nameTag struct {
	Text    string `json:"text"`
	Below   string `json:"below,omitempty"`
	Visible bool   `json:"visible"`
	Always  bool   `json:"always"`
	Sneak   bool   `json:"sneaking"`
}

const (
	tagReach      = 64
	sneakTagReach = 32
)

func (s *session) tagOf(a *actor) *nameTag {
	own := a.CustomName
	if own == "" && a.Kind == "minecraft:player" {
		own = a.Name
	}
	if own == "" {
		return nil
	}
	always := a.flag(protocol.EntityDataFlagAlwaysShowName) || a.meta[protocol.EntityDataKeyAlwaysShowNameTag] != nil && metaFloat(a.meta, protocol.EntityDataKeyAlwaysShowNameTag) != 0
	t := &nameTag{Text: s.readText(own), Always: always, Sneak: a.flag(protocol.EntityDataFlagSneaking)}
	show := a.flag(protocol.EntityDataFlagShowName) || always || a.Kind == "minecraft:player"
	eye, _, _ := s.eye()
	distance := s.feetOf(a).Sub(eye).Len()
	reach := float32(tagReach)
	if t.Sneak {
		reach = sneakTagReach
	}
	if far := metaFloat(a.meta, protocol.EntityDataKeyNameplateRenderDistanceMax); far > 0 {
		reach = float32(far)
	}
	t.Visible = show && distance <= reach && !a.flag(protocol.EntityDataFlagInvisible) && !(s.hideNames && a.Kind == "minecraft:player")
	if t.Visible && !always && a.Kind != "minecraft:player" {
		// Without the flag for always, a name shows while one looks at it.
		t.Visible = s.pointedNow() == a
	}
	if o := s.screen.board.slots[packet.ScoreboardSlotBelowName]; o != nil && a.Kind == "minecraft:player" {
		for id, r := range s.screen.board.scores[o.name] {
			if r.unique == a.unique && r.kind != protocol.ScoreboardIdentityFakePlayer || s.screen.board.names[id] == a.unique {
				t.Below = formatNumber(float64(r.value)) + " " + o.display
			}
		}
	}
	return t
}

func (s *session) drawNameTag(f *frame, a *actor) {
	t := s.tagOf(a)
	if t == nil || !t.Visible {
		return
	}
	at := s.feetOf(a).Add(vec{0, a.Height*float32(max(1, a.scale()*boolFloat(a.Height == 0))) + .5, 0})
	size := float32(textPixel)
	// A sneaking player's name does not show through walls.
	behind := !t.Sneak && !a.flag(protocol.EntityDataFlagNameplateDepthTested)
	text := t.Text
	if t.Below != "" {
		text += "\n" + t.Below
	}
	p := plate{text: text, at: at, right: f.cam.right, up: f.cam.up, size: size, color: 0xffffff, alpha: 1, gap: 2, back: color.RGBA{0, 0, 0, 90}}
	if behind {
		faint := p
		faint.through, faint.alpha, faint.back.A = true, .25, 30
		s.drawPlate(f, faint)
	}
	s.drawPlate(f, p)
}

func (a *actor) flagList() []string {
	out := []string{}
	for bit, name := range flagNames {
		if name != "" && a.flag(bit) {
			out = append(out, name)
		}
	}
	return out
}

// An actorSummary is what the state has of each entity at every poll. The rest
// of it comes for the asking.
type actorSummary struct {
	ID          uint64         `json:"runtime_id"`
	Kind        string         `json:"type"`
	Name        string         `json:"name"`
	Position    vec            `json:"position"`
	Velocity    vec            `json:"velocity"`
	Yaw         float32        `json:"yaw"`
	Pitch       float32        `json:"pitch"`
	OnGround    bool           `json:"on_ground"`
	Width       float32        `json:"width"`
	Height      float32        `json:"height"`
	CustomName  string         `json:"custom_name,omitempty"`
	Health      *float32       `json:"health,omitempty"`
	Variant     int32          `json:"variant"`
	MarkVariant int32          `json:"mark_variant"`
	Flags       []string       `json:"flags"`
	Properties  map[string]any `json:"properties,omitempty"`
	Model       *modelInfo     `json:"model,omitempty"`
	Item        object         `json:"item,omitempty"`
}

func (s *session) summary(a *actor) actorSummary {
	return actorSummary{a.ID, a.Kind, a.Name, a.Position, a.Velocity, a.Yaw, a.Pitch, a.OnGround, a.Width, a.Height, a.CustomName, a.Health,
		a.Variant, a.MarkVariant, a.flagList(), s.propertiesOf(a), a.Model, s.itemView(a.stack)}
}

// viewActor fills what scripts read of an entity.
func (s *session) viewActor(a *actor) *actor {
	a.Flags = a.flagList()
	a.NameTag = s.tagOf(a)
	a.Effects = a.activeEffects(s.tick)
	a.Invisible = a.flag(protocol.EntityDataFlagInvisible)
	a.Equipment = nil
	for slot, name := range equipmentNames {
		if item := s.itemView(s.worn(a, slot)); item != nil {
			if a.Equipment == nil {
				a.Equipment = map[string]object{}
			}
			if w := a.items[slot]; w != nil {
				item["attachable"] = w.animator != nil
				if w.animator != nil {
					item["model"] = w.animator.info()
				}
				if w.problem != "" {
					item["problem"] = w.problem
				}
			}
			a.Equipment[name] = item
		}
	}
	a.Item = s.itemView(a.stack)
	if a.emoteUntil < s.tick {
		a.Emote = ""
	}
	return a
}

// viewSelf is the local player in the same words, with what moves it here.
func (s *session) viewSelf() *actor {
	a := *s.viewActor(s.self())
	a.Name, a.Position, a.Velocity = s.ownName(), s.feetOf(s.own), s.velocity
	a.Yaw, a.HeadYaw, a.Pitch, a.OnGround, a.Health = s.yaw, s.yaw, s.pitch, s.ground, &s.health
	return &a
}
