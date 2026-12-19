package physics

import (
	"math"
	"slices"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// Packet is a serverbound packet that a tick asks the connection to send.
type Packet interface{ packet() }

// PlayerLoadedPacket tells the server the client has loaded the world
// around it.
type PlayerLoadedPacket struct{}

// PlayerInputPacket carries the keys the player holds.
type PlayerInputPacket struct{ Input PlayerInput }

// PlayerCommandAction is the action of a PlayerCommandPacket.
type PlayerCommandAction uint8

const (
	StartSprinting PlayerCommandAction = iota
	StopSprinting
	StartFallFlying
)

// PlayerCommandPacket is the player command packet for the player's own
// entity.
type PlayerCommandPacket struct{ Action PlayerCommandAction }

// MovePlayerKind says which of the move player packets to send.
type MovePlayerKind uint8

const (
	MovePosRot MovePlayerKind = iota
	MovePos
	MoveRot
	MoveStatusOnly
)

// MovePlayerPacket is one of the move player packets: Kind says which of
// Pos and Look it carries.
type MovePlayerPacket struct {
	Kind  MovePlayerKind
	Pos   core.Vec3
	Look  core.LookDirection
	Flags core.MoveFlags
}

func (PlayerLoadedPacket) packet()  {}
func (PlayerInputPacket) packet()   {}
func (PlayerCommandPacket) packet() {}
func (MovePlayerPacket) packet()    {}

// Input is what a player does in one tick. Sprint false walks, which also
// stops sprinting, as azalea's StartWalkEvent does; Sprint true sprints in
// Direction, which should be a forward direction.
type Input struct {
	Direction WalkDirection
	Sprint    bool
	Jump      bool
	Crouch    bool
	Look      core.LookDirection
}

// Step applies the input and runs one tick.
func Step(env Env, b *Body, in Input) []Packet {
	if in.Sprint {
		if b.Player != nil {
			b.Player.Movement.MoveDirection = in.Direction
			b.Player.Movement.TryingToSprint = true
		}
	} else {
		b.Walk(in.Direction)
	}
	b.Jumping = in.Jump
	b.SetCrouching(in.Crouch)
	b.Look = in.Look
	return Tick(env, b)
}

// Tick runs azalea's Update schedule and then one GameTick, as its client
// and pathfinder simulation do every tick.
func Tick(env Env, b *Body) []Packet {
	Update(env, b)
	return GameTick(env, b)
}

// Update is the physics part of azalea's Update schedule.
func Update(env Env, b *Body) {
	if p := b.Player; p != nil {
		b.Dimensions = CalculateDimensions(b.Kind, p.Pose)
		if p.GameMode != core.Spectator {
			b.OnClimbable = onClimbable(env.World, b.Position)
		}
	}
	b.Physics.BoundingBox = b.Dimensions.BoundingBox(b.Position)
	b.Look = b.Look.Clamped()
}

func onClimbable(w *world.World, pos core.Vec3) bool {
	feet := pos.BlockPos()
	s := blockStateAt(w, feet)
	kind := s.Block()
	if slices.Contains(tagClimbable, kind) {
		return true
	}
	return slices.Contains(tagTrapdoors, kind) && trapdoorUsableAsLadder(w, s, feet)
}

func trapdoorUsableAsLadder(w *world.World, trapdoor block.State, pos core.BlockPos) bool {
	if !boolProperty(trapdoor, "open") {
		return false
	}
	below := blockStateAt(w, pos.Down(1))
	if below.Block() != registry.BlockKindLadder {
		return false
	}
	return stringProperty(below, "facing") == stringProperty(trapdoor, "facing")
}

func boolProperty(s block.State, name string) bool {
	p, ok := block.PropertyOf(s.Block(), name)
	if !ok {
		return false
	}
	v, _ := s.Bool(p)
	return v
}

func stringProperty(s block.State, name string) string {
	p, ok := block.PropertyOf(s.Block(), name)
	if !ok {
		return ""
	}
	v, _ := s.ValueName(p)
	return v
}

func tickControls(p *Player) {
	var forward, left float32
	d := p.Movement.MoveDirection
	if d.Forward() {
		forward++
	} else if d.Backward() {
		forward--
	}
	if d.Left() {
		left++
	} else if d.Right() {
		left--
	}
	p.Movement.MoveVector = normalized2(core.Vec2{X: left, Y: forward})
}

func canPlayerFit(env Env, b *Body, pose entity.Pose) bool {
	box := CalculateDimensions(registry.EntityKindPlayer, pose).BoundingBox(b.Position).DeflateAll(1.0e-7)
	return NoCollision(env, box)
}

// localPlayerAiStep is LocalPlayer.aiStep's input handling: crouching,
// sprinting and the movement impulse.
func localPlayerAiStep(env Env, b *Body) {
	pl := b.Player
	pl.Crouching = !pl.Flying && !pl.Swimming &&
		(pl.LastSentInput != nil && pl.LastSentInput.Shift ||
			!pl.Sleeping && !canPlayerFit(env, b, entity.PoseStanding)) &&
		canPlayerFit(env, b, entity.PoseCrouching)

	enoughFood := pl.Hunger == nil || pl.Hunger.IsEnoughToSprint()
	inWater := b.Physics.IsInWater()
	enoughImpulse := pl.Movement.MoveVector.Y > 0.8

	canStart := !pl.Sprinting && enoughImpulse && enoughFood &&
		!pl.FallFlying && !isMovingSlowly(pl, inWater) && !inWater
	if pl.Movement.TryingToSprint && canStart {
		setSprinting(true, pl, &b.Attributes)
	}
	if pl.Sprinting {
		stop := !enoughImpulse || !enoughFood ||
			b.Physics.HorizontalCollision && !b.Physics.MinorHorizontalCollision || inWater
		if stop {
			setSprinting(false, pl, &b.Attributes)
		}
	}

	v := modifyInput(pl.Movement.MoveVector, isMovingSlowly(pl, inWater), &b.Attributes)
	b.Physics.XAcceleration = v.X
	b.Physics.ZAcceleration = v.Y
}

func isMovingSlowly(pl *Player, inWater bool) bool {
	if pl.Crouching {
		return true
	}
	if inWater {
		return false
	}
	switch pl.Pose {
	case entity.PoseSwimming:
		return true
	case entity.PoseFallFlying:
		return !pl.FallFlying
	}
	return false
}

func scale2(v core.Vec2, k float32) core.Vec2 {
	return core.Vec2{X: float32(v.X * k), Y: float32(v.Y * k)}
}

func lengthSquared2(v core.Vec2) float32 { return float32(v.X*v.X) + float32(v.Y*v.Y) }

func length2(v core.Vec2) float32 { return sqrt32(lengthSquared2(v)) }

func modifyInput(v core.Vec2, movingSlowly bool, a *Attributes) core.Vec2 {
	if lengthSquared2(v) == 0 {
		return v
	}
	v = scale2(v, 0.98)
	if movingSlowly {
		v = scale2(v, float32(a.SneakingSpeed.Calculate()))
	}
	return squareMovementInput(v)
}

func squareMovementInput(v core.Vec2) core.Vec2 {
	length := length2(v)
	if length == 0 {
		return v
	}
	unit := scale2(v, 1/length)
	return scale2(unit, minF32(float32(length*distanceToUnitSquare(unit)), 1))
}

func distanceToUnitSquare(v core.Vec2) float32 {
	x, y := abs32(v.X), abs32(v.Y)
	var ratio float32
	if y > x {
		ratio = x / y
	} else {
		ratio = y / x
	}
	return sqrt32(1 + float32(ratio*ratio))
}

func processFallFlyingActivation(b *Body, out []Packet) []Packet {
	pl := b.Player
	if b.Jumping && pl.LastSentInput != nil && !pl.LastSentInput.Jump && !b.OnClimbable && canStartFallFlying(b) {
		pl.FallFlying = true
		out = append(out, PlayerCommandPacket{Action: StartFallFlying})
	}
	return out
}

func canStartFallFlying(b *Body) bool {
	pl := b.Player
	_, levitating := b.Effects[registry.MobEffectLevitation]
	return !pl.FallFlying && !pl.Flying && !b.Physics.OnGround && !levitating &&
		pl.CanGlide && !b.Physics.IsInWater()
}

func sendPlayerInput(b *Body, out []Packet) []Packet {
	pl := b.Player
	d := pl.Movement.MoveDirection
	in := PlayerInput{
		Forward:  d.Forward(),
		Backward: d.Backward(),
		Left:     d.Left(),
		Right:    d.Right(),
		Jump:     b.Jumping,
		Shift:    pl.Movement.TryingToCrouch,
		Sprint:   pl.Movement.TryingToSprint,
	}
	var last PlayerInput
	if pl.LastSentInput != nil {
		last = *pl.LastSentInput
	}
	if in != last {
		out = append(out, PlayerInputPacket{Input: in})
		pl.LastSentInput = &in
	}
	return out
}

// aiStep is LivingEntity.aiStep before travel: it drops tiny velocities and
// jumps.
func aiStep(env Env, b *Body) {
	p := &b.Physics
	pl := b.Player
	if p.NoJumpDelay > 0 {
		p.NoJumpDelay--
	}
	isPlayer := b.Kind == registry.EntityKindPlayer
	if isPlayer {
		if float64(p.Velocity.X*p.Velocity.X)+float64(p.Velocity.Z*p.Velocity.Z) < 9.0e-6 {
			p.Velocity.X = 0
			p.Velocity.Z = 0
		}
	} else {
		if math.Abs(p.Velocity.X) < 0.003 {
			p.Velocity.X = 0
		}
		if math.Abs(p.Velocity.Z) < 0.003 {
			p.Velocity.Z = 0
		}
	}
	if math.Abs(p.Velocity.Y) < 0.003 {
		p.Velocity.Y = 0
	}
	if !isPlayer {
		p.XAcceleration = float32(p.XAcceleration * 0.98)
		p.ZAcceleration = float32(p.ZAcceleration * 0.98)
	}

	if pl.Movement.TryingToCrouch && p.IsInWater() {
		p.Velocity.Y -= float64(float32(0.04))
	}

	if !b.Jumping {
		p.NoJumpDelay = 0
		return
	}
	var fluidHeight float64
	if p.IsInLava() {
		fluidHeight = p.LavaFluidHeight
	} else if p.IsInWater() {
		fluidHeight = p.WaterFluidHeight
	}
	inWater := p.IsInWater() && fluidHeight > 0
	threshold := FluidJumpThreshold()
	if (inWater || p.IsInLava()) && !(p.OnGround && fluidHeight <= threshold) {
		p.Velocity.Y += float64(float32(0.04))
		return
	}
	if (p.OnGround || inWater && fluidHeight <= threshold) && p.NoJumpDelay == 0 {
		jumpFromGround(b, env.World, pl.Sprinting)
		p.NoJumpDelay = 10
	}
}

// applyEffectsFromBlocks runs the blocks the entity moved through this tick
// on it, once per block state.
func applyEffectsFromBlocks(w *world.World, b *Body) {
	from, to := b.Physics.OldPosition, b.Position
	box := b.Dimensions.BoundingBox(to).DeflateAll(1.0e-5)
	visited := map[block.State]struct{}{}
	for _, pos := range BoxTraverseBlocks(from, to, box) {
		s := blockStateAt(w, pos)
		if s == 0 {
			continue
		}
		if _, seen := visited[s]; seen {
			continue
		}
		visited[s] = struct{}{}
		entityInsideBlock(w, s, pos, &b.Physics)
	}
}

// entityInsideBlock is BlockBehavior.entityInside for the blocks azalea
// handles: only bubble columns.
func entityInsideBlock(w *world.World, s block.State, pos core.BlockPos, p *Physics) {
	if s.Block() != registry.BlockKindBubbleColumn {
		return
	}
	above := blockStateAt(w, pos.Up(1))
	aboveEmpty := above.IsCollisionEmpty() && FluidOf(above).IsEmpty()
	dragDown := boolProperty(s, "drag")
	vy := p.Velocity.Y
	switch {
	case aboveEmpty && dragDown:
		p.Velocity.Y = maxF(-0.9, vy-0.03)
	case aboveEmpty:
		p.Velocity.Y = minF(1.8, vy+0.1)
	case dragDown:
		p.Velocity.Y = maxF(-0.3, vy-0.03)
		p.ResetFallDistance()
	default:
		p.Velocity.Y = minF(0.7, vy+0.06)
		p.ResetFallDistance()
	}
}

func updatePose(env Env, b *Body) {
	pl := b.Player
	if !canPlayerFit(env, b, entity.PoseSwimming) {
		return
	}
	desired := entity.PoseStanding
	if pl.Movement.TryingToCrouch {
		desired = entity.PoseCrouching
	} else if pl.FallFlying {
		desired = entity.PoseFallFlying
	}
	switch {
	case pl.GameMode == core.Spectator || canPlayerFit(env, b, desired):
		pl.Pose = desired
	case canPlayerFit(env, b, entity.PoseCrouching):
		pl.Pose = entity.PoseCrouching
	default:
		pl.Pose = entity.PoseSwimming
	}
}

func sendSprintingIfNeeded(pl *Player, out []Packet) []Packet {
	if pl.Sprinting == pl.Movement.WasSprinting {
		return out
	}
	action := StopSprinting
	if pl.Sprinting {
		action = StartSprinting
	}
	pl.Movement.WasSprinting = pl.Sprinting
	return append(out, PlayerCommandPacket{Action: action})
}

// minPositionDelta is squared at run time, as Rust does, rather than folded
// exactly by the compiler.
var minPositionDelta = 2.0e-4

func sendPosition(b *Body, out []Packet) []Packet {
	pl := b.Player
	p := &b.Physics
	last := pl.LastSentLook
	dx := b.Position.X - b.LastSentPosition.X
	dy := b.Position.Y - b.LastSentPosition.Y
	dz := b.Position.Z - b.LastSentPosition.Z
	yRotDelta := float64(b.Look.YRot - last.YRot)
	xRotDelta := float64(b.Look.XRot - last.XRot)

	pl.Movement.PositionRemainder++
	moved := float64(dx*dx)+float64(dy*dy)+float64(dz*dz) > float64(minPositionDelta*minPositionDelta)
	sendingPosition := moved || pl.Movement.PositionRemainder >= 20
	sendingDirection := yRotDelta != 0 || xRotDelta != 0

	flags := core.MoveFlags{OnGround: p.OnGround, HorizontalCollision: p.HorizontalCollision}
	packet := MovePlayerPacket{Pos: b.Position, Look: b.Look, Flags: flags}
	send := true
	switch {
	case sendingPosition && sendingDirection:
		packet.Kind = MovePosRot
	case sendingPosition:
		packet.Kind = MovePos
	case sendingDirection:
		packet.Kind = MoveRot
	case p.LastOnGround != p.OnGround:
		packet.Kind = MoveStatusOnly
	default:
		send = false
	}

	if sendingPosition {
		b.LastSentPosition = b.Position
		pl.Movement.PositionRemainder = 0
	}
	if sendingDirection {
		*last = b.Look
	}
	p.LastOnGround = p.OnGround
	if send {
		out = append(out, packet)
	}
	return out
}
