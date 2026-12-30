package entity

import (
	"math"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// FluidKind is the kind of fluid, without flowing or still, as azalea's
// FluidKind.
type FluidKind uint8

const (
	FluidEmpty FluidKind = iota
	FluidWater
	FluidLava
)

// FluidKindOf folds flowing and still fluids together.
func FluidKindOf(f registry.Fluid) FluidKind {
	switch f {
	case registry.FluidWater:
		return FluidWater
	case registry.FluidLava:
		return FluidLava
	}
	return FluidEmpty
}

// Physics is azalea's Physics component: what movement simulation reads and
// writes each tick.
type Physics struct {
	// Velocity is the delta movement; about -0.0784 in Y on the ground, from
	// gravity.
	Velocity      core.Vec3
	VecDeltaCodec VecDeltaCodec
	// OldPosition is the position before this tick's movement.
	OldPosition core.Vec3

	XAcceleration, YAcceleration, ZAcceleration float32

	OnGround     bool
	LastOnGround bool

	// NoJumpDelay is the ticks until a held jump key jumps again.
	NoJumpDelay uint32

	BoundingBox core.AABB
	HasImpulse  bool

	HorizontalCollision      bool
	MinorHorizontalCollision bool
	VerticalCollision        bool

	WaterFluidHeight float64
	LavaFluidHeight  float64
	WasTouchingWater bool

	FallDistance       float64
	RemainingFireTicks int32
}

func NewPhysics(d Dimensions, pos core.Vec3) Physics {
	return Physics{
		VecDeltaCodec: NewVecDeltaCodec(pos),
		OldPosition:   pos,
		BoundingBox:   d.BoundingBox(pos),
	}
}

// SetOnGround moves the current value to LastOnGround.
func (p *Physics) SetOnGround(onGround bool) {
	p.LastOnGround = p.OnGround
	p.OnGround = onGround
}

func (p *Physics) ResetFallDistance() { p.FallDistance = 0 }

func (p *Physics) ClearFire() { p.RemainingFireTicks = 0 }

func (p *Physics) IsInWater() bool { return p.WasTouchingWater }

func (p *Physics) IsInLava() bool { return p.LavaFluidHeight > 0 }

// Entity is every component azalea's EntityBundle and plugins give an
// entity, as one struct. A Store owns entities; bots read and change them
// through it.
type Entity struct {
	Handle      world.Entity
	Kind        registry.EntityKind
	MinecraftID core.MinecraftEntityID
	UUID        core.UUID
	WorldName   world.WorldName

	Position         core.Vec3
	LastSentPosition core.Vec3
	// ChunkPos is the chunk the world's index has the entity in.
	ChunkPos core.ChunkPos

	Physics    Physics
	Look       core.LookDirection
	Dimensions Dimensions
	Attributes Attributes
	Effects    ActiveEffects
	Metadata   Metadata
	// MetadataChanges counts the packets applied to Metadata, for whoever
	// keeps a copy of what it says. Health and Pose also change without one.
	MetadataChanges uint32
	// Changes counts every Store.Update of the entity: while it stays the same,
	// so does all of the entity.
	Changes uint64

	Jumping       bool
	Crouching     bool
	FluidOnEyes   FluidKind
	OnClimbable   bool
	InLoadedChunk bool
	// Dead is set once health drops to 0; an entity is never revived.
	Dead bool
	// Local marks a bot's own entity, which other bots never update and
	// which LoadedBy does not unload.
	Local bool
	// LoadedBy is the bots that have the entity loaded; when the last one
	// unloads it, it leaves the store.
	LoadedBy map[world.Entity]struct{}
}

// New is azalea's EntityBundle::new with the kind's default metadata.
// Attributes are the kind's own defaults (azalea gives every entity a
// player's).
func New(uuid core.UUID, id core.MinecraftEntityID, pos core.Vec3, kind registry.EntityKind, worldName world.WorldName) *Entity {
	d := DimensionsOf(kind)
	return &Entity{
		Kind:             kind,
		MinecraftID:      id,
		UUID:             uuid,
		WorldName:        worldName,
		Position:         pos,
		LastSentPosition: pos,
		ChunkPos:         pos.ChunkPos(),
		Physics:          NewPhysics(d, pos),
		Dimensions:       d,
		Attributes:       NewAttributes(kind),
		Effects:          ActiveEffects{},
		Metadata:         NewMetadata(kind),
		LoadedBy:         map[world.Entity]struct{}{},
	}
}

// Pose is the entity's metadata pose.
func (e *Entity) Pose() Pose { return e.Metadata.AsEntity().Pose }

// Health is a living entity's health.
func (e *Entity) Health() (float32, bool) {
	l, ok := LivingOf(e.Metadata)
	if !ok {
		return 0, false
	}
	return l.Health, true
}

// EyeHeight is the eye's offset from the position.
func (e *Entity) EyeHeight() float64 { return float64(e.Dimensions.EyeHeight) }

// EyePosition is where the entity looks from.
func (e *Entity) EyePosition() core.Vec3 { return e.Position.Up(e.EyeHeight()) }

// BlockPos is the block the position is in.
func (e *Entity) BlockPos() core.BlockPos { return e.Position.BlockPos() }

// SetPosition moves the entity and its bounding box, and moves it between
// chunks in the world's index when w is given.
func (e *Entity) SetPosition(pos core.Vec3, w *world.World) {
	e.Position = pos
	e.UpdateBoundingBox()
	e.UpdateChunkPos(w)
}

// UpdateChunkPos is azalea's update_entity_chunk_positions for one entity.
func (e *Entity) UpdateChunkPos(w *world.World) {
	next := e.Position.ChunkPos()
	if next == e.ChunkPos {
		return
	}
	if w != nil {
		w.MoveEntity(e.Handle, e.ChunkPos, next)
	}
	e.ChunkPos = next
}

// UpdateDead is azalea's add_dead: health at or below 0 marks the entity
// dead.
func (e *Entity) UpdateDead() {
	if h, ok := e.Health(); ok && h <= 0 {
		e.Dead = true
	}
}

// UpdateDimensions is azalea's update_dimensions and update_bounding_box.
func (e *Entity) UpdateDimensions() {
	e.Dimensions = CalculateDimensions(e.Kind, e.Pose())
	e.UpdateBoundingBox()
}

func (e *Entity) UpdateBoundingBox() { e.Physics.BoundingBox = e.Dimensions.BoundingBox(e.Position) }

// UpdateCrouching is azalea's update_crouching: another bot's or a
// server player's crouching is its pose.
func (e *Entity) UpdateCrouching() {
	if e.Local || e.Kind != registry.EntityKindPlayer {
		return
	}
	e.Crouching = e.Pose() == PoseCrouching
}

// ClampLook is azalea's clamp_look_direction.
func (e *Entity) ClampLook() { e.Look = e.Look.Clamped() }

// AfterMetadata runs what follows a metadata change in azalea's systems:
// death, dimensions from the pose, and crouching.
func (e *Entity) AfterMetadata() {
	e.UpdateDead()
	e.UpdateDimensions()
	e.UpdateCrouching()
}

// ApplyMetadata applies a set_entity_data packet's items.
func (e *Entity) ApplyMetadata(items MetadataItems) error {
	err := ApplyMetadata(e.Metadata, items)
	e.MetadataChanges++
	e.AfterMetadata()
	return err
}

// AddEffect is azalea's handle_add_effect: the effect becomes active and
// its attribute modifier, at the effect's amplifier, goes on the attribute
// it modifies when the entity has that attribute.
func (e *Entity) AddEffect(effect registry.MobEffect, d MobEffectData) {
	if e.Effects == nil {
		e.Effects = ActiveEffects{}
	}
	e.Effects[effect] = d
	if attr, template, ok := AttributeModifierForEffect(effect); ok {
		if inst, ok := e.Attributes.Get(attr); ok {
			inst.Insert(template.Create(d.Amplifier))
		}
	}
}

// RemoveEffects is azalea's handle_remove_effects.
func (e *Entity) RemoveEffects(effects ...registry.MobEffect) {
	for _, effect := range effects {
		delete(e.Effects, effect)
		if attr, template, ok := AttributeModifierForEffect(effect); ok {
			if inst, ok := e.Attributes.Get(attr); ok {
				inst.Remove(template.Create(0).ID)
			}
		}
	}
}

// Move applies a move_entity packet: a position delta from the delta
// codec's base, a new look, and on_ground. A nil delta or look leaves that
// part alone.
func (e *Entity) Move(delta *core.PositionDelta8, look *core.LookDirection, onGround bool, w *world.World) {
	if delta != nil {
		next := e.Physics.VecDeltaCodec.Decode(*delta)
		e.Physics.VecDeltaCodec.SetBase(next)
		if next != e.Position {
			e.SetPosition(next, w)
		}
	}
	if look != nil {
		e.Look = *look
	}
	e.Physics.SetOnGround(onGround)
}

// Teleport applies a teleport_entity packet. The position before it becomes
// the old position, as azalea sets it.
func (e *Entity) Teleport(change core.PositionMoveRotation, relative core.RelativeMovements, w *world.World) {
	old := e.Position
	pos, look, velocity := relative.Apply(change, e.Position, e.Look, e.Physics.Velocity)
	e.Look = look
	e.Physics.Velocity = velocity
	e.SetPosition(pos, w)
	e.Physics.OldPosition = old
}

// SyncPosition applies an entity_position_sync packet. The delta codec
// takes the new base even for a bot's own entity, whose position the
// client decides.
func (e *Entity) SyncPosition(pos core.Vec3, look core.LookDirection, onGround bool, w *world.World) {
	e.Physics.VecDeltaCodec.SetBase(pos)
	if e.Local {
		return
	}
	e.Physics.SetOnGround(onGround)
	if pos != e.Position {
		e.SetPosition(pos, w)
	}
	e.Look = look
}

// UpdateFluidOnEyes is azalea's update_fluid_on_eyes for a living entity:
// the fluid at the eyes, counting the fluid's height in its block.
func (e *Entity) UpdateFluidOnEyes(w *world.World) {
	if _, ok := LivingOf(e.Metadata); !ok || w == nil {
		return
	}
	eyeY := e.Position.Y + e.EyeHeight() - 0.1111111119389534
	pos := e.Position.WithY(eyeY).BlockPos()
	fluid, _ := w.GetFluidState(pos)
	cutoff := float64(float32(pos.Y) + float32(fluid.Amount)/9)
	if cutoff > eyeY {
		e.FluidOnEyes = FluidKindOf(fluid.Kind)
	} else {
		e.FluidOnEyes = FluidEmpty
	}
}

// UpdateInLoadedChunk is azalea's update_in_loaded_chunk.
func (e *Entity) UpdateInLoadedChunk(w *world.World) {
	e.InLoadedChunk = w != nil && w.Chunks.Get(e.Position.ChunkPos()) != nil
}

// UpdateOnClimbable is azalea's update_on_climbable, for a bot's own
// entity: on a climbable block, or an open trapdoor over a ladder facing the
// same way. Spectators never climb.
func (e *Entity) UpdateOnClimbable(w *world.World, mode core.GameMode, tags BlockTags) {
	if mode == core.Spectator || w == nil {
		return
	}
	e.OnClimbable = IsClimbable(w, e.BlockPos(), tags)
}

// IsClimbable reports whether an entity at pos climbs.
func IsClimbable(w *world.World, pos core.BlockPos, tags BlockTags) bool {
	if tags == nil {
		tags = VanillaBlockTags
	}
	state, _ := w.GetBlockState(pos)
	kind := state.Block()
	if tags.Contains(core.MinecraftID("climbable"), kind) {
		return true
	}
	return tags.Contains(core.MinecraftID("trapdoors"), kind) && IsTrapdoorUsableAsLadder(w, state, pos)
}

// IsTrapdoorUsableAsLadder reports whether an open trapdoor sits on a
// ladder that faces the way it does.
func IsTrapdoorUsableAsLadder(w *world.World, state block.State, pos core.BlockPos) bool {
	if open, ok := boolProperty(state, "open"); !ok || !open {
		return false
	}
	below, _ := w.GetBlockState(pos.Down(1))
	if below.Block() != registry.BlockKindLadder {
		return false
	}
	ladderFacing, ok1 := propertyValue(below, "facing")
	trapdoorFacing, ok2 := propertyValue(state, "facing")
	return ok1 && ok2 && ladderFacing == trapdoorFacing
}

func boolProperty(s block.State, name string) (bool, bool) {
	p, ok := block.PropertyOf(s.Block(), name)
	if !ok {
		return false, false
	}
	return s.Bool(p)
}

func propertyValue(s block.State, name string) (string, bool) {
	p, ok := block.PropertyOf(s.Block(), name)
	if !ok {
		return "", false
	}
	return s.ValueName(p)
}

// OnPosLegacy is the block a little below the entity's feet.
func OnPosLegacy(pos core.Vec3) core.BlockPos { return OnPos(0.2, pos) }

// OnPos is azalea's on_pos: the block offset below the position. azalea
// leaves out the game's step down onto fences, walls and gates under air (a
// TODO there), and so does this.
func OnPos(offset float32, pos core.Vec3) core.BlockPos {
	return core.BlockPos{
		X: int32(math.Floor(pos.X)),
		Y: int32(math.Floor(pos.Y - float64(offset))),
		Z: int32(math.Floor(pos.Z)),
	}
}

// InputVector is the velocity that moving with acceleration at speed adds,
// turned to the look's yaw (Entity.getInputVector).
func InputVector(look core.LookDirection, speed float32, acceleration core.Vec3) core.Vec3 {
	distance := acceleration.LengthSquared()
	if distance < 1.0e-7 {
		return core.Vec3{}
	}
	if distance > 1 {
		acceleration = acceleration.Normalize()
	}
	acceleration = acceleration.Scale(float64(speed))
	yRot := core.Sin(float32(look.YRot * float32(math.Pi/180)))
	xRot := core.Cos(float32(look.YRot * float32(math.Pi/180)))
	return core.Vec3{
		X: float64(acceleration.X*float64(xRot)) - float64(acceleration.Z*float64(yRot)),
		Y: acceleration.Y,
		Z: float64(acceleration.Z*float64(xRot)) + float64(acceleration.X*float64(yRot)),
	}
}

// MoveRelative adds InputVector to the velocity.
func MoveRelative(p *Physics, look core.LookDirection, speed float32, acceleration core.Vec3) {
	p.Velocity = p.Velocity.Add(InputVector(look, speed, acceleration))
}

// ViewVector is the unit vector the look points along.
func ViewVector(look core.LookDirection) core.Vec3 {
	xRot := float32(look.XRot * 0.017453292)
	yRot := float32(-look.YRot * 0.017453292)
	yCos := core.Cos(yRot)
	ySin := core.Sin(yRot)
	xCos := core.Cos(xRot)
	xSin := core.Sin(xRot)
	return core.Vec3{X: float64(ySin * xCos), Y: float64(-xSin), Z: float64(yCos * xCos)}
}
