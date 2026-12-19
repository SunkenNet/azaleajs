package core

import (
	"math"

	"azaleajs/internal/buf"
)

// LookDirection is where an entity looks, in degrees: YRot (yaw) left and
// right, without bounds, and XRot (pitch) up and down, within ±90 once
// clamped. It is two f32s on the wire, yaw first.
type LookDirection struct{ YRot, XRot float32 }

// NewLookDirection clamps the pitch to ±90.
func NewLookDirection(yRot, xRot float32) LookDirection {
	return LookDirection{yRot, xRot}.Clamped()
}

func (l LookDirection) Clamped() LookDirection {
	l.XRot = float32(math.Max(-90, math.Min(float64(l.XRot), 90)))
	return l
}

// Update turns towards next as a mouse at the default sensitivity would, in
// whole steps of the sensitivity, so anticheats see a plausible turn.
func (l LookDirection) Update(next LookDirection) LookDirection {
	return l.UpdateWithSensitivity(next, 1)
}

func (l LookDirection) UpdateYRot(yRot float32) LookDirection {
	return l.Update(LookDirection{yRot, l.XRot})
}

func (l LookDirection) UpdateXRot(xRot float32) LookDirection {
	return l.Update(LookDirection{l.YRot, xRot})
}

func (l LookDirection) UpdateWithSensitivity(next LookDirection, sensitivity float32) LookDirection {
	deltaY := remEuclid32(next.YRot, 360) - remEuclid32(l.YRot, 360)
	deltaX := next.XRot - l.XRot
	if deltaY > 180 {
		deltaY -= 360
	} else if deltaY < -180 {
		deltaY += 360
	}
	step := float32(sensitivity * 0.15)
	deltaY = float32(round32(deltaY/step) * step)
	deltaX = float32(round32(deltaX/step) * step)
	return LookDirection{l.YRot + deltaY, l.XRot + deltaX}
}

func remEuclid32(a, b float32) float32 {
	r := float32(math.Mod(float64(a), float64(b)))
	if r < 0 {
		return r + float32(math.Abs(float64(b)))
	}
	return r
}

func round32(v float32) float32 { return float32(math.Round(float64(v))) }

func ReadLookDirection(r *buf.Reader) LookDirection { return LookDirection{r.F32(), r.F32()} }

func WriteLookDirection(w *buf.Writer, l LookDirection) {
	w.F32(l.YRot)
	w.F32(l.XRot)
}

// CompactLookDirection is a look direction in 256ths of a turn, yaw first.
type CompactLookDirection struct{ YRot, XRot int8 }

func (c CompactLookDirection) LookDirection() LookDirection {
	return NewLookDirection(RotationFromByte(c.YRot), RotationFromByte(c.XRot))
}

// RotationFromByte is an angle in 256ths of a turn as degrees.
func RotationFromByte(b int8) float32 { return float32(int32(b)*360) / 256 }

// RotationToByte is Mth.packDegrees: degrees as 256ths of a turn, floored.
func RotationToByte(degrees float32) int8 {
	return int8(floorInt32(float64(float32(degrees*256) / 360)))
}

func ReadCompactLookDirection(r *buf.Reader) CompactLookDirection {
	return CompactLookDirection{r.I8(), r.I8()}
}

func WriteCompactLookDirection(w *buf.Writer, c CompactLookDirection) {
	w.I8(c.YRot)
	w.I8(c.XRot)
}

// PositionMoveRotation is an entity's new position, velocity and look, each
// part absolute or relative as a RelativeMovements says.
type PositionMoveRotation struct {
	Pos           Vec3
	Delta         Vec3
	LookDirection LookDirection
}

func ReadPositionMoveRotation(r *buf.Reader) PositionMoveRotation {
	return PositionMoveRotation{Pos: ReadVec3(r), Delta: ReadVec3(r), LookDirection: ReadLookDirection(r)}
}

func WritePositionMoveRotation(w *buf.Writer, p PositionMoveRotation) {
	WriteVec3(w, p.Pos)
	WriteVec3(w, p.Delta)
	WriteLookDirection(w, p.LookDirection)
}

// RelativeMovements says which parts of a PositionMoveRotation add to the
// current value rather than replace it. On the wire it is an i32 with bit i
// set for the i-th field.
type RelativeMovements struct {
	X, Y, Z                bool
	YRot, XRot             bool
	DeltaX, DeltaY, DeltaZ bool
	RotateDelta            bool
}

// Apply is the new position, look and velocity after change.
func (m RelativeMovements) Apply(change PositionMoveRotation, pos Vec3, look LookDirection, velocity Vec3) (Vec3, LookDirection, Vec3) {
	nextPos := Vec3{
		applyChange(pos.X, m.X, change.Pos.X),
		applyChange(pos.Y, m.Y, change.Pos.Y),
		applyChange(pos.Z, m.Z, change.Pos.Z),
	}
	nextLook := NewLookDirection(
		applyChange(look.YRot, m.YRot, change.LookDirection.YRot),
		applyChange(look.XRot, m.XRot, change.LookDirection.XRot),
	)
	delta := velocity
	if m.RotateDelta {
		yRotDelta := look.YRot - nextLook.YRot
		xRotDelta := look.XRot - nextLook.XRot
		delta = delta.XRot(float32(ToRadians(float64(xRotDelta)))).YRot(float32(ToRadians(float64(yRotDelta))))
	}
	nextDelta := Vec3{
		applyChange(delta.X, m.DeltaX, change.Delta.X),
		applyChange(delta.Y, m.DeltaY, change.Delta.Y),
		applyChange(delta.Z, m.DeltaZ, change.Delta.Z),
	}
	return nextPos, nextLook, nextDelta
}

func applyChange[T float32 | float64](base T, relative bool, change T) T {
	if relative {
		return base + change
	}
	return change
}

func (m RelativeMovements) flags() []*bool {
	return []*bool{&m.X, &m.Y, &m.Z, &m.YRot, &m.XRot, &m.DeltaX, &m.DeltaY, &m.DeltaZ, &m.RotateDelta}
}

func ReadRelativeMovements(r *buf.Reader) RelativeMovements {
	set := r.U32()
	var m RelativeMovements
	for i, flag := range []*bool{&m.X, &m.Y, &m.Z, &m.YRot, &m.XRot, &m.DeltaX, &m.DeltaY, &m.DeltaZ, &m.RotateDelta} {
		*flag = set&(1<<i) != 0
	}
	return m
}

// WriteRelativeMovements writes the bits as vanilla's Relative.pack does.
// azalea writes them byte-reversed, which its own reader would not read back;
// this writes what the server sends so that captures re-encode byte for byte.
func WriteRelativeMovements(w *buf.Writer, m RelativeMovements) {
	var set uint32
	for i, flag := range m.flags() {
		if *flag {
			set |= 1 << i
		}
	}
	w.U32(set)
}

// MoveFlags are the flags of a serverbound movement packet, one byte.
type MoveFlags struct {
	OnGround            bool
	HorizontalCollision bool
}

func ReadMoveFlags(r *buf.Reader) MoveFlags {
	b := r.U8()
	return MoveFlags{OnGround: b&1 != 0, HorizontalCollision: b&2 != 0}
}

func WriteMoveFlags(w *buf.Writer, f MoveFlags) {
	var b uint8
	if f.OnGround {
		b |= 1
	}
	if f.HorizontalCollision {
		b |= 2
	}
	w.U8(b)
}
