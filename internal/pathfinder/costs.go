package pathfinder

import "math"

// The costs are f32 values that Rust computes in f32 arithmetic, so they are
// variables computed here in float32, never untyped constants, which Go
// would evaluate exactly and round once.
var (
	WalkOneBlockCost    = float32(20) / float32(4.317)
	SprintOneBlockCost  = float32(20) / float32(5.612)
	WalkOffBlockCost    = float32(WalkOneBlockCost * 0.8)
	SprintMultiplier    = SprintOneBlockCost / WalkOneBlockCost
	JumpPenalty         = float32(2)
	EnterWaterPenalty   = float32(3)
	CenterAfterFallCost = WalkOneBlockCost - WalkOffBlockCost
	WalkOneInWaterCost  = float32(20) / float32(1.960)

	// CostHeuristic converts x and z distance to ticks for some heuristics.
	CostHeuristic = float32(3.563)

	// BlockBreakAdditionalPenalty breaks ties against mining.
	BlockBreakAdditionalPenalty = float32(2)

	Fall1_25BlocksCost = distanceToTicks(1.25)
	Fall0_25BlocksCost = distanceToTicks(0.25)
	JumpOneBlockCost   = Fall1_25BlocksCost - Fall0_25BlocksCost

	// FallNBlocksCost is the cost of falling n blocks, for n up to 4096.
	FallNBlocksCost = fallNBlocksCost()
)

// powi32 is compiler-builtins' powi, which Rust's f32::powi lowers to:
// exponentiation by squaring in f32.
func powi32(a float32, b int32) float32 {
	recip := b < 0
	n := uint32(b)
	if recip {
		n = uint32(-b)
	}
	mul := float32(1)
	for {
		if n&1 != 0 {
			mul = float32(mul * a)
		}
		n >>= 1
		if n == 0 {
			break
		}
		a = float32(a * a)
	}
	if recip {
		return 1 / mul
	}
	return mul
}

func fallVelocity(ticks uint32) float32 {
	return float32((powi32(0.98, int32(ticks)) - 1) * -3.92)
}

func distanceToTicks(distance float32) float32 {
	if distance == 0 {
		return 0
	}
	ticks := uint32(0)
	remaining := distance
	for {
		perTick := fallVelocity(ticks)
		if perTick >= remaining {
			return float32(ticks) + remaining/perTick
		}
		remaining -= perTick
		ticks++
	}
}

func fallNBlocksCost() *[4097]float32 {
	var costs [4097]float32
	last := 0
	current := float32(0)
	ticks := uint32(0)
	for {
		perTick := fallVelocity(ticks)
		blocks := saturatingUsize(current + perTick)
		if blocks > last {
			for n := last + 1; n <= blocks; n++ {
				if n == len(costs) {
					return &costs
				}
				costs[n] = float32(ticks) + (float32(n)-current)/perTick
			}
			last = blocks
		}
		current += perTick
		ticks++
	}
}

// saturatingUsize is Rust's `f as usize`.
func saturatingUsize(f float32) int {
	switch {
	case f != f || f <= 0:
		return 0
	case f >= math.MaxInt32:
		return math.MaxInt32
	}
	return int(f)
}

// fallCost is FALL_N_BLOCKS_COST.get(n), infinite past the table.
func fallCost(n uint32) float32 {
	if n < uint32(len(FallNBlocksCost)) {
		return FallNBlocksCost[n]
	}
	return float32(math.Inf(1))
}
