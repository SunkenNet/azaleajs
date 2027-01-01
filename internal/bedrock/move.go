package bedrock

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The player's own movement: simple steps against the blocks' boxes, which the
// server checks and corrects.

const (
	bodyHalf   = .299
	bodyHeight = 1.799
	stepHeight = .6
)

func (s *session) collides(p vec) bool {
	lo := [3]float64{float64(p[0]) - bodyHalf, float64(p[1]) - eyeHeight + .001, float64(p[2]) - bodyHalf}
	hi := [3]float64{float64(p[0]) + bodyHalf, float64(p[1]) - eyeHeight + bodyHeight, float64(p[2]) + bodyHalf}
	for x := int(math.Floor(lo[0])); x <= int(math.Floor(hi[0])); x++ {
		for z := int(math.Floor(lo[2])); z <= int(math.Floor(hi[2])); z++ {
			// The block below may be higher than a cube.
			for y := int(math.Floor(lo[1])) - 1; y <= int(math.Floor(hi[1])); y++ {
				id := s.block(x, y, z)
				if id == 0 {
					continue
				}
				for _, b := range s.model(id).collision {
					at := [3]float64{float64(x), float64(y), float64(z)}
					apart := false
					for i := range 3 {
						apart = apart || at[i]+b.Min[i] >= hi[i] || at[i]+b.Max[i] <= lo[i]
					}
					if !apart {
						return true
					}
				}
			}
		}
	}
	return false
}

// sweep moves a small cube along one axis, as far as no block's box is in the
// way. It gives how far it came and whether it met a box.
func (s *session) sweep(at [3]float64, axis int, moved, radius float64) (float64, bool) {
	const longest = 64
	moved = max(-longest, min(longest, moved))
	radius = max(0, min(1, radius))
	lo, hi := at, at
	for i := range 3 {
		lo[i], hi[i] = lo[i]-radius, hi[i]+radius
	}
	from, to := lo, hi
	from[axis], to[axis] = min(lo[axis], lo[axis]+moved), max(hi[axis], hi[axis]+moved)
	free, hit := moved, false
	for x := int(math.Floor(from[0])); x <= int(math.Floor(to[0])); x++ {
		for z := int(math.Floor(from[2])); z <= int(math.Floor(to[2])); z++ {
			for y := int(math.Floor(from[1])) - 1; y <= int(math.Floor(to[1])); y++ {
				id := s.block(x, y, z)
				if id == 0 {
					continue
				}
				corner := [3]float64{float64(x), float64(y), float64(z)}
				for _, b := range s.model(id).collision {
					apart := false
					for i := range 3 {
						if i != axis {
							apart = apart || corner[i]+b.Min[i] >= hi[i] || corner[i]+b.Max[i] <= lo[i]
						}
					}
					if apart {
						continue
					}
					near, far := corner[axis]+b.Min[axis], corner[axis]+b.Max[axis]
					// What already stands in a box may leave it.
					if moved > 0 && near >= hi[axis]-1e-6 && near-hi[axis] < free {
						free, hit = max(0, near-hi[axis]), true
					}
					if moved < 0 && far <= lo[axis]+1e-6 && far-lo[axis] > free {
						free, hit = min(0, far-lo[axis]), true
					}
				}
			}
		}
	}
	return free, hit
}

// Bits of the input locks that a server sets.
func (s *session) locked(bit uint32) bool { return s.screen.locks&bit != 0 }

// wish is the movement the script asks for, after the locks.
func (s *session) wish() (forward, strafe float32, jump, sneak bool) {
	forward, strafe, jump, sneak = s.forward, s.strafe, s.jump || s.tapped, s.sneak
	if s.life.dead || s.locked(packet.ClientInputLockMovement) {
		return 0, 0, false, false
	}
	if s.locked(packet.ClientInputLockLateralMovement) {
		forward, strafe = 0, 0
	}
	if s.locked(packet.ClientInputLockMoveForward) {
		forward = min(0, forward)
	}
	if s.locked(packet.ClientInputLockMoveBackward) {
		forward = max(0, forward)
	}
	if s.locked(packet.ClientInputLockMoveLeft) {
		strafe = max(0, strafe)
	}
	if s.locked(packet.ClientInputLockMoveRight) {
		strafe = min(0, strafe)
	}
	return forward, strafe, jump && !s.locked(packet.ClientInputLockJump), sneak && !s.locked(packet.ClientInputLockSneak)
}

func (s *session) step() error {
	s.tick++
	if err := s.stepLife(); err != nil {
		return err
	}
	s.stepSky()
	s.stepEffects()
	s.animateActors()
	s.stepCamera()
	s.stepScreen()
	s.stepSound()
	s.audio.tick()
	if s.tracer != nil {
		s.tracer.record(s)
	}
	flags := protocol.NewInputFlags(packet.InputFlagCount)
	if s.teleport {
		flags.Set(packet.InputFlagHandledTeleport)
		s.teleport = false
	}
	move := s.moveSelf(&flags)
	in := &packet.PlayerAuthInput{Tick: s.tick, Position: s.pos, Delta: s.velocity, Pitch: s.pitch, Yaw: s.yaw, HeadYaw: s.yaw, InputMode: packet.InputModeMouse,
		InteractionModel: packet.InteractionModelCrosshair, InteractPitch: s.pitch, InteractYaw: s.yaw, InputData: flags, MoveVector: move, AnalogueMoveVector: move,
		RawMoveVector: move, CameraOrientation: direction(s.yaw, s.pitch)}
	s.stepDigging(in)
	return s.send(in)
}

func (s *session) moveSelf(flags *protocol.InputFlags) mgl32.Vec2 {
	forward, strafe, jump, sneak := s.wish()
	speed := float32(.215)
	sprint := s.sprint && forward > 0
	if sprint {
		speed = .28
		flags.Set(packet.InputFlagSprinting)
		flags.Set(packet.InputFlagSprintDown)
	}
	if sneak {
		speed = .065
		flags.Set(packet.InputFlagSneaking)
		flags.Set(packet.InputFlagSneakDown)
	}
	change := func(was *bool, now bool, start, stop int) {
		if *was != now {
			if now {
				flags.Set(start)
			} else {
				flags.Set(stop)
			}
		}
		*was = now
	}
	change(&s.wasSprinting, sprint, packet.InputFlagStartSprinting, packet.InputFlagStopSprinting)
	change(&s.wasSneaking, sneak, packet.InputFlagStartSneaking, packet.InputFlagStopSneaking)
	if forward > 0 {
		flags.Set(packet.InputFlagUp)
	} else if forward < 0 {
		flags.Set(packet.InputFlagDown)
	}
	if strafe > 0 {
		flags.Set(packet.InputFlagRight)
	} else if strafe < 0 {
		flags.Set(packet.InputFlagLeft)
	}
	move := mgl32.Vec2{-strafe, forward}
	if move.Len() > 1 {
		move = move.Normalize()
	}
	s.tapped = false
	if at, _, riding := s.seat(s.self()); riding {
		// A rider goes where its vehicle goes.
		s.pos, s.velocity, s.ground = at.Add(vec{0, eyeHeight, 0}), vec{}, false
		return move
	}
	if own := s.own; own != nil {
		if v, ok := own.Attribute["minecraft:movement"]; ok && v >= 0 {
			base := float32(.1)
			if sprint && v >= .13 {
				base = .13
			}
			speed *= min(10, v/base)
		}
	}
	sn, cs := math.Sincos(float64(s.yaw) * math.Pi / 180)
	s.velocity[0] = speed * (move[0]*float32(cs) - move[1]*float32(sn))
	s.velocity[2] = speed * (move[1]*float32(cs) + move[0]*float32(sn))
	feet := s.pos.Sub(vec{0, eyeHeight - .1, 0})
	liquid := s.liquidAt(floor(feet[0]), floor(feet[1]), floor(feet[2]))
	climbing := s.model(s.block(floor(feet[0]), floor(feet[1]), floor(feet[2]))).climb
	if jump {
		flags.Set(packet.InputFlagJumping)
		flags.Set(packet.InputFlagJumpDown)
		flags.Set(packet.InputFlagWantUp)
		if s.ground {
			s.velocity[1] = .42
			flags.Set(packet.InputFlagStartJumping)
		}
	}
	if !s.loaded() {
		return move
	}
	if liquid != "" {
		s.velocity[0], s.velocity[2] = s.velocity[0]*.55, s.velocity[2]*.55
		if jump {
			s.velocity[1] = .1
		}
	}
	if climbing && (jump || forward > 0) {
		s.velocity[1] = .2
	}
	s.ground = false
	for _, i := range []int{1, 0, 2} {
		delta := s.velocity[i]
		steps := min(128, int(math.Abs(float64(delta))/.05)+1)
		for range steps {
			next := s.pos
			next[i] += delta / float32(steps)
			if !s.collides(next) {
				s.pos = next
				continue
			}
			if i != 1 && delta != 0 && liquid == "" {
				// Up a slab or a stair without a jump.
				if up, ok := s.stepUp(next); ok {
					s.pos = up
					continue
				}
			}
			if i == 1 {
				s.ground = delta < 0
				flags.Set(packet.InputFlagVerticalCollision)
			} else {
				flags.Set(packet.InputFlagHorizontalCollision)
			}
			s.velocity[i] = 0
			break
		}
	}
	switch {
	case liquid != "":
		s.velocity[1] = max(-.1, (s.velocity[1]-.02)*.8)
	case climbing:
		s.velocity[1] = max(-.15, s.velocity[1]-.08)
	default:
		s.velocity[1] = max(-3.92, (s.velocity[1]-.08)*.98)
	}
	return move
}

func (s *session) stepUp(next vec) (vec, bool) {
	if s.velocity[1] > 0 {
		return next, false
	}
	// Only from the ground, which is right below the feet.
	if below := s.pos.Sub(vec{0, .1, 0}); !s.collides(below) {
		return next, false
	}
	for h := float32(.0625); h <= stepHeight; h += .0625 {
		raised, above := next.Add(vec{0, h, 0}), s.pos.Add(vec{0, h, 0})
		if s.collides(above) {
			return next, false
		}
		if !s.collides(raised) {
			return raised, true
		}
	}
	return next, false
}
