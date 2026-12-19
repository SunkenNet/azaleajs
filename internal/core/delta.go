package core

import (
	"math"

	"azaleajs/internal/buf"
)

// PositionDelta8 is a movement of up to 8 blocks per axis in 1/4096ths of a
// block.
type PositionDelta8 struct{ XA, YA, ZA int16 }

func (d PositionDelta8) X() float64 { return float64(float64(d.XA) / 4096) }
func (d PositionDelta8) Y() float64 { return float64(float64(d.YA) / 4096) }
func (d PositionDelta8) Z() float64 { return float64(float64(d.ZA) / 4096) }

func (d PositionDelta8) Vec3() Vec3 { return Vec3{d.X(), d.Y(), d.Z()} }

func ReadPositionDelta8(r *buf.Reader) PositionDelta8 {
	return PositionDelta8{r.I16(), r.I16(), r.I16()}
}

func WritePositionDelta8(w *buf.Writer, d PositionDelta8) {
	w.I16(d.XA)
	w.I16(d.YA)
	w.I16(d.ZA)
}

// LpVec3 is vanilla's LpVec3, a velocity in 6 or more bytes: three 15-bit
// components scaled by a divisor. The low byte A holds the divisor's low two
// bits and, in bit 2, whether D carries its higher bits as a VarInt; A, B and
// the 32-bit C together hold the 48-bit packed value. A of 0 is the zero
// vector, written as that one byte.
type LpVec3 struct {
	A, B uint8
	C    uint32
	D    uint32
}

func (v LpVec3) IsZero() bool { return v.A == 0 }

// Extended reports whether the divisor did not fit in two bits.
func (v LpVec3) Extended() bool { return v.A&4 == 4 }

const lpVec3Max = 1.7179869183e10

// LpVec3FromVec3 packs v, losing precision.
func LpVec3FromVec3(v Vec3) LpVec3 {
	x, y, z := lpSanitize(v.X), lpSanitize(v.Y), lpSanitize(v.Z)
	biggest := math.Max(math.Max(math.Abs(x), math.Abs(y)), math.Abs(z))
	if biggest < 3.051944088384301e-5 {
		return LpVec3{}
	}
	divisor := CeilLong(biggest)
	extended := divisor&3 != divisor
	packedDivisor := uint64(divisor)
	if extended {
		packedDivisor = uint64(divisor)&3 | 4
	}
	scale := float64(divisor)
	packed := packedDivisor | lpPack(x/scale)<<3 | lpPack(y/scale)<<18 | lpPack(z/scale)<<33
	out := LpVec3{A: uint8(packed), B: uint8(packed >> 8), C: uint32(packed >> 16)}
	if extended {
		out.D = uint32(uint64(divisor) >> 2)
	}
	return out
}

// Vec3 unpacks the vector.
func (v LpVec3) Vec3() Vec3 {
	if v.A == 0 {
		return Vec3{}
	}
	packed := uint64(v.C)<<16 | uint64(v.B)<<8 | uint64(v.A)
	multiplier := uint64(v.A & 3)
	if v.Extended() {
		multiplier |= uint64(v.D) << 2
	}
	m := float64(multiplier)
	return Vec3{float64(lpUnpack(packed>>3) * m), float64(lpUnpack(packed>>18) * m), float64(lpUnpack(packed>>33) * m)}
}

func lpUnpack(v uint64) float64 { return float64(math.Min(float64(v&32767), 32766)*2)/32766 - 1 }

func lpPack(v float64) uint64 {
	return saturateUint64(math.Round(float64((float64(v*0.5) + 0.5) * 32766)))
}

func lpSanitize(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return math.Max(-lpVec3Max, math.Min(v, lpVec3Max))
}

func ReadLpVec3(r *buf.Reader) LpVec3 {
	a := r.U8()
	if a == 0 {
		return LpVec3{}
	}
	v := LpVec3{A: a, B: r.U8(), C: r.U32()}
	if v.Extended() {
		v.D = r.VarU32()
	}
	return v
}

func WriteLpVec3(w *buf.Writer, v LpVec3) {
	if v.A == 0 {
		w.U8(0)
		return
	}
	w.U8(v.A)
	w.U8(v.B)
	w.U32(v.C)
	if v.Extended() {
		w.VarU32(v.D)
	}
}
