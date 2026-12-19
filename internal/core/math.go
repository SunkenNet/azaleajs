package core

import (
	"math"
	"math/bits"
	"sync"
)

const Epsilon = 1.0e-7

var sinTable = sync.OnceValue(func() *[65536]float32 {
	var table [65536]float32
	for i := range table {
		table[i] = float32(math.Sin(float64(float64(float64(i)*math.Pi)*2) / 65536))
	}
	return &table
})

// Sin is Mth.sin, a sine read from a 65536-entry table.
func Sin(x float32) float32 {
	return sinTable()[saturateInt32(float64(x*10430.378))&0xffff]
}

// Cos is Mth.cos, a cosine read from Sin's table.
func Cos(x float32) float32 {
	return sinTable()[saturateInt32(float64(float32(x*10430.378)+16384))&0xffff]
}

type integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// BinarySearch is the smallest value in [lo, hi] for which predicate holds,
// assuming it holds for every value after that; hi when it holds for none.
func BinarySearch[T integer](lo, hi T, predicate func(T) bool) T {
	diff := hi - lo
	for diff > 0 {
		mid := diff / 2
		if predicate(lo + mid) {
			diff = mid
		} else {
			lo = lo + mid + 1
			diff = diff - (mid + 1)
		}
	}
	return lo
}

func Lcm(a, b uint32) uint64 {
	return uint64(a) * uint64(b/Gcd(a, b))
}

func Gcd(a, b uint32) uint32 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func Lerp[T ~float32 | ~float64](amount, a, b T) T { return a + T(float64(amount*(b-a))) }

func CeilLog2(x uint32) uint32 {
	if x == 0 {
		return 0
	}
	return 32 - uint32(bits.LeadingZeros32(x-1))
}

// Fract is x minus its floor, computed as Mth.frac does.
func Fract(x float64) float64 {
	whole := float64(SaturateInt64(x))
	floor := whole
	if x < whole {
		floor = whole - 1
	}
	return x - floor
}

// ToRadians uses Java's constant so that results match it bit for bit.
func ToRadians(degrees float64) float64 { return float64(degrees * 0.017453292519943295) }

// Sign is -1, 0 or 1 by the sign of num, and NaN for NaN.
func Sign(num float64) float64 {
	switch {
	case num == 0:
		return 0
	case math.IsNaN(num):
		return num
	}
	return math.Copysign(1, num)
}

func SignAsInt(num float64) int32 {
	switch {
	case num == 0 || math.IsNaN(num):
		return 0
	case num < 0:
		return -1
	}
	return 1
}

// CeilLong is Mth.lceil.
func CeilLong(x float64) int64 {
	whole := SaturateInt64(x)
	if x > float64(whole) {
		return whole + 1
	}
	return whole
}

func Equal(a, b float64) bool { return math.Abs(b-a) < 1.0e-5 }

// GetSeed is Mth.getSeed, the hash vanilla uses for per-block randomness.
func GetSeed(pos BlockPos) int64 {
	seed := int64(pos.X*3129871) ^ int64(pos.Z)*116129781 ^ int64(pos.Y)
	seed = seed*seed*42317861 + seed*11
	return seed >> 16
}

// SaturateInt64 is Rust's float-to-integer `as`: truncation toward zero,
// clamped to the range, NaN as zero. Go leaves out-of-range conversions
// undefined.
func SaturateInt64(f float64) int64 {
	switch {
	case math.IsNaN(f):
		return 0
	case f >= 9223372036854775807:
		return math.MaxInt64
	case f <= -9223372036854775808:
		return math.MinInt64
	}
	return int64(f)
}

func saturateInt32(f float64) int32 {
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

func saturateUint8(f float64) uint8 {
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f >= math.MaxUint8:
		return math.MaxUint8
	}
	return uint8(f)
}

func saturateUint64(f float64) uint64 {
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f >= 18446744073709551615:
		return math.MaxUint64
	}
	return uint64(f)
}

// floorInt32 is Rust's f64::floor() as i32.
func floorInt32(f float64) int32 { return saturateInt32(math.Floor(f)) }
