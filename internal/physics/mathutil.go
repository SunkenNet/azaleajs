package physics

import (
	"math"
	"sync"

	"azaleajs/internal/core"
)

// These follow Rust's float semantics, which azalea relies on: min and max
// ignore a NaN operand and float-to-int casts saturate, with NaN as zero.

func minF(a, b float64) float64 {
	switch {
	case math.IsNaN(a):
		return b
	case math.IsNaN(b):
		return a
	case b < a:
		return b
	}
	return a
}

func maxF(a, b float64) float64 {
	switch {
	case math.IsNaN(a):
		return b
	case math.IsNaN(b):
		return a
	case b > a:
		return b
	}
	return a
}

func clampF(x, lo, hi float64) float64 {
	if x < lo {
		x = lo
	}
	if x > hi {
		x = hi
	}
	return x
}

func saturateI32(f float64) int32 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt32:
		return math.MaxInt32
	case f <= math.MinInt32:
		return math.MinInt32
	}
	return int32(f)
}

func floorI32(f float64) int32 { return saturateI32(math.Floor(f)) }

func ceilI32(f float64) int32 { return saturateI32(math.Ceil(f)) }

func roundI32(f float64) int32 { return saturateI32(math.Round(f)) }

func signum(f float64) float64 {
	if math.IsNaN(f) {
		return f
	}
	return math.Copysign(1, f)
}

// Go may fuse a multiply and an add into one rounding on arm64; an explicit
// conversion forces the product to round first, as Rust and Java do.

func mulV(v core.Vec3, k float64) core.Vec3 {
	return core.Vec3{X: float64(v.X * k), Y: float64(v.Y * k), Z: float64(v.Z * k)}
}

func minF32(a, b float32) float32 { return float32(minF(float64(a), float64(b))) }

func abs32(f float32) float32 { return float32(math.Abs(float64(f))) }

// sqrt32 is exact: a float32 square root taken in float64 rounds the same.
func sqrt32(f float32) float32 { return float32(math.Sqrt(float64(f))) }

// The vector lengths below are core.Vec3's, with each product rounded
// before the sum.

func lengthSquared(v core.Vec3) float64 {
	return float64(v.X*v.X) + float64(v.Y*v.Y) + float64(v.Z*v.Z)
}

func length(v core.Vec3) float64 { return math.Sqrt(lengthSquared(v)) }

func horizontalDistanceSquared(v core.Vec3) float64 { return float64(v.X*v.X) + float64(v.Z*v.Z) }

func horizontalDistance(v core.Vec3) float64 { return math.Sqrt(horizontalDistanceSquared(v)) }

func normalize(v core.Vec3) core.Vec3 {
	l := length(v)
	if l < 1e-5 {
		return core.Vec3{}
	}
	return core.Vec3{X: v.X / l, Y: v.Y / l, Z: v.Z / l}
}

func normalized2(v core.Vec2) core.Vec2 {
	l := length2(v)
	if l < 1e-4 {
		return core.Vec2{}
	}
	return core.Vec2{X: v.X / l, Y: v.Y / l}
}

// along is from + delta*t.
func along(from, delta core.Vec3, t float64) core.Vec3 {
	return core.Vec3{X: from.X + float64(delta.X*t), Y: from.Y + float64(delta.Y*t), Z: from.Z + float64(delta.Z*t)}
}

// mthSinTable is Mth's sine table. core has the same one, but core.Cos
// adds to a product that arm64 may fuse, so physics reads its own.
var mthSinTable = sync.OnceValue(func() *[65536]float32 {
	var table [65536]float32
	for i := range table {
		table[i] = float32(math.Sin(float64(float64(float64(i)*math.Pi)*2) / 65536))
	}
	return &table
})

func mthSin(x float32) float32 {
	return mthSinTable()[saturateI32(float64(float32(x*10430.378)))&0xffff]
}

func mthCos(x float32) float32 {
	return mthSinTable()[saturateI32(float64(float32(x*10430.378)+16384))&0xffff]
}
