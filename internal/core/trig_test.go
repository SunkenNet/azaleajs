package core

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"testing"
)

type trigCase struct {
	name    string
	inputs  func(r *rand.Rand) (float64, float64)
	compute func(y, x float64) float64
}

// uniformTrigInput avoids rand's NormFloat64, whose own arithmetic fuses.
func uniformTrigInput(r *rand.Rand, limit float64) float64 {
	return float64(r.Float64()*(2*limit)) - limit
}

var trigCases = []trigCase{
	{"cos of a pitch", func(r *rand.Rand) (float64, float64) {
		return float64(float32(float32(uniformTrigInput(r, 90)) * float32(math.Pi/180))), 0
	}, func(x, _ float64) float64 { return PortableCos(x) }},
	{"cos", func(r *rand.Rand) (float64, float64) { return uniformTrigInput(r, 300), 0 },
		func(x, _ float64) float64 { return PortableCos(x) }},
	{"atan2", func(r *rand.Rand) (float64, float64) { return uniformTrigInput(r, 30), uniformTrigInput(r, 30) },
		PortableAtan2},
}

const trigSamples = 1 << 18

// TestPortableTrigGolden pins the results to the ones amd64's standard
// library gives, so that an architecture that fuses fails here.
func TestPortableTrigGolden(t *testing.T) {
	want := map[string]uint64{
		"cos of a pitch": 0xbca0f396ae649974,
		"cos":            0xd053c10140025c81,
		"atan2":          0xcaf0dfe03c04cec2,
	}
	for _, c := range trigCases {
		r := rand.New(rand.NewPCG(1, 2))
		h := fnv.New64a()
		for range trigSamples {
			a, b := c.inputs(r)
			h.Write(binary.LittleEndian.AppendUint64(nil, math.Float64bits(c.compute(a, b))))
		}
		if got := h.Sum64(); got != want[c.name] {
			t.Errorf("%s: results hash to %#x, want %#x", c.name, got, want[c.name])
		}
	}
}

func TestPortableTrigSpecialCases(t *testing.T) {
	inf := math.Inf(1)
	for _, x := range []float64{0, math.Copysign(0, -1), inf, -inf, math.NaN(), 1 << 29, 1e300, -1e300} {
		if got, want := PortableCos(x), math.Cos(x); math.Float64bits(got) != math.Float64bits(want) && !(math.IsNaN(got) && math.IsNaN(want)) {
			t.Errorf("PortableCos(%v) = %v, want %v", x, got, want)
		}
	}
	values := []float64{0, math.Copysign(0, -1), 1, -1, inf, -inf, math.NaN()}
	for _, y := range values {
		for _, x := range values {
			got, want := PortableAtan2(y, x), math.Atan2(y, x)
			if math.Float64bits(got) != math.Float64bits(want) && !(math.IsNaN(got) && math.IsNaN(want)) {
				t.Errorf("PortableAtan2(%v, %v) = %v, want %v", y, x, got, want)
			}
		}
	}
}
