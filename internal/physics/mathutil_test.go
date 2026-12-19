package physics

import (
	"hash/fnv"
	"math"
	"testing"
)

// azaleaSinTableHash is the FNV-1a hash of the bits of azalea's SIN table,
// little-endian. math.Sin is pure Go and may round differently where the
// compiler fuses its polynomial, so the table is checked on every platform.
const azaleaSinTableHash = 0x115b15b6ad9d2006

func TestMthSinTableMatchesAzalea(t *testing.T) {
	h := fnv.New64a()
	for _, v := range mthSinTable() {
		b := math.Float32bits(v)
		h.Write([]byte{byte(b), byte(b >> 8), byte(b >> 16), byte(b >> 24)})
	}
	if got := h.Sum64(); got != azaleaSinTableHash {
		t.Fatalf("sine table hash %#x, azalea's is %#x", got, uint64(azaleaSinTableHash))
	}
}

func TestMthSinCos(t *testing.T) {
	cases := []struct {
		x        float32
		sin, cos float32
	}{
		{0, 0, 1},
		{float32(math.Pi / 2), 1, mthSinTable()[32768]},
		// A cast that saturates to math.MinInt32 reads entry 0 either way.
		{-1e10, mthSinTable()[0], mthSinTable()[0]},
	}
	for _, c := range cases {
		if got := mthSin(c.x); got != c.sin {
			t.Errorf("sin(%v) = %v, want %v", c.x, got, c.sin)
		}
		if got := mthCos(c.x); got != c.cos {
			t.Errorf("cos(%v) = %v, want %v", c.x, got, c.cos)
		}
	}
}

func TestRustFloatSemantics(t *testing.T) {
	nan := math.NaN()
	if minF(nan, 1) != 1 || minF(1, nan) != 1 || maxF(nan, -1) != -1 || maxF(2, nan) != 2 {
		t.Error("min and max should ignore NaN")
	}
	if saturateI32(nan) != 0 || saturateI32(1e20) != math.MaxInt32 || saturateI32(-1e20) != math.MinInt32 {
		t.Error("float to int casts should saturate")
	}
	if floorI32(-0.5) != -1 || ceilI32(-0.5) != 0 || roundI32(2.5) != 3 || roundI32(-2.5) != -3 {
		t.Error("floor, ceil and round")
	}
	if signum(0) != 1 || signum(math.Copysign(0, -1)) != -1 || signum(-3) != -1 {
		t.Error("signum follows the sign bit")
	}
}
