package pathfinder

import (
	"azaleajs/internal/core"
	"azaleajs/internal/world"
)

// CanReachBlock reports whether a player standing at player can hit target
// within survival reach.
func CanReachBlock(w *world.World, player, target core.BlockPos) bool {
	eye := core.Vec3{X: float64(player.X) + 0.5, Y: float64(player.Y) + 1.53, Z: float64(player.Z) + 0.5}
	return PickBlock(DirectionLookingAt(eye, target.Center()), eye, w, 4.5).BlockPos == target
}
