//go:build amd64 && !amd64.v3

package core

import (
	"math"
	"math/rand/v2"
	"testing"
)

// TestPortableTrigMatchesStandardLibrary checks the copies against the
// standard library where it does not fuse.
func TestPortableTrigMatchesStandardLibrary(t *testing.T) {
	standard := map[string]func(y, x float64) float64{
		"cos of a pitch": func(x, _ float64) float64 { return math.Cos(x) },
		"cos":            func(x, _ float64) float64 { return math.Cos(x) },
		"atan2":          math.Atan2,
	}
	for _, c := range trigCases {
		r := rand.New(rand.NewPCG(3, 4))
		for range 1 << 21 {
			a, b := c.inputs(r)
			if got, want := c.compute(a, b), standard[c.name](a, b); math.Float64bits(got) != math.Float64bits(want) {
				t.Fatalf("%s(%v, %v) = %v, standard library %v", c.name, a, b, got, want)
			}
		}
	}
}
