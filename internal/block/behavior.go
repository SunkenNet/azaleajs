package block

import "azaleajs/internal/registry"

type OffsetType uint8

const (
	OffsetNone OffsetType = iota
	OffsetXZ
	OffsetXYZ
)

// Behavior is what BlockBehaviour.Properties sets for a block. The offset
// fields describe the random per-position shift of plants and the like;
// shapes in this package are the unshifted ones.
type Behavior struct {
	DestroyTime           float32
	ExplosionResistance   float32
	Friction              float32
	SpeedFactor           float32
	JumpFactor            float32
	BounceRestitution     float32
	FallDistanceReduction float32
	HasCollision          bool
	DynamicShape          bool
	Offset                OffsetType
	MaxHorizontalOffset   float32
	MaxVerticalOffset     float32
}

type Flags uint16

func (f Flags) Has(flag Flags) bool { return f&flag != 0 }

type FluidState struct {
	Kind    registry.Fluid
	Amount  uint8
	Falling bool
}

func (f FluidState) IsEmpty() bool { return f.Kind == registry.FluidEmpty }

// IsSource reports a full, still fluid: amount 8 and not falling.
func (f FluidState) IsSource() bool {
	return f.Amount == 8 && !f.Falling && (f.Kind == registry.FluidWater || f.Kind == registry.FluidLava)
}

type AABB struct {
	MinX, MinY, MinZ float64
	MaxX, MaxY, MaxZ float64
}

// Shape is a deduplicated list of boxes in block-local coordinates.
type Shape uint16

const (
	ShapeEmpty Shape = 0
	ShapeFull  Shape = 1
)

// stateKind is what a state has beyond its block: light packs emission and
// dampening as nibbles, fluid packs the fluid id, falling bit and amount.
type stateKind struct {
	collision Shape
	outline   Shape
	flags     Flags
	light     uint8
	fluid     uint8
}

var (
	stateKindOf [StateCount]uint16
	shapeList   [len(shapeStarts) - 1][]AABB
)

func init() {
	for k := range blockInfos {
		info := &blockInfos[k]
		at := info.first
		for i := blockStateKindRuns[k]; at < info.first+info.count; i += 2 {
			for range stateKindRuns[i] {
				stateKindOf[at] = stateKindRuns[i+1]
				at++
			}
		}
	}
	boxes := make([]AABB, len(shapeParts))
	for i, b := range shapeParts {
		boxes[i] = shapeBoxes[b]
	}
	for i := range shapeList {
		shapeList[i] = boxes[shapeStarts[i]:shapeStarts[i+1]:shapeStarts[i+1]]
	}
}

func BehaviorOf(k registry.BlockKind) Behavior {
	if !k.Valid() {
		return behaviors[blockBehaviors[registry.BlockKindAir]]
	}
	return behaviors[blockBehaviors[k]]
}

// Item is the block's item, or air for blocks without one.
func Item(k registry.BlockKind) registry.ItemKind {
	if !k.Valid() {
		return registry.ItemKindAir
	}
	return blockItems[k]
}

func (s State) Behavior() Behavior { return BehaviorOf(s.Block()) }

var invalidKind = stateKind{collision: ShapeFull, outline: ShapeFull}

func (s State) kind() *stateKind {
	if s >= StateCount {
		return &invalidKind
	}
	return &stateKinds[stateKindOf[s]]
}

func (s State) Flags() Flags { return s.kind().flags }

func (s State) IsAir() bool { return s.Flags().Has(FlagAir) }

func (s State) LightEmission() uint8 { return s.kind().light >> 4 }

func (s State) LightDampening() uint8 { return s.kind().light & 15 }

func (s State) Fluid() FluidState {
	packed := s.kind().fluid
	return FluidState{Kind: registry.Fluid(packed >> 5), Amount: packed & 15, Falling: packed&16 != 0}
}

// CollisionShape is the shape entities collide with, before the block's
// random offset. Scaffolding and powder snow depend on the entity in game;
// this is their shape for an entity-less context. Unknown states are full.
func (s State) CollisionShape() Shape { return s.kind().collision }

// OutlineShape is the shape used for picking blocks, before the random offset.
func (s State) OutlineShape() Shape { return s.kind().outline }

func (s State) IsCollisionEmpty() bool { return s.CollisionShape() == ShapeEmpty }

func (s State) IsCollisionFull() bool { return s.CollisionShape() == ShapeFull }

// Boxes lists the shape's boxes. Do not modify it.
func (sh Shape) Boxes() []AABB {
	if int(sh) >= len(shapeList) {
		return nil
	}
	return shapeList[sh]
}

func ShapeCount() int { return len(shapeList) }
