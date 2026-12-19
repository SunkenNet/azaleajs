package core

import (
	"fmt"

	"azaleajs/internal/buf"
)

// Direction is one of the six block faces, in vanilla's 3D data value order.
type Direction int32

const (
	Down Direction = iota
	Up
	North
	South
	West
	East
	directionCount
)

var (
	HorizontalDirections = [4]Direction{North, East, South, West}
	VerticalDirections   = [2]Direction{Down, Up}
	AllDirections        = [6]Direction{Down, Up, North, South, West, East}
)

var directionNames = [directionCount]string{"down", "up", "north", "south", "west", "east"}

func (d Direction) String() string {
	return enumName(directionNames[:], "Direction", d)
}

func (d Direction) Valid() bool { return d >= 0 && d < directionCount }

// Nearest is the direction whose normal points most along v, North when none
// points along it at all.
func Nearest(v Vec3) Direction {
	best, bestAmount := North, 0.0
	for _, d := range AllDirections {
		if amount := d.NormalVec3().Dot(v); amount > bestAmount {
			best, bestAmount = d, amount
		}
	}
	return best
}

var directionNormals = [directionCount]BlockPos{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

func (d Direction) Normal() BlockPos { return directionNormals[d] }

func (d Direction) NormalVec3() Vec3 { return d.Normal().Vec3() }

func (d Direction) Opposite() Direction {
	return [directionCount]Direction{Up, Down, South, North, East, West}[d]
}

func (d Direction) X() int32 { return d.Normal().X }
func (d Direction) Y() int32 { return d.Normal().Y }
func (d Direction) Z() int32 { return d.Normal().Z }

func ReadDirection(r *buf.Reader) Direction { return readEnum[Direction](r, int32(directionCount)) }

func WriteDirection(w *buf.Writer, d Direction) { writeEnum(w, d) }

// CardinalDirection is one of the four horizontal directions.
type CardinalDirection int32

const (
	CardinalNorth CardinalDirection = iota
	CardinalSouth
	CardinalWest
	CardinalEast
	cardinalCount
)

var CardinalDirections = [4]CardinalDirection{CardinalNorth, CardinalSouth, CardinalWest, CardinalEast}

func (d CardinalDirection) Right() CardinalDirection {
	return [cardinalCount]CardinalDirection{CardinalEast, CardinalWest, CardinalNorth, CardinalSouth}[d]
}

func (d CardinalDirection) Left() CardinalDirection {
	return [cardinalCount]CardinalDirection{CardinalWest, CardinalEast, CardinalSouth, CardinalNorth}[d]
}

func (d CardinalDirection) Direction() Direction {
	return [cardinalCount]Direction{North, South, West, East}[d]
}

// Axis is x, y or z.
type Axis uint8

const (
	AxisX Axis = iota
	AxisY
	AxisZ
)

func (a Axis) String() string { return [3]string{"x", "y", "z"}[a] }

// Choose picks x, y or z by the axis.
func Choose[T any](a Axis, x, y, z T) T {
	switch a {
	case AxisX:
		return x
	case AxisY:
		return y
	}
	return z
}

func AxisFromOrdinal(ordinal uint32) Axis {
	if ordinal > 2 {
		panic(fmt.Sprintf("Invalid ordinal %d", ordinal))
	}
	return Axis(ordinal)
}

// AxisCycle rotates axes: Forward maps x to y, y to z and z to x.
type AxisCycle uint8

const (
	AxisCycleNone AxisCycle = iota
	AxisCycleForward
	AxisCycleBackward
)

func AxisCycleFromOrdinal(ordinal uint32) AxisCycle {
	if ordinal > 2 {
		panic("invalid ordinal")
	}
	return AxisCycle(ordinal)
}

// AxisCycleBetween is the cycle that takes from to to.
func AxisCycleBetween(from, to Axis) AxisCycle {
	return AxisCycleFromOrdinal(uint32(remEuclid3(int32(to) - int32(from))))
}

func (c AxisCycle) Inverse() AxisCycle {
	return [3]AxisCycle{AxisCycleNone, AxisCycleBackward, AxisCycleForward}[c]
}

func (c AxisCycle) Cycle(a Axis) Axis {
	switch c {
	case AxisCycleForward:
		return AxisFromOrdinal(uint32(remEuclid3(int32(a) + 1)))
	case AxisCycleBackward:
		return AxisFromOrdinal(uint32(remEuclid3(int32(a) - 1)))
	}
	return a
}

func (c AxisCycle) CycleXYZ(pos Vec3i, a Axis) int32 {
	switch c {
	case AxisCycleForward:
		return Choose(a, pos.Z, pos.X, pos.Y)
	case AxisCycleBackward:
		return Choose(a, pos.Y, pos.Z, pos.X)
	}
	return Choose(a, pos.X, pos.Y, pos.Z)
}

func remEuclid3(v int32) int32 { return ((v % 3) + 3) % 3 }
