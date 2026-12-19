package render

import (
	"math"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

const safeHalfPi = math.Pi/2 - 0.0001

// Camera is a free camera; Yaw and Pitch are radians, yaw 0 looking along +x.
type Camera struct {
	Position mgl32.Vec3
	Yaw      float32
	Pitch    float32
}

func NewCamera(position mgl32.Vec3, yawDegrees, pitchDegrees float32) Camera {
	return Camera{Position: position, Yaw: mgl32.DegToRad(yawDegrees), Pitch: mgl32.DegToRad(pitchDegrees)}
}

// SetMinecraftRotation points the camera like a Minecraft entity: yaw 0 is south (+z), positive pitch looks down.
func (c *Camera) SetMinecraftRotation(yaw, pitch float32) {
	c.Yaw = mgl32.DegToRad(yaw + 90)
	c.Pitch = mgl32.DegToRad(min(max(-pitch, -89.9), 89.9))
}

func (c *Camera) Forward() mgl32.Vec3 {
	sinPitch, cosPitch := sinCos(c.Pitch)
	sinYaw, cosYaw := sinCos(c.Yaw)
	return mgl32.Vec3{cosPitch * cosYaw, sinPitch, cosPitch * sinYaw}.Normalize()
}

func (c *Camera) View() mgl32.Mat4 {
	return lookToRH(c.Position, c.Forward(), mgl32.Vec3{0, 1, 0})
}

// lookToRH is glam's Mat4::look_to_rh.
func lookToRH(eye, direction, up mgl32.Vec3) mgl32.Mat4 {
	f := direction.Normalize()
	s := f.Cross(up).Normalize()
	u := s.Cross(f)
	return mgl32.Mat4{
		s[0], u[0], -f[0], 0,
		s[1], u[1], -f[1], 0,
		s[2], u[2], -f[2], 0,
		-eye.Dot(s), -eye.Dot(u), eye.Dot(f), 1,
	}
}

// Projection is a reverse-Z perspective with an infinite far plane and Vulkan's downward y.
type Projection struct {
	Aspect float32
	FovY   float32
	ZNear  float32
}

func NewProjection(width, height uint32, fovYDegrees, zNear float32) Projection {
	return Projection{Aspect: float32(width) / float32(height), FovY: mgl32.DegToRad(fovYDegrees), ZNear: zNear}
}

func (p *Projection) Resize(width, height uint32) {
	p.Aspect = float32(width) / float32(height)
}

// Matrix is glam's Mat4::perspective_infinite_reverse_rh with the y axis flipped.
func (p Projection) Matrix() mgl32.Mat4 {
	f := float32(1 / math.Tan(0.5*float64(p.FovY)))
	return mgl32.Mat4{
		f / p.Aspect, 0, 0, 0,
		0, -f, 0, 0,
		0, 0, 0, -1,
		0, 0, p.ZNear, 0,
	}
}

// CameraController flies the free camera: WASD or arrows, space and shift, the mouse, the wheel for speed.
type CameraController struct {
	left, right, forward, backward, up, down float32
	rotateHorizontal, rotateVertical         float32
	Speed                                    float32
	Sensitivity                              float32
}

func NewCameraController(speed, sensitivity float32) CameraController {
	return CameraController{Speed: speed, Sensitivity: sensitivity}
}

// ProcessKey reports whether the key moves the camera.
func (c *CameraController) ProcessKey(key Key, pressed bool) bool {
	var amount float32
	if pressed {
		amount = 1
	}
	switch key {
	case KeyW, KeyUp:
		c.forward = amount
	case KeyS, KeyDown:
		c.backward = amount
	case KeyA, KeyLeft:
		c.left = amount
	case KeyD, KeyRight:
		c.right = amount
	case KeySpace:
		c.up = amount
	case KeyShift:
		c.down = amount
	default:
		return false
	}
	return true
}

func (c *CameraController) HandleMouse(dx, dy float64) {
	c.rotateHorizontal = float32(dx)
	c.rotateVertical = float32(dy)
}

func (c *CameraController) HandleScroll(lines float32) {
	c.Speed = min(max(c.Speed+lines*c.Sensitivity, 0.1), 100)
}

func (c *CameraController) Update(camera *Camera, dt time.Duration) {
	seconds := float32(dt.Seconds())
	sinYaw, cosYaw := sinCos(camera.Yaw)
	forward := mgl32.Vec3{cosYaw, 0, sinYaw}.Normalize()
	right := mgl32.Vec3{-sinYaw, 0, cosYaw}.Normalize()
	camera.Position = camera.Position.Add(forward.Mul((c.forward - c.backward) * c.Speed * seconds))
	camera.Position = camera.Position.Add(right.Mul((c.right - c.left) * c.Speed * seconds))
	camera.Position[1] += (c.up - c.down) * c.Speed * seconds
	camera.Yaw += c.rotateHorizontal * c.Sensitivity * seconds
	camera.Pitch -= c.rotateVertical * c.Sensitivity * seconds
	c.rotateHorizontal = 0
	c.rotateVertical = 0
	camera.Pitch = min(max(camera.Pitch, -safeHalfPi), safeHalfPi)
}

func sinCos(v float32) (float32, float32) {
	s, c := math.Sincos(float64(v))
	return float32(s), float32(c)
}

// Key is a key the renderer reacts to, whatever the window system.
type Key int

const (
	KeyOther Key = iota
	KeyTab
	KeyEscape
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyW
	KeyA
	KeyS
	KeyD
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeySpace
	KeyShift
)
