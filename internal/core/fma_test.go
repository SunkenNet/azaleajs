package core

import (
	"math"
	"testing"
)

// These inputs give a different result when a product and a sum are fused
// into one rounding, as Go may do on arm64, ppc64le, s390x and riscv64. Rust
// never fuses, so the expected values are the separately rounded ones.

func TestDotDoesNotFuse(t *testing.T) {
	x := 1 + math.Ldexp(1, -30)
	y := 1 + math.Ldexp(1, -31)
	want := math.Ldexp(1, -30)
	if got := (Vec3{x, y, 0}).Dot(Vec3{x, -y, 0}); got != want {
		t.Errorf("Dot = %x, want %x", got, want)
	}
	if got := (Vec3{y, x, 0}).Dot(Vec3{-y, x, 0}); got != want {
		t.Errorf("Dot swapped = %x, want %x", got, want)
	}
}

func TestLengthSquaredDoesNotFuse(t *testing.T) {
	a := 1 + math.Ldexp(1, -27)
	b := math.Float64frombits(0x3e43988e1409212e)
	want := 1 + math.Ldexp(1, -26)
	for _, v := range []Vec3{{a, b, 0}, {b, a, 0}, {a, 0, b}} {
		if got := v.LengthSquared(); got != want {
			t.Errorf("LengthSquared(%v) = %x, want %x", v, got, want)
		}
	}
	if got := (Vec3{a, 0, b}).HorizontalDistanceSquared(); got != want {
		t.Errorf("HorizontalDistanceSquared = %x, want %x", got, want)
	}
	if got, want := (Vec3{a, b, 0}).Normalize().X, a/math.Sqrt(want); got != want {
		t.Errorf("Normalize = %x, want %x", got, want)
	}
}

func TestCosDoesNotFuse(t *testing.T) {
	x := math.Float32frombits(0x403fa4ae)
	if got, want := Cos(x), sinTable()[47617]; got != want {
		t.Errorf("Cos(%v) = %x, want %x", x, got, want)
	}
}

func TestLerpDoesNotFuse(t *testing.T) {
	amount := math.Float64frombits(0x3fd5555555555555)
	a := math.Float64frombits(0x3fc5555555555555)
	b := math.Float64frombits(0x4008aaaaaaaaaaab)
	if got, want := Lerp(amount, a, b), math.Float64frombits(0x3ff238e38e38e38f); got != want {
		t.Errorf("Lerp = %x, want %x", got, want)
	}
}

func TestMulAddDoesNotFuse(t *testing.T) {
	from := Vec3{X: math.Float64frombits(0x3fd43b7543b7543b)}
	delta := Vec3{X: math.Float64frombits(0x3fe6e2856e2856e2)}
	scale := math.Float64frombits(0x3f8c71c71c71c71c)
	if got, want := from.Add(delta.Mul(scale)).X, math.Float64frombits(0x3fd4de31dc1c0150); got != want {
		t.Errorf("Add(Mul) = %x, want %x", got, want)
	}
}

func TestClipDoesNotFuse(t *testing.T) {
	box := AABB{Vec3{1, 0, 0}, Vec3{2, 1, 1}}
	from := Vec3{0.55, 0.1, 0.2}
	to := Vec3{2.71, 0.77, 0.93}
	got, ok := box.Clip(from, to)
	want := Vec3{1, math.Float64frombits(0x3fceaaaaaaaaaaaa), math.Float64frombits(0x3fd6888888888888)}
	if !ok || got != want {
		t.Errorf("Clip = %x %x %x (%v), want %x %x %x", got.X, got.Y, got.Z, ok, want.X, want.Y, want.Z)
	}
}
