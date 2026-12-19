package entitymodel

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// The helpers here reproduce glam 0.32's f32 formulas (operation order
// included) where mgl32 has no equivalent or computes it differently.

const pi = float32(math.Pi)

func sin32(x float32) float32 { return float32(math.Sin(float64(x))) }

func cos32(x float32) float32 { return float32(math.Cos(float64(x))) }

func exp32(x float32) float32 { return float32(math.Exp(float64(x))) }

func sqrt32(x float32) float32 { return float32(math.Sqrt(float64(x))) }

func mod32(x, y float32) float32 { return float32(math.Mod(float64(x), float64(y))) }

func clamp32(x, lo, hi float32) float32 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func toRadians(degrees float32) float32 { return degrees * (pi / 180) }

func length3(v mgl32.Vec3) float32 { return sqrt32(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

func distanceSquared(a, b mgl32.Vec3) float32 {
	d := a.Sub(b)
	return d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
}

func lerp3(a, b mgl32.Vec3, s float32) mgl32.Vec3 {
	return mgl32.Vec3{a[0]*(1-s) + b[0]*s, a[1]*(1-s) + b[1]*s, a[2]*(1-s) + b[2]*s}
}

// glam Quat::from_euler(EulerRot::ZYX, z, y, x): the rotation Rz(z) * Ry(y) * Rx(x).
func quatFromEulerZYX(z, y, x float32) mgl32.Quat {
	si, ci := sin32(z*0.5), cos32(z*0.5)
	sj, cj := sin32(y*0.5), cos32(y*0.5)
	sh, ch := sin32(x*0.5), cos32(x*0.5)
	cc, cs, sc, ss := ci*ch, ci*sh, si*ch, si*sh
	return mgl32.Quat{
		W: cj*cc + sj*ss,
		V: mgl32.Vec3{cj*cs - sj*sc, cj*ss + sj*cc, cj*sc - sj*cs},
	}
}

func quatAxes(q mgl32.Quat) (mgl32.Vec4, mgl32.Vec4, mgl32.Vec4) {
	x, y, z, w := q.V[0], q.V[1], q.V[2], q.W
	x2, y2, z2 := x+x, y+y, z+z
	xx, xy, xz := x*x2, x*y2, x*z2
	yy, yz, zz := y*y2, y*z2, z*z2
	wx, wy, wz := w*x2, w*y2, w*z2
	return mgl32.Vec4{1 - (yy + zz), xy + wz, xz - wy, 0},
		mgl32.Vec4{xy - wz, 1 - (xx + zz), yz + wx, 0},
		mgl32.Vec4{xz + wy, yz - wx, 1 - (xx + yy), 0}
}

func mat4FromQuat(q mgl32.Quat) mgl32.Mat4 {
	x, y, z := quatAxes(q)
	return mgl32.Mat4FromCols(x, y, z, mgl32.Vec4{0, 0, 0, 1})
}

// glam Mat4::from_scale_rotation_translation: translate * rotate * scale.
func scaleRotationTranslation(scale mgl32.Vec3, rotation mgl32.Quat, translation mgl32.Vec3) mgl32.Mat4 {
	x, y, z := quatAxes(rotation)
	return mgl32.Mat4FromCols(
		x.Mul(scale[0]),
		y.Mul(scale[1]),
		z.Mul(scale[2]),
		mgl32.Vec4{translation[0], translation[1], translation[2], 1},
	)
}

// glam Quat::from_rotation_arc: the shortest rotation taking unit vector from
// onto unit vector to, with a fixed axis for the 180 degree case.
func quatFromRotationArc(from, to mgl32.Vec3) mgl32.Quat {
	const oneMinusEps = 1 - 2*0x1p-23
	dot := from[0]*to[0] + from[1]*to[1] + from[2]*to[2]
	switch {
	case dot > oneMinusEps:
		return mgl32.QuatIdent()
	case dot < -oneMinusEps:
		axis := anyOrthonormalVector(from)
		s, c := sin32(pi*0.5), cos32(pi*0.5)
		return mgl32.Quat{W: c, V: mgl32.Vec3{axis[0] * s, axis[1] * s, axis[2] * s}}
	default:
		c := from.Cross(to)
		w := 1 + dot
		length := sqrt32(c[0]*c[0] + c[1]*c[1] + c[2]*c[2] + w*w)
		return mgl32.Quat{W: w / length, V: mgl32.Vec3{c[0] / length, c[1] / length, c[2] / length}}
	}
}

func anyOrthonormalVector(v mgl32.Vec3) mgl32.Vec3 {
	sign := float32(math.Copysign(1, float64(v[2])))
	a := -1 / (sign + v[2])
	b := v[0] * v[1] * a
	return mgl32.Vec3{b, sign + v[1]*v[1]*a, -v[1]}
}
