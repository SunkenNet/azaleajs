package physics

import (
	"math"
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/world"
)

// Env is what the physics systems read besides the body.
type Env struct {
	World *world.World
	// Colliders returns the last bounding boxes of the collidable entities
	// (boats and shulkers), other than the moving body, that may touch area.
	// Nil means there are none.
	Colliders func(area core.AABB) []core.AABB
}

// MoverType is what is moving an entity.
type MoverType uint8

const (
	MoverOwn MoverType = iota
	MoverPlayer
	MoverPiston
	MoverShulkerBox
	MoverShulker
)

type moveCtx struct {
	mover       MoverType
	env         Env
	body        *Body
	direction   core.LookDirection
	sprinting   bool
	onClimbable bool
	pose        *entity.Pose
	jumping     bool
}

func (c *moveCtx) physics() *Physics { return &c.body.Physics }

func blockStateAt(w *world.World, pos core.BlockPos) block.State {
	s, ok := w.Chunks.GetBlockState(pos)
	if !ok {
		return 0
	}
	return s
}

func fluidStateAt(w *world.World, pos core.BlockPos) (FluidState, bool) {
	s, ok := w.Chunks.GetBlockState(pos)
	if !ok {
		return FluidState{}, false
	}
	return FluidOf(s), true
}

func collide(ctx *moveCtx, movement core.Vec3) core.Vec3 {
	box := ctx.physics().BoundingBox
	w := ctx.env.World
	entityShapes := entityCollisions(ctx.env, box.ExpandTowards(movement))
	collided := movement
	if lengthSquared(movement) != 0 {
		collided = collideBoundingBox(movement, box, w, entityShapes)
	}
	xCollision := movement.X != collided.X
	yCollision := movement.Y != collided.Y
	zCollision := movement.Z != collided.Z
	onGround := ctx.physics().OnGround || yCollision && movement.Y < 0
	const maxUpStep = 0.6
	if onGround && (xCollision || zCollision) {
		stepTo := collideBoundingBox(movement.WithY(maxUpStep), box, w, entityShapes)
		directlyUp := collideBoundingBox(core.Vec3{Y: maxUpStep}, box.ExpandTowards(core.Vec3{X: movement.X, Z: movement.Z}), w, entityShapes)
		if directlyUp.Y < maxUpStep {
			target := collideBoundingBox(movement.WithY(0), box.Move(directlyUp), w, entityShapes).Add(directlyUp)
			if horizontalDistanceSquared(target) > horizontalDistanceSquared(stepTo) {
				stepTo = target
			}
		}
		if horizontalDistanceSquared(stepTo) > horizontalDistanceSquared(collided) {
			return stepTo.Add(collideBoundingBox(core.Vec3{Y: -stepTo.Y + movement.Y}, box.Move(stepTo), w, entityShapes))
		}
	}
	return collided
}

// moveColliding is Entity.move: moves the body by movement, stopping at
// what it runs into, and updates the collision flags, ground state and
// fall distance.
func moveColliding(ctx *moveCtx, movement core.Vec3) {
	movement = maybeBackOffFromEdge(ctx, movement)
	result := collide(ctx, movement)
	moveDistance := lengthSquared(result)
	b := ctx.body
	p := &b.Physics
	if moveDistance > core.Epsilon || lengthSquared(movement)-moveDistance < core.Epsilon {
		b.Position = core.Vec3{X: b.Position.X + result.X, Y: b.Position.Y + result.Y, Z: b.Position.Z + result.Z}
	}
	xCollision := !core.Equal(movement.X, result.X)
	zCollision := !core.Equal(movement.Z, result.Z)
	horizontal := xCollision || zCollision
	p.HorizontalCollision = horizontal
	vertical := movement.Y != result.Y
	p.VerticalCollision = vertical
	onGround := vertical && movement.Y < 0
	p.SetOnGround(onGround)
	checkFallDamage(p, result.Y)
	if horizontal {
		if xCollision {
			p.Velocity.X = 0
		}
		if zCollision {
			p.Velocity.Z = 0
		}
	}
	if vertical {
		p.Velocity.Y = 0
	}
}

func checkFallDamage(p *Physics, deltaY float64) {
	if !p.IsInWater() && deltaY < 0 {
		p.FallDistance -= float64(float32(deltaY))
	}
	if p.OnGround {
		p.FallDistance = 0
	}
}

func maybeBackOffFromEdge(ctx *moveCtx, movement core.Vec3) core.Vec3 {
	player := ctx.body.Player
	if player == nil {
		return movement
	}
	staying := player.Movement.TryingToCrouch
	maxUpStep := float32(ctx.body.Attributes.StepHeight.Calculate())
	backingOff := !player.Flying && movement.Y <= 0 &&
		(ctx.mover == MoverOwn || ctx.mover == MoverPlayer) &&
		staying && isAboveGround(ctx, maxUpStep)
	if !backingOff {
		return movement
	}
	const minMovement = 0.05
	minX := float64(signum(movement.X) * minMovement)
	minZ := float64(signum(movement.Z) * minMovement)
	step := float64(maxUpStep)
	for movement.X != 0 && canFallAtLeast(ctx, movement.X, 0, step) {
		if math.Abs(movement.X) <= minMovement {
			movement.X = 0
			break
		}
		movement.X -= minX
	}
	for movement.Z != 0 && canFallAtLeast(ctx, 0, movement.Z, step) {
		if math.Abs(movement.Z) <= minMovement {
			movement.Z = 0
			break
		}
		movement.Z -= minZ
	}
	for movement.X != 0 && movement.Z != 0 && canFallAtLeast(ctx, movement.X, movement.Z, step) {
		if math.Abs(movement.X) <= minMovement {
			movement.X = 0
		} else {
			movement.X -= minX
		}
		if math.Abs(movement.Z) <= minMovement {
			movement.Z = 0
		} else {
			movement.Z -= minZ
		}
	}
	return movement
}

func isAboveGround(ctx *moveCtx, maxUpStep float32) bool {
	p := ctx.physics()
	return p.OnGround && p.FallDistance < float64(maxUpStep) &&
		!canFallAtLeast(ctx, 0, 0, float64(maxUpStep)-p.FallDistance)
}

func canFallAtLeast(ctx *moveCtx, dx, dz, maxUpStep float64) bool {
	b := ctx.physics().BoundingBox
	area := core.AABB{
		Min: core.Vec3{X: b.Min.X + core.Epsilon + dx, Y: b.Min.Y - maxUpStep - core.Epsilon, Z: b.Min.Z + core.Epsilon + dz},
		Max: core.Vec3{X: b.Max.X - core.Epsilon + dx, Y: b.Min.Y, Z: b.Max.Z - core.Epsilon + dz},
	}
	return NoCollision(ctx.env, area)
}

func collideBoundingBox(movement core.Vec3, box core.AABB, w *world.World, entityShapes []*VoxelShape) core.Vec3 {
	shapes := make([]*VoxelShape, 0, len(entityShapes)+8)
	shapes = append(shapes, entityShapes...)
	shapes = append(shapes, BlockCollisions(w, box.ExpandTowards(movement))...)
	return collideWithShapes(movement, box, shapes)
}

func collideWithShapes(movement core.Vec3, box core.AABB, shapes []*VoxelShape) core.Vec3 {
	if len(shapes) == 0 {
		return movement
	}
	if movement.Y != 0 {
		movement.Y = CollideShapes(core.AxisY, box, shapes, movement.Y)
		if movement.Y != 0 {
			box = box.Move(core.Vec3{Y: movement.Y})
		}
	}
	moreZ := math.Abs(movement.X) < math.Abs(movement.Z)
	if moreZ && movement.Z != 0 {
		movement.Z = CollideShapes(core.AxisZ, box, shapes, movement.Z)
		if movement.Z != 0 {
			box = box.Move(core.Vec3{Z: movement.Z})
		}
	}
	if movement.X != 0 {
		movement.X = CollideShapes(core.AxisX, box, shapes, movement.X)
		if movement.X != 0 {
			box = box.Move(core.Vec3{X: movement.X})
		}
	}
	if !moreZ && movement.Z != 0 {
		movement.Z = CollideShapes(core.AxisZ, box, shapes, movement.Z)
	}
	return movement
}

// BlockCollisions is the collision shape, placed in the world, of every
// block that touches area.
func BlockCollisions(w *world.World, area core.AABB) []*VoxelShape {
	origin := core.BlockPos{
		X: floorI32(area.Min.X-core.Epsilon) - 1,
		Y: floorI32(area.Min.Y-core.Epsilon) - 1,
		Z: floorI32(area.Min.Z-core.Epsilon) - 1,
	}
	end := core.BlockPos{
		X: floorI32(area.Max.X+core.Epsilon) + 1,
		Y: floorI32(area.Max.Y+core.Epsilon) + 1,
		Z: floorI32(area.Max.Z+core.Epsilon) + 1,
	}
	var out []*VoxelShape
	var areaShape *VoxelShape
	for item := range core.Cursor3D(origin, end) {
		if item.Type == core.CursorCorner {
			continue
		}
		state := blockStateAt(w, item.Pos)
		if state == 0 {
			continue
		}
		at := item.Pos.Vec3()
		if state.IsCollisionFull() {
			if !area.Intersects(core.AABB{Min: at, Max: item.Pos.AddScalar(1).Vec3()}) {
				continue
			}
			out = append(out, BlockShape.Move(at))
			continue
		}
		shape := CollisionShape(state, item.Pos).Move(at)
		if areaShape == nil {
			areaShape = AABBShape(area)
		}
		if !MatchesAnywhere(shape, areaShape, OpAnd) {
			continue
		}
		out = append(out, shape)
	}
	return out
}

func entityCollisions(env Env, area core.AABB) []*VoxelShape {
	if env.Colliders == nil || area.Size() < 1.0e-7 {
		return nil
	}
	inflated := area.InflateAll(1.0e-7)
	var out []*VoxelShape
	for _, box := range env.Colliders(inflated) {
		if inflated.Intersects(box) {
			out = append(out, AABBShape(box))
		}
	}
	return out
}

// NoCollision reports whether nothing solid, block or collidable entity,
// touches area. azalea has no world border, so it never blocks.
func NoCollision(env Env, area core.AABB) bool {
	for _, s := range BlockCollisions(env.World, area) {
		if !s.IsEmpty() {
			return false
		}
	}
	return len(entityCollisions(env, area)) == 0
}

var fluidShapes = sync.OnceValue(func() [10]*VoxelShape {
	var out [10]*VoxelShape
	for i := range out {
		out[i] = BoxShape(0, 0, 0, 1, float64(float32(i)/9), 1)
	}
	return out
})

// FluidShape is the shape of a fluid at pos: full when the same fluid is
// above a fluid of amount 9, which azalea's fluid states never have.
func FluidShape(f FluidState, w *world.World, pos core.BlockPos) *VoxelShape {
	if f.Amount == 9 {
		if above, _ := fluidStateAt(w, pos.Up(1)); above.Kind == f.Kind {
			return BlockShape
		}
	}
	if f.Amount > 9 {
		return EmptyShape
	}
	return fluidShapes()[f.Amount]
}
