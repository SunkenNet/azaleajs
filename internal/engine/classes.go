package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/physics"
	"azaleajs/internal/world"
)

const (
	ClassAir      uint16 = 0
	ClassFiller   uint16 = 1
	ClassResource uint16 = 2
	ClassHazard   uint16 = 3
	ClassLiquid   uint16 = 4
	ClassPlant    uint16 = 15
	ClassLight    uint16 = 14
)

const (
	FlagSolid uint16 = 1 << 8
	FlagGlows uint16 = 1 << 13
)

const Classes = 16

type ClassTable struct {
	States     []uint16
	Blocks     []uint16
	Items      []uint16
	Entities   []uint16
	Generation uint64
}

var (
	classTableMu sync.RWMutex
	classTable   *ClassTable
)

func GetClassTable() (*ClassTable, bool) {
	classTableMu.RLock()
	defer classTableMu.RUnlock()
	return classTable, classTable != nil
}

func SetClassTable(blocks, items, entities []uint16) (uint64, error) {
	states := make([]uint16, block.StateCount)
	for id := range states {
		kind := int(block.State(id).Block())
		if kind >= len(blocks) {
			return 0, fmt.Errorf("the block records stop at %d but block kind %d exists", len(blocks), kind)
		}
		states[id] = blocks[kind]
	}
	classTableMu.Lock()
	defer classTableMu.Unlock()
	generation := uint64(1)
	if classTable != nil {
		generation = classTable.Generation + 1
	}
	classTable = &ClassTable{States: states, Blocks: blocks, Items: items, Entities: entities, Generation: generation}
	return generation, nil
}

func ClassOf(record uint16) int {
	return int(record & 0xf)
}

func TierOf(record uint16) int32 {
	return int32((record >> 4) & 0xf)
}

func ClampScanParams(p js.ScanParams) js.ScanParams {
	return js.ScanParams{
		Radius:    min(max(p.Radius, 1), 16),
		Down:      min(max(p.Down, 1), 16),
		Up:        min(max(p.Up, 1), 16),
		PerClass:  min(max(p.PerClass, 0), 8),
		Rays:      min(max(p.Rays, 0), 96),
		DarkRange: min(max(p.DarkRange, 1), 16),
	}
}

const (
	OutCounts     = 0
	OutLightBlock = 16
	OutSky        = 17
	OutDrop       = 18
	OutHazards    = 19
	OutEdges      = 20
	OutDeepest    = 21
	OutHazard     = 22
	OutWaterDepth = 26
	OutRead       = 27
	OutTopCount   = 29
	OutTop        = 30
)

const (
	HazardLavaNear    int32 = 1
	HazardLavaClose   int32 = 2
	HazardFire        int32 = 4
	HazardEyesInWater int32 = 8
	HazardPowderSnow  int32 = 16
	HazardPrickly     int32 = 32
	HazardMagma       int32 = 64
	HazardSuffocating int32 = 128
	HazardFeetInWater int32 = 256
	HazardLavaBelow   int32 = 512
)

func OutLen(perClass int) int {
	return OutTop + Classes*perClass*5
}

type scanCandidate struct {
	score    int64
	tier     int32
	position core.BlockPos
}

// boxRecords is the records of a box of blocks, x varying fastest, then y, then z.
type boxRecords struct {
	origin  core.BlockPos
	size    [3]int32
	records []uint16
}

// notLoaded stands for a block that is not loaded; no state has this number.
const notLoaded = block.State(math.MaxUint32)

type scanScratch struct {
	states  []block.State
	records []uint16
}

var scanScratches = sync.Pool{New: func() any { return new(scanScratch) }}

func (s *scanScratch) readBox(w *world.World, table *ClassTable, origin core.BlockPos, size [3]int32) boxRecords {
	volume := int(size[0] * size[1] * size[2])
	s.states = slices.Grow(s.states[:0], volume)[:volume]
	s.records = slices.Grow(s.records[:0], volume)[:volume]
	end := core.BlockPos{X: origin.X + size[0] - 1, Y: origin.Y + size[1] - 1, Z: origin.Z + size[2] - 1}
	w.Chunks.ReadBlocks(origin, end, notLoaded, s.states)
	for i, state := range s.states {
		// An unloaded block reads as solid filler: nothing to see, nothing to fall into.
		record := ClassFiller | FlagSolid
		if int(state) < len(table.States) {
			record = table.States[state]
		}
		s.records[i] = record
	}
	return boxRecords{origin: origin, size: size, records: s.records}
}

func (b *boxRecords) index(x, y, z int32) int32 {
	return ((z-b.origin.Z)*b.size[1]+y-b.origin.Y)*b.size[0] + x - b.origin.X
}

func (b *boxRecords) at(x, y, z int32) (uint16, bool) {
	dx, dy, dz := x-b.origin.X, y-b.origin.Y, z-b.origin.Z
	if dx < 0 || dy < 0 || dz < 0 || dx >= b.size[0] || dy >= b.size[1] || dz >= b.size[2] {
		return 0, false
	}
	return b.records[(dz*b.size[1]+dy)*b.size[0]+dx], true
}

func (b *boxRecords) or0(x, y, z int32) uint16 {
	record, _ := b.at(x, y, z)
	return record
}

func (b *boxRecords) solid(x, y, z int32) bool {
	record, ok := b.at(x, y, z)
	return !ok || record&FlagSolid != 0
}

func isNamed(record, class uint16, tier int32) bool {
	return ClassOf(record) == int(class) && TierOf(record) == tier
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func Scan(w *world.World, table *ClassTable, feet core.BlockPos, eyes core.Vec3, params js.ScanParams, out *[]int32) {
	params = ClampScanParams(params)
	length := OutLen(params.PerClass)
	*out = (*out)[:0]
	*out = append(*out, make([]int32, length)...)
	o := *out
	r := params.Radius
	// One block of margin round the box, for the neighbour checks.
	origin := core.BlockPos{X: feet.X - r - 1, Y: feet.Y - params.Down - 1, Z: feet.Z - r - 1}
	size := [3]int32{2*r + 3, params.Down + params.Up + 3, 2*r + 3}
	scratch := scanScratches.Get().(*scanScratch)
	defer scanScratches.Put(scratch)
	cells := scratch.readBox(w, table, origin, size)
	o[OutRead] = int32(len(cells.records))

	var hazards int32
	feetRecord := cells.or0(feet.X, feet.Y, feet.Z)
	headRecord := cells.or0(feet.X, feet.Y+1, feet.Z)
	eyeBlock := core.BlockPos{X: floorI32(eyes.X), Y: floorI32(eyes.Y), Z: floorI32(eyes.Z)}
	eyeRecord := cells.or0(eyeBlock.X, eyeBlock.Y, eyeBlock.Z)
	liquid := int(ClassLiquid)
	hazard := int(ClassHazard)
	if ClassOf(eyeRecord) == liquid {
		hazards |= HazardEyesInWater
	}
	if ClassOf(feetRecord) == liquid {
		hazards |= HazardFeetInWater
	}
	if headRecord&FlagSolid != 0 && ClassOf(headRecord) != liquid {
		hazards |= HazardSuffocating
	}
	below := cells.or0(feet.X, feet.Y-1, feet.Z)
	// Vanilla's harm tiers (js/classes): magma 3, powder snow 2, cactus and berry bushes 1, fire 6, lava 9.
	if isNamed(below, ClassHazard, 3) {
		hazards |= HazardMagma
	}
	if isNamed(feetRecord, ClassHazard, 2) {
		hazards |= HazardPowderSnow
	}
	for dy := int32(-1); dy <= 2; dy++ {
		for dz := int32(-3); dz <= 3; dz++ {
			for dx := int32(-3); dx <= 3; dx++ {
				record := cells.or0(feet.X+dx, feet.Y+dy, feet.Z+dz)
				if ClassOf(record) != hazard {
					continue
				}
				tier := TierOf(record)
				// One down under a solid block beside the body is the floor's business, not a danger.
				near := abs32(dx) <= 1 && abs32(dz) <= 1 && dy <= 1 && (dy >= 0 || !cells.solid(feet.X+dx, feet.Y, feet.Z+dz))
				switch {
				case tier >= 9:
					hazards |= HazardLavaClose
					if near {
						hazards |= HazardLavaNear
					}
				case tier >= 5 && near && dy <= 1:
					hazards |= HazardFire
				case tier == 1 && near && dy >= 0 && dy <= 1:
					hazards |= HazardPrickly
				}
			}
		}
	}

	dropAt := func(x, z int32) (int32, uint16) {
		var depth int32
		y := feet.Y - 1
		for depth < params.Down+1 {
			record, ok := cells.at(x, y, z)
			if !ok {
				return depth, 0
			}
			if record&FlagSolid == 0 && ClassOf(record) != liquid {
				if ClassOf(record) == hazard && TierOf(record) >= 9 {
					return depth + 1, record
				}
				depth++
				y--
				continue
			}
			return depth, record
		}
		return depth, 0
	}
	drop, landing := dropAt(feet.X, feet.Z)
	if ClassOf(landing) == hazard && TierOf(landing) >= 9 {
		hazards |= HazardLavaBelow
	}
	o[OutDrop] = drop
	var edges, deepest int32
	neighbours := [8][2]int32{{0, 1}, {0, -1}, {1, 0}, {-1, 0}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}}
	for bit, offset := range neighbours {
		dx, dz := offset[0], offset[1]
		if cells.solid(feet.X+dx, feet.Y, feet.Z+dz) {
			continue
		}
		depth, record := dropAt(feet.X+dx, feet.Z+dz)
		if depth > 3 || (ClassOf(record) == hazard && TierOf(record) >= 9) {
			edges |= 1 << bit
		}
		deepest = max(deepest, depth)
	}
	o[OutEdges] = edges
	o[OutDeepest] = deepest
	o[OutHazards] = hazards
	var water int32
	for water < params.Down {
		record, ok := cells.at(feet.X, feet.Y-water, feet.Z)
		if !ok || ClassOf(record) != liquid {
			break
		}
		water++
	}
	o[OutWaterDepth] = water

	o[OutSky] = 1
	if skyBlocked(w, table, &cells, feet) {
		o[OutSky] = 0
	}

	var light int32
	for i, record := range cells.records {
		var level int32
		switch {
		case ClassOf(record) == int(ClassLight):
			level = TierOf(record)
		case record&FlagGlows != 0:
			level = 13
			if TierOf(record) >= 9 {
				level = 15
			}
		default:
			continue
		}
		row, x := int32(i)/size[0], int32(i)%size[0]
		z, y := row/size[1], row%size[1]
		distance := abs32(origin.X+x-feet.X) + abs32(origin.Y+y-feet.Y) + abs32(origin.Z+z-feet.Z)
		light = max(light, level-distance)
	}
	o[OutLightBlock] = light
	dark := o[OutSky] == 0 && light < 4
	sight := int32(math.MaxInt32)
	if dark {
		sight = params.DarkRange
	}

	var candidates [Classes][]scanCandidate
	var nearestHazard *scanCandidate
	keep := params.PerClass * 3
	records, up, south := cells.records, size[0], size[0]*size[1]
	for dy := -params.Down; dy <= params.Up; dy++ {
		for dz := -r; dz <= r; dz++ {
			at := cells.index(feet.X-r, feet.Y+dy, feet.Z+dz)
			for dx := -r; dx <= r; dx, at = dx+1, at+1 {
				record := records[at]
				class := ClassOf(record)
				if class == int(ClassAir) {
					continue
				}
				// The margin round the box keeps every neighbour inside it.
				if records[at+1]&records[at-1]&records[at+up]&records[at-up]&records[at+south]&records[at-south]&FlagSolid != 0 {
					continue
				}
				x, y, z := feet.X+dx, feet.Y+dy, feet.Z+dz
				distanceSq := int64(dx*dx + dy*dy + dz*dz)
				if max(abs32(dx), abs32(dy), abs32(dz)) > sight {
					continue
				}
				o[OutCounts+class]++
				tier := TierOf(record)
				position := core.BlockPos{X: x, Y: y, Z: z}
				if class == hazard && tier > 0 && (nearestHazard == nil || distanceSq < nearestHazard.score) {
					nearestHazard = &scanCandidate{score: distanceSq, tier: tier, position: position}
				}
				if class == int(ClassFiller) || class == int(ClassPlant) || class == liquid && tier == 0 {
					continue
				}
				score := int64(tier)*10_000 - distanceSq
				list := candidates[class]
				if len(list) < keep {
					candidates[class] = append(list, scanCandidate{score: score, tier: tier, position: position})
					continue
				}
				worst := -1
				for i := range list {
					if worst < 0 || list[i].score < list[worst].score {
						worst = i
					}
				}
				if worst >= 0 && list[worst].score < score {
					list[worst] = scanCandidate{score: score, tier: tier, position: position}
				}
			}
		}
	}
	if nearestHazard != nil {
		o[OutHazard] = nearestHazard.tier
		o[OutHazard+1] = nearestHazard.position.X
		o[OutHazard+2] = nearestHazard.position.Y
		o[OutHazard+3] = nearestHazard.position.Z
	}

	rays := params.Rays
	written := 0
	for class, list := range candidates {
		sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
		kept := 0
		for _, candidate := range list {
			if kept >= params.PerClass {
				break
			}
			position := candidate.position
			centre := core.Vec3{X: float64(position.X) + 0.5, Y: float64(position.Y) + 0.5, Z: float64(position.Z) + 0.5}
			nearEyes := centre.DistanceTo(eyes) < 2.5
			if !nearEyes {
				if rays == 0 {
					break
				}
				rays--
				if !sees(w, eyes, centre, position) {
					continue
				}
			}
			at := OutTop + written*5
			o[at] = int32(class)
			o[at+1] = candidate.tier
			o[at+2] = position.X
			o[at+3] = position.Y
			o[at+4] = position.Z
			written++
			kept++
		}
	}
	o[OutTopCount] = int32(written)
}

// skyBlocked says whether a solid block is among the 48 above the head.
func skyBlocked(w *world.World, table *ClassTable, cells *boxRecords, feet core.BlockPos) bool {
	const height = 48
	bottom, top := feet.Y+2, feet.Y+2+height
	y := bottom
	for ; y < top; y++ {
		record, ok := cells.at(feet.X, y, feet.Z)
		if !ok {
			break
		}
		if record&FlagSolid != 0 {
			return true
		}
	}
	if y == top {
		return false
	}
	var column [height]block.State
	above := column[:top-y]
	w.Chunks.ReadBlocks(core.BlockPos{X: feet.X, Y: y, Z: feet.Z}, core.BlockPos{X: feet.X, Y: top - 1, Z: feet.Z}, notLoaded, above)
	for _, state := range above {
		if state == notLoaded {
			return false
		}
		if int(state) < len(table.States) && table.States[state]&FlagSolid != 0 {
			return true
		}
	}
	return false
}

func sees(w *world.World, eyes, centre core.Vec3, target core.BlockPos) bool {
	hit := physics.Clip(w, physics.ClipContext{
		From:       eyes,
		To:         centre,
		BlockShape: physics.ShapeOutline,
		FluidPick:  physics.FluidPickNone,
	})
	return hit.Miss || hit.BlockPos == target
}
