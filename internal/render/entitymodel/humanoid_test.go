package entitymodel

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func zombieParts(t *testing.T) (*Model, humanoidParts) {
	t.Helper()
	model := Builtin()[ModelZombie]
	parts, ok := newHumanoidParts(model)
	if !ok {
		t.Fatal("zombie is not a humanoid")
	}
	return model, parts
}

func TestWalkPose(t *testing.T) {
	model, parts := zombieParts(t)
	transforms := newModelTransforms(model)
	state := newBipedState()
	state.pitch = -45
	state.limbAmplitude = 1
	parts.setAngles(transforms, &state)

	want := map[int]mgl32.Vec3{
		parts.head:     {-pi / 4, 0, 0},
		parts.rightArm: {-1, 0, 0},
		parts.leftArm:  {1, 0, 0},
		parts.rightLeg: {1.4, 0.005, 0.005},
		parts.leftLeg:  {-1.4, -0.005, -0.005},
		parts.body:     {0, 0, 0},
	}
	for id, rotation := range want {
		if got := transforms[id].Rotation; !nearVec3(got, rotation) {
			t.Errorf("part %d rotation %v, want %v", id, got, rotation)
		}
	}
	if transforms[parts.rightArm].Pivot != (mgl32.Vec3{-5, 2, 0}) {
		t.Errorf("right arm moved to %v", transforms[parts.rightArm].Pivot)
	}
	if model.DefaultTransforms[parts.head].Rotation != (mgl32.Vec3{}) {
		t.Error("setAngles changed the model's rest pose")
	}
}

func TestStandingStillIsTheRestPose(t *testing.T) {
	model, parts := zombieParts(t)
	transforms := newModelTransforms(model)
	state := newBipedState()
	parts.setAngles(transforms, &state)
	for _, id := range []int{parts.head, parts.body, parts.rightArm, parts.leftArm} {
		if transforms[id] != model.DefaultTransforms[id] {
			t.Errorf("part %d %+v", id, transforms[id])
		}
	}
}

func TestSneakingAndSwinging(t *testing.T) {
	model, parts := zombieParts(t)
	transforms := newModelTransforms(model)
	state := newBipedState()
	state.sneaking = true
	state.handSwingProgress = 0.5
	parts.setAngles(transforms, &state)

	bodyYaw := sin32(sqrt32(0.5)*pi*2) * 0.2
	if got := transforms[parts.body].Rotation; !nearVec3(got, mgl32.Vec3{0.5, bodyYaw, 0}) {
		t.Errorf("body %v", got)
	}
	if got := transforms[parts.head].Pivot; !nearVec3(got, mgl32.Vec3{0, 4.2, 0}) {
		t.Errorf("head pivot %v", got)
	}
	if got := transforms[parts.leftArm].Pivot; !nearVec3(got, mgl32.Vec3{cos32(bodyYaw) * 5, 5.2, -sin32(bodyYaw) * 5}) {
		t.Errorf("left arm pivot %v", got)
	}
	if got := transforms[parts.rightLeg].Pivot; !nearVec3(got, mgl32.Vec3{-1.9, 12, 4}) {
		t.Errorf("right leg pivot %v", got)
	}
}

func TestArmPoses(t *testing.T) {
	model, parts := zombieParts(t)
	transforms := newModelTransforms(model)
	state := newBipedState()
	state.pitch = 20
	state.relativeHeadYaw = 10
	state.rightArmPose = armPoseBowAndArrow
	state.leftArmPose = armPoseItem
	parts.setAngles(transforms, &state)

	headX, headY := toRadians(20), toRadians(10)
	if got := transforms[parts.rightArm].Rotation; !nearVec3(got, mgl32.Vec3{-pi/2 + headX, -0.1 + headY, 0}) {
		t.Errorf("bow arm %v", got)
	}
	if got := transforms[parts.leftArm].Rotation; !nearVec3(got, mgl32.Vec3{-pi / 10, 0, 0}) {
		t.Errorf("item arm %v", got)
	}
}

func TestWrapRadians(t *testing.T) {
	cases := map[float32]float32{0: 0, pi: -pi, -pi: -pi, 3 * pi / 2: -pi / 2, -3 * pi / 2: pi / 2}
	for in, want := range cases {
		if got := wrapRadians(in); !near(got, want) {
			t.Errorf("wrap(%v) = %v, want %v", in, got, want)
		}
	}
}
