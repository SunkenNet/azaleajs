package core

import "azaleajs/internal/buf"

// HeightmapKind is a heightmap type, in vanilla's id order.
type HeightmapKind int32

const (
	WorldSurfaceWg HeightmapKind = iota
	WorldSurface
	OceanFloorWg
	OceanFloor
	MotionBlocking
	MotionBlockingNoLeaves
	heightmapKindCount
)

var heightmapKindNames = [heightmapKindCount]string{
	"WORLD_SURFACE_WG", "WORLD_SURFACE", "OCEAN_FLOOR_WG", "OCEAN_FLOOR", "MOTION_BLOCKING", "MOTION_BLOCKING_NO_LEAVES",
}

// String is the serialized name, such as MOTION_BLOCKING.
func (k HeightmapKind) String() string {
	return enumName(heightmapKindNames[:], "HeightmapKind", k)
}

func ParseHeightmapKind(name string) (HeightmapKind, bool) {
	return parseEnum[HeightmapKind](heightmapKindNames[:], name)
}

func ReadHeightmapKind(r *buf.Reader) HeightmapKind {
	return readEnum[HeightmapKind](r, int32(heightmapKindCount))
}

func WriteHeightmapKind(w *buf.Writer, k HeightmapKind) { writeEnum(w, k) }
