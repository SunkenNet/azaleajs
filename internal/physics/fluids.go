package physics

import (
	"math"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
	"azaleajs/internal/world"
)

// updateInWaterStateAndDoFluidPushing measures the water and lava the body
// is in and lets their currents push it.
func updateInWaterStateAndDoFluidPushing(b *Body, w *world.World) {
	p := &b.Physics
	p.WaterFluidHeight = 0
	p.LavaFluidHeight = 0
	if updateFluidHeightAndDoFluidPushing(p, w, FluidWater, 0.014) {
		p.ResetFallDistance()
		p.WasTouchingWater = true
		p.ClearFire()
	} else {
		p.WasTouchingWater = false
	}
	lavaPush := 0.0023333333333333335
	if isFastLava(w) {
		lavaPush = 0.007
	}
	updateFluidHeightAndDoFluidPushing(p, w, FluidLava, lavaPush)
}

// isFastLava looks the world's name up as a dimension type, as azalea does,
// and checks for the fast lava attribute.
func isFastLava(w *world.World) bool {
	r := w.Registries()
	if r == nil {
		return false
	}
	dim, ok := r.DimensionType.Get(w.Name.Identifier)
	if !ok {
		return false
	}
	for _, e := range dim.Attributes {
		if e.Key == registry.EnvironmentAttributeGameplayFastLava {
			return true
		}
	}
	return false
}

func updateFluidHeightAndDoFluidPushing(p *Physics, w *world.World, checking FluidKind, pushFactor float64) bool {
	area := p.BoundingBox.DeflateAll(0.001)
	minX, minY, minZ := floorI32(area.Min.X), floorI32(area.Min.Y), floorI32(area.Min.Z)
	maxX, maxY, maxZ := ceilI32(area.Max.X), ceilI32(area.Max.Y), ceilI32(area.Max.Z)
	minHeightTouching := 0.0
	touching := false
	var push core.Vec3
	count := 0
	// A player's box spans at most 2x3x2 blocks; read them together.
	var buf [16]block.State
	states := buf[:0]
	width, height, depth := int(maxX-minX), int(maxY-minY), int(maxZ-minZ)
	if width > 0 && height > 0 && depth > 0 && width <= len(buf) && height <= len(buf) && depth <= len(buf) &&
		width*height*depth <= len(buf) {
		states = buf[:width*height*depth]
		w.Chunks.ReadBlocks(core.BlockPos{X: minX, Y: minY, Z: minZ}, core.BlockPos{X: maxX - 1, Y: maxY - 1, Z: maxZ - 1}, 0, states)
	}
	for x := minX; x < maxX; x++ {
		for y := minY; y < maxY; y++ {
			for z := minZ; z < maxZ; z++ {
				pos := core.BlockPos{X: x, Y: y, Z: z}
				var state block.State
				if len(states) > 0 {
					state = states[(int(z-minZ)*height+int(y-minY))*width+int(x-minX)]
				} else {
					state = blockStateAt(w, pos)
				}
				fluid := FluidOf(state)
				if fluid.Kind != checking {
					continue
				}
				fluidMaxY := float64(float32(y) + fluid.Height())
				if fluidMaxY < area.Min.Y {
					continue
				}
				touching = true
				minHeightTouching = maxF(fluidMaxY-area.Min.Y, minHeightTouching)
				flow := FluidFlow(fluid, w, pos)
				if minHeightTouching < 0.4 {
					flow = mulV(flow, minHeightTouching)
				}
				push = push.Add(flow)
				count++
			}
		}
	}
	if length(push) > 0 {
		push = push.Div(float64(count))
		velocity := p.Velocity
		push = mulV(push, pushFactor)
		minPush := 0.003
		minPushLength := float64(minPush * 1.5)
		if math.Abs(velocity.X) < minPush && math.Abs(velocity.Z) < minPush && length(push) < minPushLength {
			push = mulV(normalize(push), minPushLength)
		}
		p.Velocity = p.Velocity.Add(push)
	}
	if checking == FluidWater {
		p.WaterFluidHeight = minHeightTouching
	} else {
		p.LavaFluidHeight = minHeightTouching
	}
	return touching
}

// FluidFlow is the direction a fluid at pos flows in, as a unit vector.
func FluidFlow(fluid FluidState, w *world.World, pos core.BlockPos) core.Vec3 {
	xFlow, zFlow := 0.0, 0.0
	height := fluid.Height()
	for _, d := range core.HorizontalDirections {
		adjacentPos := pos.Offset(d)
		adjacentState := blockStateAt(w, adjacentPos)
		adjacent := FluidOf(adjacentState)
		if !fluid.AffectsFlow(adjacent) {
			continue
		}
		adjacentHeight := adjacent.Height()
		var difference float32
		if adjacentHeight == 0 {
			if !LegacyBlocksMotion(adjacentState) {
				below, _ := fluidStateAt(w, adjacentPos.Down(1))
				if fluid.AffectsFlow(below) {
					adjacentHeight = below.Height()
					if adjacentHeight > 0 {
						difference = height - (adjacentHeight - 0.8888889)
					}
				}
			}
		} else if adjacentHeight > 0 {
			difference = height - adjacentHeight
		}
		if difference != 0 {
			xFlow += float64(float32(d.X()) * difference)
			zFlow += float64(float32(d.Z()) * difference)
		}
	}
	// azalea's fluid states are never falling, so a falling fluid's pull
	// down beside solid faces never applies.
	return normalize(core.Vec3{X: xFlow, Z: zFlow})
}
