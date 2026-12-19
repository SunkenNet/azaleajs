package render

import (
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

func near(a, b float32) bool {
	return math.Abs(float64(a-b)) < 1e-4
}

func TestMinecraftRotationFacesSouthAtYawZero(t *testing.T) {
	var camera Camera
	camera.SetMinecraftRotation(0, 0)
	forward := camera.Forward()
	if !near(forward[0], 0) || !near(forward[1], 0) || !near(forward[2], 1) {
		t.Fatalf("yaw 0 forward = %v, want +z", forward)
	}
	camera.SetMinecraftRotation(90, 0)
	forward = camera.Forward()
	if !near(forward[0], -1) || !near(forward[2], 0) {
		t.Fatalf("yaw 90 forward = %v, want -x", forward)
	}
	camera.SetMinecraftRotation(0, 90)
	if forward := camera.Forward(); forward[1] > -0.99 {
		t.Fatalf("pitch 90 forward = %v, want almost straight down", forward)
	}
}

func clip(projection Projection, camera Camera, point mgl32.Vec3) mgl32.Vec3 {
	v := projection.Matrix().Mul4(camera.View()).Mul4x1(point.Vec4(1))
	return mgl32.Vec3{v[0] / v[3], v[1] / v[3], v[2] / v[3]}
}

func TestProjectionIsReverseZWithDownwardY(t *testing.T) {
	projection := NewProjection(1280, 720, 70, 0.1)
	camera := NewCamera(mgl32.Vec3{0, 0, 0}, 0, 0)

	atNear := clip(projection, camera, mgl32.Vec3{0.1, 0, 0})
	if !near(atNear[2], 1) {
		t.Fatalf("depth at the near plane = %v, want 1", atNear[2])
	}
	far := clip(projection, camera, mgl32.Vec3{1e6, 0, 0})
	if far[2] <= 0 || far[2] > 1e-6 {
		t.Fatalf("depth far away = %v, want just above 0", far[2])
	}
	above := clip(projection, camera, mgl32.Vec3{10, 1, 0})
	if above[1] >= 0 {
		t.Fatalf("a point above the camera has ndc y %v, want negative (top of the image)", above[1])
	}
	right := clip(projection, camera, mgl32.Vec3{10, 0, 1})
	if right[0] <= 0 {
		t.Fatalf("a point to the right has ndc x %v, want positive", right[0])
	}
}

func TestControllerMovesAndClampsPitch(t *testing.T) {
	camera := NewCamera(mgl32.Vec3{0, 0, 0}, 0, 0)
	controller := NewCameraController(10, 1)
	if !controller.ProcessKey(KeyW, true) || !controller.ProcessKey(KeySpace, true) {
		t.Fatal("W and space should move the camera")
	}
	if controller.ProcessKey(KeyF1, true) {
		t.Fatal("F1 should not move the camera")
	}
	controller.HandleMouse(0, -1e6)
	controller.Update(&camera, time.Second)
	if !near(camera.Position[0], 10) || !near(camera.Position[1], 10) {
		t.Fatalf("position = %v, want 10 forward and 10 up", camera.Position)
	}
	if !near(camera.Pitch, safeHalfPi) {
		t.Fatalf("pitch = %v, want clamped to %v", camera.Pitch, safeHalfPi)
	}

	controller.HandleScroll(1e6)
	if controller.Speed != 100 {
		t.Fatalf("speed = %v, want clamped to 100", controller.Speed)
	}
}
