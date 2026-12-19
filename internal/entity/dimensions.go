package entity

import (
	"azaleajs/internal/core"
	"azaleajs/internal/registry"
)

// Dimensions is an entity's size and eye height (the offset of its eyes
// from its position). Fixed dimensions do not scale.
type Dimensions struct {
	Width     float32
	Height    float32
	EyeHeight float32
	Fixed     bool
}

// NewDimensions has the game's default eye height, 0.85 of the height.
func NewDimensions(width, height float32) Dimensions {
	return Dimensions{Width: width, Height: height, EyeHeight: float32(height * 0.85)}
}

func (d Dimensions) WithEyeHeight(eyeHeight float32) Dimensions {
	d.EyeHeight = eyeHeight
	return d
}

func (d Dimensions) AsFixed() Dimensions {
	d.Fixed = true
	return d
}

// BoundingBox is the box of an entity with these dimensions standing at pos.
func (d Dimensions) BoundingBox(pos core.Vec3) core.AABB {
	radius := float64(d.Width / 2)
	height := float64(d.Height)
	return core.AABB{
		Min: core.Vec3{X: pos.X - radius, Y: pos.Y, Z: pos.Z - radius},
		Max: core.Vec3{X: pos.X + radius, Y: pos.Y + height, Z: pos.Z + radius},
	}
}

// DimensionsOf is an entity type's standing dimensions.
func DimensionsOf(kind registry.EntityKind) Dimensions {
	return Dimensions(kind.Dimensions())
}

// CalculateDimensions is the dimensions of an entity of kind in pose:
// every entity is small when sleeping, and avatars (players and, unlike in
// azalea, mannequins) change size when flying, swimming, crouching or dying,
// as the game's Avatar.POSES says. Like azalea, it does not scale for babies
// or the scale attribute.
func CalculateDimensions(kind registry.EntityKind, pose Pose) Dimensions {
	if pose == PoseSleeping {
		return sleepingDimensions
	}
	if kind == registry.EntityKindPlayer || kind == registry.EntityKindMannequin {
		if d, ok := avatarPoseDimensions[pose]; ok {
			return d
		}
	}
	return DimensionsOf(kind)
}
