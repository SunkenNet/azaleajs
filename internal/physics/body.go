package physics

import (
	"maps"

	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/registry"
)

// Physics is azalea's Physics component: the entity's motion and what the
// last move ran into.
type Physics struct {
	Velocity    core.Vec3
	OldPosition core.Vec3

	XAcceleration, YAcceleration, ZAcceleration float32

	OnGround, LastOnGround bool

	// NoJumpDelay counts down the ticks until a held jump key jumps again.
	NoJumpDelay uint32

	// BoundingBox is refreshed from the position before and after each
	// tick's movement, not during it, as azalea's systems do.
	BoundingBox core.AABB

	HasImpulse bool

	HorizontalCollision, MinorHorizontalCollision, VerticalCollision bool

	WaterFluidHeight, LavaFluidHeight float64
	WasTouchingWater                  bool

	FallDistance       float64
	RemainingFireTicks int32
}

func NewPhysics(d Dimensions, pos core.Vec3) Physics {
	return Physics{OldPosition: pos, BoundingBox: d.BoundingBox(pos)}
}

// SetOnGround also moves the previous value to LastOnGround.
func (p *Physics) SetOnGround(onGround bool) {
	p.LastOnGround = p.OnGround
	p.OnGround = onGround
}

func (p *Physics) IsInWater() bool { return p.WasTouchingWater }

func (p *Physics) IsInLava() bool { return p.LavaFluidHeight > 0 }

func (p *Physics) ResetFallDistance() { p.FallDistance = 0 }

func (p *Physics) ClearFire() { p.RemainingFireTicks = 0 }

// Dimensions is an entity's size and eye height.
type Dimensions struct {
	Width, Height, EyeHeight float32
	Fixed                    bool
}

// DimensionsOf is the standing size of an entity kind.
func DimensionsOf(kind registry.EntityKind) Dimensions {
	d := kind.Dimensions()
	return Dimensions{Width: d.Width, Height: d.Height, EyeHeight: d.EyeHeight, Fixed: d.Fixed}
}

// CalculateDimensions is the size of an entity kind in a pose.
func CalculateDimensions(kind registry.EntityKind, pose entity.Pose) Dimensions {
	player := kind == registry.EntityKindPlayer
	switch {
	case pose == entity.PoseSleeping:
		return Dimensions{Width: 0.2, Height: 0.2, EyeHeight: 0.2, Fixed: true}
	case player && (pose == entity.PoseFallFlying || pose == entity.PoseSwimming || pose == entity.PoseSpinAttack):
		return Dimensions{Width: 0.6, Height: 0.6, EyeHeight: 0.4}
	case player && pose == entity.PoseCrouching:
		return Dimensions{Width: 0.6, Height: 1.5, EyeHeight: 1.27}
	case player && pose == entity.PoseDying:
		return Dimensions{Width: 0.2, Height: 1.2, EyeHeight: 1.62}
	}
	return DimensionsOf(kind)
}

// BoundingBox is the box of an entity of this size standing at pos.
func (d Dimensions) BoundingBox(pos core.Vec3) core.AABB {
	radius := float64(d.Width / 2)
	height := float64(d.Height)
	return core.AABB{
		Min: core.Vec3{X: pos.X - radius, Y: pos.Y, Z: pos.Z - radius},
		Max: core.Vec3{X: pos.X + radius, Y: pos.Y + height, Z: pos.Z + radius},
	}
}

// AttributeModifier changes an attribute; modifiers with the same ID replace
// each other.
type AttributeModifier struct {
	ID        string
	Amount    float64
	Operation core.AttributeModifierOperation
}

// AttributeInstance is an attribute's base value and modifiers.
type AttributeInstance struct {
	Base      float64
	modifiers []AttributeModifier
}

func NewAttributeInstance(base float64) AttributeInstance { return AttributeInstance{Base: base} }

// Calculate applies the modifiers in the order they were added. azalea keeps
// them in a hash map, whose order varies between runs; insertion order is
// the deterministic choice, and only matters when modifiers of different
// operations are mixed.
func (a *AttributeInstance) Calculate() float64 {
	total := a.Base
	for _, m := range a.modifiers {
		switch m.Operation {
		case core.AddValue:
			total += m.Amount
		case core.AddMultipliedBase:
			total += float64(m.Amount * a.Base)
		case core.AddMultipliedTotal:
			total = float64(total * (1 + m.Amount))
		}
	}
	return total
}

func (a *AttributeInstance) Modifiers() []AttributeModifier {
	return append([]AttributeModifier(nil), a.modifiers...)
}

func (a *AttributeInstance) find(id string) int {
	for i, m := range a.modifiers {
		if m.ID == id {
			return i
		}
	}
	return -1
}

// Insert adds or replaces the modifier with its ID and returns the one it
// replaced.
func (a *AttributeInstance) Insert(m AttributeModifier) (AttributeModifier, bool) {
	if i := a.find(m.ID); i >= 0 {
		previous := a.modifiers[i]
		a.modifiers[i] = m
		return previous, true
	}
	a.modifiers = append(a.modifiers, m)
	return AttributeModifier{}, false
}

// TryInsert adds the modifier unless one with its ID is present.
func (a *AttributeInstance) TryInsert(m AttributeModifier) bool {
	if a.find(m.ID) >= 0 {
		return false
	}
	a.modifiers = append(a.modifiers, m)
	return true
}

// Remove takes out the modifier with the ID and returns it.
func (a *AttributeInstance) Remove(id string) (AttributeModifier, bool) {
	i := a.find(id)
	if i < 0 {
		return AttributeModifier{}, false
	}
	removed := a.modifiers[i]
	a.modifiers = append(a.modifiers[:i:i], a.modifiers[i+1:]...)
	return removed, true
}

// Attributes are the attributes azalea tracks.
type Attributes struct {
	MovementSpeed           AttributeInstance
	SneakingSpeed           AttributeInstance
	AttackSpeed             AttributeInstance
	WaterMovementEfficiency AttributeInstance
	MiningEfficiency        AttributeInstance
	BlockBreakSpeed         AttributeInstance
	BlockInteractionRange   AttributeInstance
	EntityInteractionRange  AttributeInstance
	StepHeight              AttributeInstance
}

// NewAttributes has azalea's defaults, which are the player's for every
// entity kind.
func NewAttributes() Attributes {
	return Attributes{
		MovementSpeed:           NewAttributeInstance(float64(float32(0.1))),
		SneakingSpeed:           NewAttributeInstance(0.3),
		AttackSpeed:             NewAttributeInstance(4.0),
		WaterMovementEfficiency: NewAttributeInstance(0),
		MiningEfficiency:        NewAttributeInstance(0),
		BlockBreakSpeed:         NewAttributeInstance(1.0),
		BlockInteractionRange:   NewAttributeInstance(4.5),
		EntityInteractionRange:  NewAttributeInstance(3.0),
		StepHeight:              NewAttributeInstance(0.6),
	}
}

// Get is the instance for an attribute azalea tracks.
func (a *Attributes) Get(attribute registry.Attribute) (*AttributeInstance, bool) {
	switch attribute {
	case registry.AttributeMovementSpeed:
		return &a.MovementSpeed, true
	case registry.AttributeSneakingSpeed:
		return &a.SneakingSpeed, true
	case registry.AttributeAttackSpeed:
		return &a.AttackSpeed, true
	case registry.AttributeWaterMovementEfficiency:
		return &a.WaterMovementEfficiency, true
	case registry.AttributeMiningEfficiency:
		return &a.MiningEfficiency, true
	case registry.AttributeBlockInteractionRange:
		return &a.BlockInteractionRange, true
	case registry.AttributeEntityInteractionRange:
		return &a.EntityInteractionRange, true
	case registry.AttributeStepHeight:
		return &a.StepHeight, true
	case registry.AttributeBlockBreakSpeed:
		return &a.BlockBreakSpeed, true
	}
	return nil, false
}

func (a Attributes) clone() Attributes {
	for _, inst := range []*AttributeInstance{
		&a.MovementSpeed, &a.SneakingSpeed, &a.AttackSpeed, &a.WaterMovementEfficiency,
		&a.MiningEfficiency, &a.BlockBreakSpeed, &a.BlockInteractionRange, &a.EntityInteractionRange, &a.StepHeight,
	} {
		inst.modifiers = append([]AttributeModifier(nil), inst.modifiers...)
	}
	return a
}

func SprintingModifier() AttributeModifier {
	return AttributeModifier{ID: "minecraft:sprinting", Amount: float64(float32(0.3)), Operation: core.AddMultipliedTotal}
}

// WalkDirection is a direction a player can walk in, including none.
type WalkDirection uint8

const (
	WalkNone WalkDirection = iota
	WalkForward
	WalkBackward
	WalkLeft
	WalkRight
	WalkForwardRight
	WalkForwardLeft
	WalkBackwardRight
	WalkBackwardLeft
)

// SprintDirection is a direction a player can sprint in.
type SprintDirection uint8

const (
	SprintForward SprintDirection = iota
	SprintForwardRight
	SprintForwardLeft
)

func (d SprintDirection) Walk() WalkDirection {
	return [3]WalkDirection{WalkForward, WalkForwardRight, WalkForwardLeft}[d]
}

// DirectionStates is a WalkDirection as one flag per key.
type DirectionStates struct{ Forward, Backward, Left, Right bool }

var walkStates = [...]DirectionStates{
	WalkForward:       {Forward: true},
	WalkBackward:      {Backward: true},
	WalkLeft:          {Left: true},
	WalkRight:         {Right: true},
	WalkForwardRight:  {Forward: true, Right: true},
	WalkForwardLeft:   {Forward: true, Left: true},
	WalkBackwardRight: {Backward: true, Right: true},
	WalkBackwardLeft:  {Backward: true, Left: true},
}

func (d WalkDirection) States() DirectionStates {
	if int(d) < len(walkStates) {
		return walkStates[d]
	}
	return DirectionStates{}
}

// WalkDirection converts back. azalea drops the backward cases here, so
// backward alone gives none and backward with a side gives that side; kept
// as azalea has it.
func (s DirectionStates) WalkDirection() WalkDirection {
	left := s.Left && !s.Right
	right := s.Right && !s.Left
	if s.Forward && !s.Backward {
		switch {
		case right:
			return WalkForwardRight
		case left:
			return WalkForwardLeft
		}
		return WalkForward
	}
	switch {
	case right:
		return WalkRight
	case left:
		return WalkLeft
	}
	return WalkNone
}

func (d WalkDirection) Forward() bool  { return d.States().Forward }
func (d WalkDirection) Backward() bool { return d.States().Backward }
func (d WalkDirection) Left() bool     { return d.States().Left }
func (d WalkDirection) Right() bool    { return d.States().Right }

func (d WalkDirection) Opposite() WalkDirection {
	return [9]WalkDirection{
		WalkNone, WalkBackward, WalkForward, WalkRight, WalkLeft,
		WalkBackwardLeft, WalkBackwardRight, WalkForwardLeft, WalkForwardRight,
	}[d]
}

// MovementState is azalea's ClientMovementState: what the player is trying
// to do.
type MovementState struct {
	PositionRemainder uint32
	WasSprinting      bool
	TryingToSprint    bool
	TryingToCrouch    bool
	MoveDirection     WalkDirection
	MoveVector        core.Vec2
}

// PlayerInput is the serverbound player input packet's key flags.
type PlayerInput struct {
	Forward, Backward, Left, Right, Jump, Shift, Sprint bool
}

// Hunger is the local player's food bar.
type Hunger struct {
	Food       uint32
	Saturation float32
}

func (h Hunger) IsEnoughToSprint() bool { return h.Food >= 6 }

// Player holds the components only a local player has. A field left nil
// stands for a component the entity lacks, which azalea's systems treat as
// it does: no Hunger means enough food to sprint, no LastSentInput means no
// keys were sent, and no LastSentLook means position packets are not sent,
// as in azalea's pathfinder simulation.
type Player struct {
	Movement   MovementState
	Sprinting  bool
	Crouching  bool
	Pose       entity.Pose
	FallFlying bool
	Swimming   bool
	Sleeping   bool
	Flying     bool
	GameMode   core.GameMode

	// CanGlide reports an equipped glider that azalea would let the player
	// start gliding with: in its slot and not about to break.
	CanGlide bool

	Hunger        *Hunger
	LastSentInput *PlayerInput
	LastSentLook  *core.LookDirection
}

// Body is one entity's components that the physics systems read and write.
// A nil Player is an entity without a local player's components, such as
// the bare entities in azalea's physics tests: it falls and collides but
// does not walk, jump or update its pose.
type Body struct {
	Kind             registry.EntityKind
	Position         core.Vec3
	LastSentPosition core.Vec3
	Physics          Physics
	Look             core.LookDirection
	Dimensions       Dimensions
	Attributes       Attributes
	// Effects maps active effects to their amplifiers.
	Effects     map[registry.MobEffect]int32
	Jumping     bool
	OnClimbable bool

	InLoadedChunk bool
	ClientLoaded  bool

	Player *Player
}

// NewEntity is a bare entity as azalea's EntityBundle spawns it, marked as
// loaded so physics runs on it.
func NewEntity(kind registry.EntityKind, pos core.Vec3) *Body {
	d := DimensionsOf(kind)
	return &Body{
		Kind:             kind,
		Position:         pos,
		LastSentPosition: pos,
		Physics:          NewPhysics(d, pos),
		Dimensions:       d,
		Attributes:       NewAttributes(),
		Effects:          map[registry.MobEffect]int32{},
		ClientLoaded:     true,
	}
}

// NewPlayer is a local player as azalea's pathfinder simulation spawns it:
// standing, in survival, not yet loaded.
func NewPlayer(pos core.Vec3) *Body {
	b := NewEntity(registry.EntityKindPlayer, pos)
	b.ClientLoaded = false
	b.Player = &Player{Pose: entity.PoseStanding, GameMode: core.Survival}
	return b
}

// Clone is a deep copy, for simulating ahead without touching the body.
func (b *Body) Clone() *Body {
	c := *b
	c.Attributes = b.Attributes.clone()
	c.Effects = make(map[registry.MobEffect]int32, len(b.Effects))
	maps.Copy(c.Effects, b.Effects)
	if b.Player != nil {
		p := *b.Player
		p.Hunger = clonePtr(p.Hunger)
		p.LastSentInput = clonePtr(p.LastSentInput)
		p.LastSentLook = clonePtr(p.LastSentLook)
		c.Player = &p
	}
	return &c
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

// Walk is azalea's StartWalkEvent: walk in a direction and stop sprinting.
func (b *Body) Walk(d WalkDirection) {
	if b.Player == nil {
		return
	}
	b.Player.Movement.MoveDirection = d
	b.Player.Movement.TryingToSprint = false
	setSprinting(false, b.Player, &b.Attributes)
}

// Sprint is azalea's StartSprintEvent: walk in a direction and try to
// sprint.
func (b *Body) Sprint(d SprintDirection) {
	if b.Player == nil {
		return
	}
	b.Player.Movement.MoveDirection = d.Walk()
	b.Player.Movement.TryingToSprint = true
}

// SetCrouching sets whether the player tries to sneak.
func (b *Body) SetCrouching(crouching bool) {
	if b.Player != nil {
		b.Player.Movement.TryingToCrouch = crouching
	}
}

// Knockback is a server velocity change: SetVelocity replaces the velocity,
// AddVelocity adds to it.
type Knockback interface{ apply(*Physics) }

type SetVelocity struct{ Velocity core.Vec3 }

type AddVelocity struct{ Velocity core.Vec3 }

func (k SetVelocity) apply(p *Physics) { p.Velocity = k.Velocity }

func (k AddVelocity) apply(p *Physics) { p.Velocity = p.Velocity.Add(k.Velocity) }

// ApplyKnockback is azalea's KnockbackEvent observer.
func (b *Body) ApplyKnockback(k Knockback) { k.apply(&b.Physics) }

func setSprinting(sprinting bool, p *Player, a *Attributes) {
	p.Sprinting = sprinting
	if sprinting {
		a.MovementSpeed.TryInsert(SprintingModifier())
	} else {
		a.MovementSpeed.Remove(SprintingModifier().ID)
	}
}
