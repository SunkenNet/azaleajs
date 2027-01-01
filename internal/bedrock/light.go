package bedrock

import (
	"math"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// lightMap has the light of the sky and of blocks around the camera, flooded
// from the blocks this client knows. A server sends no light.
type lightMap struct {
	version uint64
	made    uint64
	corner  [3]int
	size    [3]int
	levels  []uint8
	loaded  []bool
}

const (
	lightReach = 5 // chunks to each side of the camera
	skyShift   = 4
)

// lightAround gives the light near the camera. While a recording runs it is
// made again only every few ticks, as it costs more than a frame.
func (s *session) lightAround(eye vec) *lightMap {
	corner := [3]int{(floor(eye[0])>>4 - lightReach) << 4, 0, (floor(eye[2])>>4 - lightReach) << 4}
	if l := s.light; l != nil && l.corner[0] == corner[0] && l.corner[2] == corner[2] &&
		(l.version == s.version || s.movie != nil && s.tick-l.made < 10) {
		return l
	}
	s.light = s.makeLight(corner)
	return s.light
}

func (s *session) makeLight(corner [3]int) *lightMap {
	l := &lightMap{version: s.version, made: s.tick}
	side := (2*lightReach + 1) * 16
	low, high := worldSections, -1
	chunks := 2*lightReach + 1
	columns := make([]*column, chunks*chunks)
	l.loaded = make([]bool, chunks*chunks)
	for cx := range chunks {
		for cz := range chunks {
			col := s.columns[protocol.ChunkPos{int32(corner[0]>>4 + cx), int32(corner[2]>>4 + cz)}]
			if col == nil {
				continue
			}
			columns[cx*chunks+cz], l.loaded[cx*chunks+cz] = col, true
			for i := range col.sub {
				if col.sub[i] != nil || col.extra[i] != nil {
					low, high = min(low, i), max(high, i)
				}
			}
		}
	}
	l.corner, l.size = corner, [3]int{side, 0, side}
	if high < low {
		return l
	}
	// One empty layer above everything carries the sky's light sideways.
	l.corner[1] = low*16 + worldBottom
	l.size[1] = (high-low+1)*16 + 1
	height := l.size[1]
	l.levels = make([]uint8, side*side*height)
	filter := make([]uint8, side*side*height)
	models := s.blockModels()
	var queue []int32
	for cx := range chunks {
		for cz := range chunks {
			col := columns[cx*chunks+cz]
			for x := range 16 {
				for z := range 16 {
					base := ((cx*16+x)*side + cz*16 + z) * height
					if col == nil {
						for y := range height {
							filter[base+y] = 15
						}
						continue
					}
					sky := uint8(15)
					l.levels[base+height-1] = sky << skyShift
					for y := height - 2; y >= 0; y-- {
						k := low + y>>4
						var id, extra uint16
						if sub := col.sub[k]; sub != nil {
							id = sub[x<<8|z<<4|y&15]
						}
						if sub := col.extra[k]; sub != nil {
							extra = sub[x<<8|z<<4|y&15]
						}
						f, emits := uint8(0), uint8(0)
						if id != 0 {
							f, emits = models[id].filter, models[id].emission
						}
						if extra != 0 {
							f, emits = max(f, models[extra].filter), max(emits, models[extra].emission)
						}
						filter[base+y] = f
						sky -= min(sky, f)
						l.levels[base+y] = sky<<skyShift | emits
						if emits > 1 {
							queue = append(queue, int32(base+y))
						}
					}
				}
			}
		}
	}
	l.flood(queue, filter, 0)
	queue = queue[:0]
	steps := [4]int{side * height, -side * height, height, -height}
	for at, level := range l.levels {
		sky := level >> skyShift
		if sky < 2 {
			continue
		}
		// Only cells beside a darker one have light to give.
		x, z := at/(side*height), at/height%side
		for i, step := range steps {
			if i == 0 && x == side-1 || i == 1 && x == 0 || i == 2 && z == side-1 || i == 3 && z == 0 {
				continue
			}
			if l.levels[at+step]>>skyShift+1 < sky && filter[at+step] < 15 {
				queue = append(queue, int32(at))
				break
			}
		}
	}
	l.flood(queue, filter, skyShift)
	return l
}

func (l *lightMap) flood(queue []int32, filter []uint8, shift int) {
	side, height := l.size[0], l.size[1]
	steps := [6]int{side * height, -side * height, height, -height, 1, -1}
	for head := 0; head < len(queue); head++ {
		at := int(queue[head])
		level := l.levels[at] >> shift & 15
		x, z, y := at/(side*height), at/height%side, at%height
		for i, step := range steps {
			if i == 0 && x == side-1 || i == 1 && x == 0 || i == 2 && z == side-1 || i == 3 && z == 0 || i == 4 && y == height-1 || i == 5 && y == 0 {
				continue
			}
			next := at + step
			cost := max(1, filter[next])
			if level <= cost || l.levels[next]>>shift&15 >= level-cost {
				continue
			}
			l.levels[next] = l.levels[next]&^(15<<shift) | (level-cost)<<shift
			queue = append(queue, int32(next))
		}
	}
}

// at is the light of the sky and of blocks at a place. Where nothing is known
// the sky is open.
func (l *lightMap) at(x, y, z int) (sky, block uint8) {
	if l == nil || l.levels == nil {
		return 15, 0
	}
	x, y, z = x-l.corner[0], y-l.corner[1], z-l.corner[2]
	if x < 0 || z < 0 || x >= l.size[0] || z >= l.size[2] || y >= l.size[1] || !l.loaded[(x>>4)*(2*lightReach+1)+z>>4] {
		return 15, 0
	}
	if y < 0 {
		return 0, 0
	}
	v := l.levels[(x*l.size[0]+z)*l.size[1]+y]
	return v >> skyShift, v & 15
}

// How bright a light level looks.
var brightness = func() (out [16]float64) {
	for i := range out {
		f := float64(i) / 15
		f /= 4 - 3*f
		out[i] = f*.5 + (1-math.Pow(1-f, 4))*.5
		out[i] = .04 + .96*out[i]
	}
	return out
}()

// lighting turns light levels into colours for a frame: the sky's share depends
// on the time of day and the weather.
type lighting struct {
	light *lightMap
	// dark is what the night takes from the light of the sky.
	dark  uint8
	night bool
	tint  [3]float64
}

func (l *lighting) at(x, y, z int) float64 {
	if l == nil {
		return 1
	}
	sky, block := l.light.at(x, y, z)
	level := max(sky-min(sky, l.dark), block)
	if l.night {
		// Night vision lifts the dark.
		level = max(level, 13)
	}
	return brightness[level]
}

func (l *lighting) near(p vec) float64 { return l.at(floor(p[0]), floor(p[1]), floor(p[2])) }
