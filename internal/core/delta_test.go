package core

import (
	"bytes"
	"math"
	"testing"

	"azaleajs/internal/buf"
)

var lpTestValues = []Vec3{
	{},
	{1.234, -5.678, 9.876},
	{10000000, -5000000, 9876543},
}

func TestLpVec3Roundtrip(t *testing.T) {
	closeEnough := func(a, b float64) bool { return a == b || math.Abs(a/b-1) < 0.01 }
	for _, v := range lpTestValues {
		v2 := LpVec3FromVec3(v).Vec3()
		if !closeEnough(v.X, v2.X) || !closeEnough(v.Y, v2.Y) || !closeEnough(v.Z, v2.Z) {
			t.Errorf("Original: %v, Roundtrip: %v", v, v2)
		}
	}
}

func TestEncodeDecodeLpVec3(t *testing.T) {
	for _, v := range lpTestValues {
		lp := LpVec3FromVec3(v)
		first := &buf.Writer{}
		WriteLpVec3(first, lp)
		r := buf.NewReader(first.B)
		decoded := ReadLpVec3(r)
		if decoded != lp || r.Done() != nil {
			t.Fatalf("%v: decoded %+v, want %+v", v, decoded, lp)
		}
		second := &buf.Writer{}
		WriteLpVec3(second, LpVec3FromVec3(decoded.Vec3()))
		if !bytes.Equal(first.B, second.B) {
			t.Fatalf("%v: % x then % x", v, first.B, second.B)
		}
	}
}

// The byte vectors are what vanilla's LpVec3.write puts on the wire.
func TestLpVec3Edges(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    Vec3
		bytes []byte
		out   Vec3
	}{
		{"zero is one byte", Vec3{}, []byte{0}, Vec3{}},
		{"below the threshold is zero", Vec3{3e-5, -3e-5, 0}, []byte{0}, Vec3{}},
		{"NaN is zero", Vec3{math.NaN(), 0, 0}, []byte{0}, Vec3{}},
		{"unit x", Vec3{1, 0, 0}, []byte{0xf1, 0xff, 0x7f, 0xfe, 0xff, 0xff}, Vec3{1, 0, 0}},
		{"divisor 3 still fits two bits", Vec3{0, 0, -3}, []byte{0xfb, 0xff, 0x00, 0x00, 0xff, 0xfd}, Vec3{0, 0, -3}},
		{"divisor 4 is extended", Vec3{4, 0, 0}, []byte{0xf4, 0xff, 0x7f, 0xfe, 0xff, 0xff, 0x01}, Vec3{4, 0, 0}},
	} {
		lp := LpVec3FromVec3(c.in)
		w := &buf.Writer{}
		WriteLpVec3(w, lp)
		if !bytes.Equal(w.B, c.bytes) {
			t.Errorf("%s: wrote % x, want % x", c.name, w.B, c.bytes)
		}
		if got := ReadLpVec3(buf.NewReader(c.bytes)).Vec3(); got != c.out {
			t.Errorf("%s: read %v, want %v", c.name, got, c.out)
		}
	}
}

func TestLpVec3Clamps(t *testing.T) {
	lp := LpVec3FromVec3(Vec3{math.Inf(1), -1e300, 0})
	if !lp.Extended() || lp.A&3 != 3 || lp.D != 4294967295 {
		t.Fatalf("%+v", lp)
	}
	if got := lp.Vec3(); got != (Vec3{lpVec3Max, -lpVec3Max, 0}) {
		t.Fatalf("got %v", got)
	}
	w := &buf.Writer{}
	WriteLpVec3(w, lp)
	r := buf.NewReader(w.B)
	if ReadLpVec3(r) != lp || r.Done() != nil || len(w.B) != 11 {
		t.Fatalf("round trip of % x", w.B)
	}
}

func TestPositionDelta8(t *testing.T) {
	d := PositionDelta8{4096, -2048, 1}
	if got := (Vec3{1, 1, 1}).WithDelta(d); got != (Vec3{2, 0.5, 1 + 1.0/4096}) {
		t.Fatalf("got %v", got)
	}
	w := &buf.Writer{}
	WritePositionDelta8(w, d)
	if ReadPositionDelta8(buf.NewReader(w.B)) != d || len(w.B) != 6 {
		t.Fatal("round trip")
	}
}
