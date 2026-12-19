package physics

import (
	"math"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// These are computed at run time, in float64 then narrowed, as Rust does;
// Go would fold the constant expressions at full precision.
var (
	piF64              = math.Pi
	radiansPerDegree32 = float32(piF64 / 180)
	piF32              = float32(math.Pi)
	f32RadsPerDeg      = piF32 / 180
)

// gravity is azalea's effective gravity, which ignores slow falling and
// levitation. It is divided below only by powers of two, which is exact, so
// the compiler folding those quotients gives Rust's run-time values.
const gravity = 0.08

// FluidJumpThreshold is how deep a fluid may be for a jump from its floor.
func FluidJumpThreshold() float64 { return 0.4 }

// BlockPosBelowThatAffectsMovement is the block whose friction and jump
// factor apply to an entity at pos.
func BlockPosBelowThatAffectsMovement(pos core.Vec3) core.BlockPos {
	return core.BlockPos{X: floorI32(pos.X), Y: floorI32(pos.Y - 0.5), Z: floorI32(pos.Z)}
}

func travel(env Env, b *Body) {
	ctx := &moveCtx{
		mover:       MoverOwn,
		env:         env,
		body:        b,
		direction:   b.Look,
		onClimbable: b.OnClimbable,
		jumping:     b.Jumping,
	}
	if b.Player != nil {
		ctx.sprinting = b.Player.Sprinting
		pose := b.Player.Pose
		ctx.pose = &pose
	}
	switch {
	case b.Physics.IsInWater() || b.Physics.IsInLava():
		travelInFluid(ctx)
	case b.Player != nil && b.Player.FallFlying:
		travelFallFlying(ctx)
	default:
		travelInAir(ctx)
	}
}

func travelInAir(ctx *moveCtx) {
	below := blockStateAt(ctx.env.World, BlockPosBelowThatAffectsMovement(ctx.body.Position))
	friction := below.Behavior().Friction
	var inertia float32 = 0.91
	if ctx.physics().OnGround {
		inertia = float32(friction * 0.91)
	}
	movement := handleRelativeFrictionAndCalculateMovement(ctx, friction)
	movement.Y -= gravity
	ctx.physics().Velocity = core.Vec3{
		X: float64(movement.X * float64(inertia)),
		Y: float64(movement.Y * 0.9800000190734863),
		Z: float64(movement.Z * float64(inertia)),
	}
}

func travelInFluid(ctx *moveCtx) {
	p := ctx.physics()
	movingDown := p.Velocity.Y <= 0
	y := ctx.body.Position.Y
	acceleration := core.Vec3{X: float64(p.XAcceleration), Y: float64(p.YAcceleration), Z: float64(p.ZAcceleration)}
	if p.WasTouchingWater {
		var waterSpeed float32 = 0.8
		if ctx.sprinting {
			waterSpeed = 0.9
		}
		var speed float32 = 0.02
		efficiency := float32(ctx.body.Attributes.WaterMovementEfficiency.Calculate())
		if !p.OnGround {
			efficiency = float32(efficiency * 0.5)
		}
		if efficiency > 0 {
			waterSpeed += float32((0.54600006 - waterSpeed) * efficiency)
			speed += float32((float32(ctx.body.Attributes.MovementSpeed.Calculate()) - speed) * efficiency)
		}
		moveRelative(p, ctx.direction, speed, acceleration)
		moveColliding(ctx, p.Velocity)
		v := p.Velocity
		if p.HorizontalCollision && ctx.onClimbable {
			v.Y = 0.2
		}
		v.X = float64(v.X * float64(waterSpeed))
		v.Y = float64(v.Y * 0.8)
		v.Z = float64(v.Z * float64(waterSpeed))
		p.Velocity = fluidFallingAdjustedMovement(movingDown, v, ctx.sprinting)
	} else {
		moveRelative(p, ctx.direction, 0.02, acceleration)
		moveColliding(ctx, p.Velocity)
		if p.LavaFluidHeight <= FluidJumpThreshold() {
			p.Velocity.X = float64(p.Velocity.X * 0.5)
			p.Velocity.Y = float64(p.Velocity.Y * 0.8)
			p.Velocity.Z = float64(p.Velocity.Z * 0.5)
			p.Velocity = fluidFallingAdjustedMovement(movingDown, p.Velocity, ctx.sprinting)
		} else {
			p.Velocity = p.Velocity.Mul(0.5)
		}
		p.Velocity.Y -= gravity / 4
	}
	v := p.Velocity
	// azalea tests against the bounding box from before the move, where
	// vanilla uses the moved one.
	if p.HorizontalCollision && isFree(ctx.env, p.BoundingBox, v.Up(0.6).Down(ctx.body.Position.Y).Up(y)) {
		p.Velocity.Y = 0.3
	}
}

func travelFallFlying(ctx *moveCtx) {
	if ctx.onClimbable {
		travelInAir(ctx)
		ctx.body.Player.FallFlying = false
		return
	}
	p := ctx.physics()
	look := ctx.direction
	lookAngle := ViewVector(look)
	lean := float32(look.XRot * f32RadsPerDeg)
	lookHorizontal := math.Sqrt(float64(lookAngle.X*lookAngle.X) + float64(lookAngle.Z*lookAngle.Z))
	moveHorizontal := horizontalDistance(p.Velocity)
	leanCos := core.PortableCos(float64(lean))
	lift := float64(leanCos * leanCos)
	movement := p.Velocity
	movement.Y += float64(gravity * (-1.0 + float64(lift*0.75)))
	if movement.Y < 0 && lookHorizontal > 0 {
		convert := float64(float64(movement.Y*-0.1) * lift)
		movement = movement.Add(core.Vec3{X: float64(float64(lookAngle.X*convert) / lookHorizontal), Y: convert, Z: float64(float64(lookAngle.Z*convert) / lookHorizontal)})
	}
	if lean < 0 && lookHorizontal > 0 {
		convert := float64(float64(moveHorizontal*-float64(mthSin(lean))) * 0.04)
		movement = movement.Add(core.Vec3{X: float64(float64(-lookAngle.X*convert) / lookHorizontal), Y: float64(convert * 3.2), Z: float64(float64(-lookAngle.Z*convert) / lookHorizontal)})
	}
	if lookHorizontal > 0 {
		movement = movement.Add(core.Vec3{
			X: float64((float64(lookAngle.X/lookHorizontal*moveHorizontal) - movement.X) * 0.1),
			Z: float64((float64(lookAngle.Z/lookHorizontal*moveHorizontal) - movement.Z) * 0.1),
		})
	}
	p.Velocity = movement.Multiply(float64(float32(0.99)), float64(float32(0.98)), float64(float32(0.99)))
	moveColliding(ctx, p.Velocity)
}

func fluidFallingAdjustedMovement(movingDown bool, v core.Vec3, sprinting bool) core.Vec3 {
	if sprinting {
		return v
	}
	y := v.Y - float64(gravity/16)
	if movingDown && math.Abs(v.Y-0.005) >= 0.003 && math.Abs(v.Y-float64(gravity/16)) < 0.003 {
		y = -0.003
	}
	return core.Vec3{X: v.X, Y: y, Z: v.Z}
}

func isFree(env Env, box core.AABB, delta core.Vec3) bool {
	moved := box.Move(delta)
	return NoCollision(env, moved) && !containsAnyLiquid(env.World, moved)
}

func containsAnyLiquid(w *world.World, box core.AABB) bool {
	lo := core.BlockPos{X: floorI32(box.Min.X), Y: floorI32(box.Min.Y), Z: floorI32(box.Min.Z)}
	hi := core.BlockPos{X: ceilI32(box.Max.X), Y: ceilI32(box.Max.Y), Z: ceilI32(box.Max.Z)}
	for x := lo.X; x < hi.X; x++ {
		for y := lo.Y; y < hi.Y; y++ {
			for z := lo.Z; z < hi.Z; z++ {
				if !FluidOf(blockStateAt(w, core.BlockPos{X: x, Y: y, Z: z})).IsEmpty() {
					return true
				}
			}
		}
	}
	return false
}

// InputVector turns a movement impulse relative to the look direction into
// a world-space velocity change.
func InputVector(look core.LookDirection, speed float32, acceleration core.Vec3) core.Vec3 {
	distance := lengthSquared(acceleration)
	if distance < 1.0e-7 {
		return core.Vec3{}
	}
	if distance > 1 {
		acceleration = normalize(acceleration)
	}
	acceleration = acceleration.Scale(float64(speed))
	sin := float64(mthSin(float32(look.YRot * radiansPerDegree32)))
	cos := float64(mthCos(float32(look.YRot * radiansPerDegree32)))
	return core.Vec3{
		X: float64(acceleration.X*cos) - float64(acceleration.Z*sin),
		Y: acceleration.Y,
		Z: float64(acceleration.Z*cos) + float64(acceleration.X*sin),
	}
}

func moveRelative(p *Physics, look core.LookDirection, speed float32, acceleration core.Vec3) {
	p.Velocity = p.Velocity.Add(InputVector(look, speed, acceleration))
}

// ViewVector is the unit vector the look direction points along.
func ViewVector(look core.LookDirection) core.Vec3 {
	xRot := float32(look.XRot * 0.017453292)
	yRot := float32(-look.YRot * 0.017453292)
	yCos, ySin := mthCos(yRot), mthSin(yRot)
	xCos, xSin := mthCos(xRot), mthSin(xRot)
	return core.Vec3{X: float64(ySin * xCos), Y: float64(-xSin), Z: float64(yCos * xCos)}
}

func handleRelativeFrictionAndCalculateMovement(ctx *moveCtx, friction float32) core.Vec3 {
	p := ctx.physics()
	moveRelative(p, ctx.direction, frictionInfluencedSpeed(ctx, friction),
		core.Vec3{X: float64(p.XAcceleration), Y: float64(p.YAcceleration), Z: float64(p.ZAcceleration)})
	p.Velocity = handleOnClimbable(p.Velocity, ctx.onClimbable, ctx.body.Position, ctx.env.World, ctx.pose)
	moveColliding(ctx, p.Velocity)
	if p.HorizontalCollision || ctx.jumping {
		atFeet := blockStateAt(ctx.env.World, ctx.body.Position.BlockPos()).Block()
		if ctx.onClimbable || atFeet == registry.BlockKindPowderSnow {
			p.Velocity.Y = 0.2
		}
	}
	return p.Velocity
}

func handleOnClimbable(v core.Vec3, onClimbable bool, pos core.Vec3, w *world.World, pose *entity.Pose) core.Vec3 {
	if !onClimbable {
		return v
	}
	climbingSpeed := float64(float32(0.15))
	x := clampF(v.X, -climbingSpeed, climbingSpeed)
	z := clampF(v.Z, -climbingSpeed, climbingSpeed)
	y := maxF(v.Y, -climbingSpeed)
	if y < 0 && pose != nil && *pose == entity.PoseCrouching &&
		blockStateAt(w, pos.BlockPos()).Block() != registry.BlockKindScaffolding {
		y = 0
	}
	return core.Vec3{X: x, Y: y, Z: z}
}

func frictionInfluencedSpeed(ctx *moveCtx, friction float32) float32 {
	if ctx.physics().OnGround {
		speed := float32(ctx.body.Attributes.MovementSpeed.Calculate())
		return float32(speed * (0.21600002 / float32(float32(friction*friction)*friction)))
	}
	if ctx.sprinting {
		return 0.025999999
	}
	return 0.02
}

func blockJumpFactor(w *world.World, pos core.Vec3) float32 {
	factor := func(p core.BlockPos) float32 {
		s, ok := w.Chunks.GetBlockState(p)
		if !ok {
			return 1
		}
		return jumpFactorOf(s)
	}
	if f := factor(pos.BlockPos()); f != 1 {
		return f
	}
	return factor(BlockPosBelowThatAffectsMovement(pos))
}

func jumpPower(w *world.World, pos core.Vec3) float32 { return float32(0.42 * blockJumpFactor(w, pos)) }

func jumpBoostPower(b *Body) float32 {
	level, ok := b.Effects[registry.MobEffectJumpBoost]
	if !ok {
		return 0
	}
	return float32(0.1 * float32(level+1))
}

// jumpFromGround is LivingEntity.jumpFromGround.
func jumpFromGround(b *Body, w *world.World, sprinting bool) {
	power := jumpPower(w, b.Position) + jumpBoostPower(b)
	if power <= 1.0e-5 {
		return
	}
	p := &b.Physics
	p.Velocity = core.Vec3{X: p.Velocity.X, Y: maxF(float64(power), p.Velocity.Y), Z: p.Velocity.Z}
	if sprinting {
		yRot := float32(b.Look.YRot * 0.017453292)
		p.Velocity = p.Velocity.Add(core.Vec3{X: float64(-mthSin(yRot) * 0.2), Z: float64(mthCos(yRot) * 0.2)})
	}
	p.HasImpulse = true
}

// jumpFactorOf is the block's jump factor as azalea's block data has it:
// azalea's honey block is missing the game's 0.5.
func jumpFactorOf(s block.State) float32 {
	if s.Block() == registry.BlockKindHoneyBlock {
		return 1
	}
	return s.Behavior().JumpFactor
}
