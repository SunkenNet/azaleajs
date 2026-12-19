package entitymodel

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

const tolerance = 1e-5

func near(a, b float32) bool {
	return math.Abs(float64(a-b)) <= tolerance*math.Max(1, math.Abs(float64(b)))
}

func nearVec3(a, b mgl32.Vec3) bool { return near(a[0], b[0]) && near(a[1], b[1]) && near(a[2], b[2]) }

func nearMat4(a, b mgl32.Mat4) bool {
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > tolerance {
			return false
		}
	}
	return true
}

func apply(m mgl32.Mat4, p mgl32.Vec3) mgl32.Vec3 {
	return m.Mul4x1(mgl32.Vec4{p[0], p[1], p[2], 1}).Vec3()
}

func TestRotateYMatchesGlam(t *testing.T) {
	m := mgl32.HomogRotate3DY(pi / 2)
	if got := apply(m, mgl32.Vec3{1, 0, 0}); !nearVec3(got, mgl32.Vec3{0, 0, -1}) {
		t.Errorf("x goes to %v", got)
	}
	if got := apply(m, mgl32.Vec3{0, 0, 1}); !nearVec3(got, mgl32.Vec3{1, 0, 0}) {
		t.Errorf("z goes to %v", got)
	}
	if m[2] >= 0 || m[8] <= 0 {
		t.Errorf("column-major layout %v", m)
	}
}

func TestToRadians(t *testing.T) {
	if toRadians(180) != pi || toRadians(-90) != -pi/2 {
		t.Errorf("%v %v", toRadians(180), toRadians(-90))
	}
}

func TestEulerIsZThenYThenX(t *testing.T) {
	q := quatFromEulerZYX(pi/2, 0, pi/2)
	// Rz * Rx: x first takes y to z, which z leaves alone
	if got := q.Rotate(mgl32.Vec3{0, 1, 0}); !nearVec3(got, mgl32.Vec3{0, 0, 1}) {
		t.Errorf("y goes to %v", got)
	}

	rng := rand.New(rand.NewPCG(1, 2))
	for range 100 {
		z, y, x := rng.Float32()*6-3, rng.Float32()*6-3, rng.Float32()*6-3
		want := mgl32.QuatRotate(z, mgl32.Vec3{0, 0, 1}).
			Mul(mgl32.QuatRotate(y, mgl32.Vec3{0, 1, 0})).
			Mul(mgl32.QuatRotate(x, mgl32.Vec3{1, 0, 0}))
		got := quatFromEulerZYX(z, y, x)
		if !near(got.W, want.W) || !nearVec3(got.V, want.V) {
			t.Fatalf("euler(%v, %v, %v) = %v, want %v", z, y, x, got, want)
		}
		if gm, wm := mat4FromQuat(got), want.Mat4(); !nearMat4(gm, wm) {
			t.Fatalf("matrix %v, want %v", gm, wm)
		}
	}
}

func TestTransformIsTranslateRotateScale(t *testing.T) {
	transform := Transform{Pivot: mgl32.Vec3{1, 2, 3}, Rotation: mgl32.Vec3{0, pi / 2, 0}, Scale: mgl32.Vec3{2, 1, 1}}
	if got := apply(transform.Mat4(), mgl32.Vec3{1, 0, 0}); !nearVec3(got, mgl32.Vec3{1, 2, 1}) {
		t.Errorf("got %v", got)
	}
	identity := Transform{Scale: mgl32.Vec3{1, 1, 1}}
	if !nearMat4(identity.Mat4(), mgl32.Ident4()) {
		t.Errorf("rest transform %v", identity.Mat4())
	}
}

func TestRotationArc(t *testing.T) {
	up := mgl32.Vec3{0, 1, 0}
	if q := quatFromRotationArc(up, up); q != mgl32.QuatIdent() {
		t.Errorf("same direction %v", q)
	}
	down := quatFromRotationArc(up, mgl32.Vec3{0, -1, 0})
	if !nearVec3(down.V, mgl32.Vec3{0, 0, -1}) || !near(down.W, 0) {
		t.Errorf("opposite direction %v", down)
	}
	for _, to := range []mgl32.Vec3{{1, 0, 0}, {0, 0, 1}, mgl32.Vec3{1, 1, 1}.Normalize(), mgl32.Vec3{-3, -1, 2}.Normalize()} {
		q := quatFromRotationArc(up, to)
		if got := q.Rotate(up); !nearVec3(got, to) {
			t.Errorf("up goes to %v, want %v", got, to)
		}
		if !near(q.Len(), 1) {
			t.Errorf("%v is not normalized", q)
		}
	}
}

func TestScaleRotationTranslation(t *testing.T) {
	q := quatFromEulerZYX(0.3, -1.1, 0.7)
	scale, translation := mgl32.Vec3{0.06, 2.5, 0.06}, mgl32.Vec3{4, 5, 6}
	want := mgl32.Translate3D(4, 5, 6).Mul4(q.Mat4()).Mul4(mgl32.Scale3D(0.06, 2.5, 0.06))
	if got := scaleRotationTranslation(scale, q, translation); !nearMat4(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPartMatricesChainParents(t *testing.T) {
	model := Builtin()[ModelPlayer]
	transforms := newModelTransforms(model)
	leftArm := model.Root.Children["left_arm"]
	transforms[leftArm.ID].Rotation = mgl32.Vec3{0.4, 0, 0}
	world := mgl32.Translate3D(10, 20, 30)
	matrices := transforms.appendMatrices([]mgl32.Mat4{mgl32.Scale3D(9, 9, 9)}, model, world)
	if len(matrices) != 1+len(model.DefaultTransforms) {
		t.Fatalf("%d matrices", len(matrices))
	}
	parts := matrices[1:]
	if !nearMat4(parts[model.Root.ID], world) {
		t.Errorf("root %v", parts[model.Root.ID])
	}
	wantArm := world.Mul4(mgl32.Translate3D(5, 2, 0)).Mul4(mgl32.HomogRotate3DX(0.4))
	if !nearMat4(parts[leftArm.ID], wantArm) {
		t.Errorf("left arm %v, want %v", parts[leftArm.ID], wantArm)
	}
	if sleeve := leftArm.Children["left_sleeve"]; !nearMat4(parts[sleeve.ID], wantArm) {
		t.Errorf("sleeve does not follow the arm")
	}
}
