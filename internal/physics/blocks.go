package physics

import (
	"slices"
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

// Block shapes come from package block's tables, extracted from the 26.4.1
// jar, in place of azalea's generated blocks.rs. Each table shape is built
// as azalea's codegen builds it: the first box, then Or with each next box.
var tableShapes = sync.OnceValue(func() []*VoxelShape {
	out := make([]*VoxelShape, block.ShapeCount())
	for i := range out {
		out[i] = shapeFromBoxes(block.Shape(i).Boxes())
	}
	return out
})

func shapeFromBoxes(boxes []block.AABB) *VoxelShape {
	if len(boxes) == 0 {
		return EmptyShape
	}
	s := BoxShape(boxes[0].MinX, boxes[0].MinY, boxes[0].MinZ, boxes[0].MaxX, boxes[0].MaxY, boxes[0].MaxZ)
	for _, b := range boxes[1:] {
		s = Or(s, BoxShape(b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ))
	}
	return s
}

func tableShape(sh block.Shape) *VoxelShape {
	shapes := tableShapes()
	if int(sh) >= len(shapes) {
		return BlockShape
	}
	return shapes[sh]
}

// BaseCollisionShape is the state's collision shape before its random
// offset. Scaffolding, powder snow and the other shapes that depend on the
// entity are their entity-less shapes, as azalea has them.
func BaseCollisionShape(s block.State) *VoxelShape { return tableShape(s.CollisionShape()) }

// BaseOutlineShape is the state's outline shape before its random offset.
func BaseOutlineShape(s block.State) *VoxelShape {
	if shape, ok := bakedOutlines()[s]; ok {
		return shape
	}
	return tableShape(s.OutlineShape())
}

// azalea's generated outline shapes for these plants carry the largest
// random offset, extracted at a position that has it; the random offset at
// the block's real position then moves them again.
var bakedOutlineKinds = []registry.BlockKind{
	registry.BlockKindShortGrass, registry.BlockKindFern, registry.BlockKindShortDryGrass,
	registry.BlockKindTallDryGrass, registry.BlockKindTallSeagrass, registry.BlockKindSunflower,
	registry.BlockKindLilac, registry.BlockKindRoseBush, registry.BlockKindPeony,
	registry.BlockKindTallGrass, registry.BlockKindLargeFern, registry.BlockKindPitcherPlant,
	registry.BlockKindWarpedRoots, registry.BlockKindNetherSprouts, registry.BlockKindCrimsonRoots,
	registry.BlockKindSmallDripleaf, registry.BlockKindHangingRoots,
}

var bakedOutlines = sync.OnceValue(func() map[block.State]*VoxelShape {
	out := map[block.State]*VoxelShape{}
	for id := range block.StateCount {
		s := block.State(id)
		if !slices.Contains(bakedOutlineKinds, s.Block()) {
			continue
		}
		dy := 0.0
		if b := s.Behavior(); b.Offset == block.OffsetXYZ {
			dy = float64(b.MaxVerticalOffset)
		}
		boxes := s.OutlineShape().Boxes()
		moved := make([]block.AABB, len(boxes))
		for i, b := range boxes {
			moved[i] = block.AABB{
				MinX: b.MinX + 0.25, MinY: b.MinY + dy, MinZ: b.MinZ + 0.25,
				MaxX: b.MaxX + 0.25, MaxY: b.MaxY + dy, MaxZ: b.MaxZ + 0.25,
			}
		}
		out[s] = shapeFromBoxes(moved)
	}
	return out
})

// CollisionShape is the state's collision shape at pos, with the random
// offset of plants and the like applied.
func CollisionShape(s block.State, pos core.BlockPos) *VoxelShape {
	return applyShapeOffset(s, pos, BaseCollisionShape(s))
}

// OutlineShape is the state's outline shape at pos.
func OutlineShape(s block.State, pos core.BlockPos) *VoxelShape {
	return applyShapeOffset(s, pos, BaseOutlineShape(s))
}

func applyShapeOffset(s block.State, pos core.BlockPos, shape *VoxelShape) *VoxelShape {
	if shape == EmptyShape {
		return shape
	}
	behavior := s.Behavior()
	if behavior.Offset == block.OffsetNone {
		return shape
	}
	kind := s.Block()
	// azalea hard-codes the offset limits instead of reading them per block.
	maxHorizontal := 0.25
	if kind == registry.BlockKindPointedDripstone {
		maxHorizontal = 2.0 / 16.0
	}
	// azalea's offset table marks every offset block XZ, even those the
	// game offsets on all three axes (short grass, ferns, small dripleaf).
	return shape.Move(offsetForPos(pos.WithY(0), maxHorizontal))
}

func offsetForPos(pos core.BlockPos, maxHorizontal float64) core.Vec3 {
	seed := core.GetSeed(pos)
	x := float64((float64(float32(seed&15)/15) - 0.5) * 0.5)
	z := float64((float64(float32((seed>>8)&15)/15) - 0.5) * 0.5)
	return core.Vec3{X: clampF(x, -maxHorizontal, maxHorizontal), Z: clampF(z, -maxHorizontal, maxHorizontal)}
}

// FluidKind is the kind of fluid in a block, without the flowing variants.
type FluidKind uint8

const (
	FluidEmpty FluidKind = iota
	FluidWater
	FluidLava
)

// FluidState is a block's fluid as azalea reads it, which differs from the
// game: a falling fluid (level 8 and up) has amount 0, so it counts as
// empty, and none is marked falling.
type FluidState struct {
	Kind   FluidKind
	Amount uint8
}

func (f FluidState) Height() float32 { return float32(f.Amount) / 9 }

func (f FluidState) IsEmpty() bool { return f.Amount == 0 }

func (f FluidState) AffectsFlow(o FluidState) bool { return o.Amount == 0 || f.IsSameKind(o) }

func (f FluidState) IsSameKind(o FluidState) bool {
	return o.Kind == f.Kind || f.Amount == 0 && o.Amount == 0
}

var fluidTable = sync.OnceValue(func() []FluidState {
	out := make([]FluidState, block.StateCount)
	for i := range out {
		out[i] = computeFluid(block.State(i))
	}
	return out
})

func computeFluid(s block.State) FluidState {
	kind := s.Block()
	if p, ok := block.PropertyOf(kind, "waterlogged"); ok {
		if v, _ := s.Bool(p); v {
			return FluidState{Kind: FluidWater, Amount: 8}
		}
	}
	level := func() uint8 {
		p, _ := block.PropertyOf(kind, "level")
		v, _ := s.Int(p)
		return uint8(max(8-v, 0))
	}
	switch kind {
	case registry.BlockKindWater:
		return FluidState{Kind: FluidWater, Amount: level()}
	case registry.BlockKindLava:
		return FluidState{Kind: FluidLava, Amount: level()}
	case registry.BlockKindBubbleColumn, registry.BlockKindSeagrass, registry.BlockKindTallSeagrass,
		registry.BlockKindKelp, registry.BlockKindKelpPlant:
		return FluidState{Kind: FluidWater, Amount: 8}
	}
	return FluidState{}
}

// FluidOf is the fluid in a block state.
func FluidOf(s block.State) FluidState {
	if !s.Valid() {
		return FluidState{}
	}
	return fluidTable()[s]
}

// LegacyBlocksMotion is the deprecated "blocks motion" test that fluids use
// to decide whether they flow down beside a block.
func LegacyBlocksMotion(s block.State) bool {
	if s == 0 {
		return false
	}
	kind := s.Block()
	return LegacyCalculateSolid(s) && kind != registry.BlockKindCobweb && kind != registry.BlockKindBambooSapling
}

// LegacyCalculateSolid is BlockState.isSolid: forced by the block's
// properties, else whether its collision shape is large enough. The game
// sizes scaffolding by its empty-context collision shape, which is empty;
// azalea sizes its base shape, which is solid.
func LegacyCalculateSolid(s block.State) bool {
	return s.Flags().Has(block.FlagSolid) || s.Block() == registry.BlockKindScaffolding
}

// Block tags azalea reads, as its registry has them for 26.4.1; package
// registry does not carry tags yet.
var (
	tagClimbable = []registry.BlockKind{
		registry.BlockKindLadder, registry.BlockKindVine, registry.BlockKindScaffolding,
		registry.BlockKindWeepingVines, registry.BlockKindWeepingVinesPlant,
		registry.BlockKindTwistingVines, registry.BlockKindTwistingVinesPlant,
		registry.BlockKindCaveVines, registry.BlockKindCaveVinesPlant,
	}
	tagTrapdoors = []registry.BlockKind{
		registry.BlockKindOakTrapdoor, registry.BlockKindSpruceTrapdoor, registry.BlockKindBirchTrapdoor,
		registry.BlockKindJungleTrapdoor, registry.BlockKindAcaciaTrapdoor, registry.BlockKindCherryTrapdoor,
		registry.BlockKindDarkOakTrapdoor, registry.BlockKindPaleOakTrapdoor, registry.BlockKindMangroveTrapdoor,
		registry.BlockKindPoplarTrapdoor, registry.BlockKindBambooTrapdoor, registry.BlockKindIronTrapdoor,
		registry.BlockKindCrimsonTrapdoor, registry.BlockKindWarpedTrapdoor, registry.BlockKindCopperTrapdoor,
		registry.BlockKindExposedCopperTrapdoor, registry.BlockKindWeatheredCopperTrapdoor,
		registry.BlockKindOxidizedCopperTrapdoor, registry.BlockKindWaxedCopperTrapdoor,
		registry.BlockKindWaxedExposedCopperTrapdoor, registry.BlockKindWaxedWeatheredCopperTrapdoor,
		registry.BlockKindWaxedOxidizedCopperTrapdoor,
	}
	tagFallDamageResetting = []registry.BlockKind{
		registry.BlockKindCobweb, registry.BlockKindLadder, registry.BlockKindVine, registry.BlockKindScaffolding,
		registry.BlockKindSweetBerryBush, registry.BlockKindWeepingVines, registry.BlockKindWeepingVinesPlant,
		registry.BlockKindTwistingVines, registry.BlockKindTwistingVinesPlant,
		registry.BlockKindCaveVines, registry.BlockKindCaveVinesPlant,
	}
)
