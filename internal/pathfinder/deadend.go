package pathfinder

import (
	"cmp"
	"encoding/binary"
	"math"
	"slices"

	"azaleajs/internal/core"
)

// Box is the block positions from Lo to Hi, both included.
type Box struct{ Lo, Hi core.BlockPos }

// NearbyGoal is a goal around a point. A search can tell early that one is
// out of reach.
type NearbyGoal interface {
	Goal
	// Within holds every position that succeeds or whose heuristic is below h.
	Within(h float32) Box
	// Floor is at most the heuristic, and no move costs less than Floor
	// goes down by.
	Floor(n core.BlockPos) float32
}

// deadEnd lets a search stop once nothing it could still open would change
// its answer. A search for a goal that cannot be reached otherwise opens
// every node the bot can get to, a hundred thousand and more where several
// bots have loaded the land between them, and again at every retry, while
// the way closer that it answers with was known after the first few hundred.
//
// The proof goes both ways. From the goal, inside holds the nodes a success
// can be reached from: once no other node leads into it, and the start is
// not among them, the goal is out of reach. The nodes closest to the goal
// are looked at the same way, up to the first that may be in reach. From the
// start, whatever is still to be opened comes after a node that is open now,
// which gives the least it can cost, and with that the best it can score.
type deadEnd struct {
	ctx     *CalculatePathCtx
	goal    NearbyGoal
	view    *CachedWorld
	caller  *successorsCaller
	mining  bool
	start   RelBlockPos
	inside  map[RelBlockPos]struct{}
	pending []RelBlockPos // nodes of inside, those before done with every way in known
	done    int
	begun   bool
	sealed  bool // no success is in reach
	closest float32
}

const (
	// firstDeadEndCheck is how many nodes a search opens before it looks for
	// a dead end. Most that succeed are done by then.
	firstDeadEndCheck = 512
	// deadEndShare is how many nodes a search opens for each one inside, so
	// that a goal in a wide, unreachable area costs it little.
	deadEndShare = 16
	// closestLimit is the highest heuristic up to which the nodes near a
	// goal are looked at, about eight blocks.
	closestLimit = float32(30)
	// nearLimit is the most positions around a goal that are looked at: a
	// ball with a radius of 30, or a column with one of 11.
	nearLimit = 1 << 18
	// roundingSlack is more than a path's cost can lose to rounding.
	roundingSlack = float32(0.1)
)

// newDeadEnd is nil for goals that are not around a point.
func newDeadEnd(ctx *CalculatePathCtx) *deadEnd {
	goal, ok := ctx.Goal.(NearbyGoal)
	if !ok {
		return nil
	}
	return &deadEnd{ctx: ctx, goal: goal}
}

func (d *deadEnd) release() {
	if d != nil && d.view != nil {
		d.view.Release()
	}
}

// approaches are the offsets from a node to where a move into it can start.
var approaches = func() []RelBlockPos {
	offsets := []RelBlockPos{{Y: 1}} // downward
	for i, dir := range cardinals {
		straight := func(n int16, ys ...int32) {
			for _, y := range ys {
				offsets = append(offsets, RelBlockPos{X: dir.x * n, Y: y, Z: dir.z * n})
			}
		}
		straight(1, 0, -1, 1, 2, 3) // forward, ascend, descend
		straight(2, 0, -1, 1, 2, 3) // parkour, descend forward
		straight(3, 0, -1, 1)
		straight(4, 0)
		right := cardinals[cardinalRight[i]]
		offsets = append(offsets, RelBlockPos{X: dir.x + right.x, Z: dir.z + right.z})
	}
	return offsets
}()

// mayEnd reports whether a move from a node could end at pos. It may allow a
// node no move ends at, never the other way round. The one exception is a
// start inside a block, from which a move can end below that block.
func (d *deadEnd) mayEnd(pos RelBlockPos) bool {
	p := pos.Apply(d.view.origin)
	b, i := d.view.section(p), sectionBlockIndex(p)
	if b.cells[i]&classWater != 0 {
		return true
	}
	floor, below := b, i-256
	if p.Y&15 == 0 {
		floor, below = d.view.section(p.Down(1)), i+15*256
	}
	if floor.cells[below]&classStandable == 0 {
		return false
	}
	if d.mining {
		return true
	}
	if b.loaded && b.cells[i]&classPassable == 0 {
		return false
	}
	head, above := b, i+256
	if p.Y&15 == 15 {
		head, above = d.view.section(p.Up(1)), i-15*256
	}
	// a move down starts at the head, which can be a node in water
	return !head.loaded || head.cells[above]&(classPassable|classWater) != 0
}

// bare reports whether the row of 16 blocks p is in has neither a floor nor
// water, one of which all nodes but a start in the air have.
func (d *deadEnd) bare(p core.BlockPos) bool {
	const every = 0x0101010101010101 // byte of a word
	row := func(p core.BlockPos, class uint64) bool {
		cells := d.view.section(p).cells[sectionBlockIndex(p)&^15:][:16]
		return (binary.LittleEndian.Uint64(cells)|binary.LittleEndian.Uint64(cells[8:]))&(class*every) != 0
	}
	return !row(p.Down(1), uint64(classStandable)) && !row(p, uint64(classWater))
}

// reached reports whether the search has a path to pos, which it has to all
// that the start leads to.
func (d *deadEnd) reached(pos RelBlockPos, opened *nodeIndex) bool {
	return pos == d.start || opened.has(pos)
}

func (d *deadEnd) leadsTo(from, to RelBlockPos) bool {
	for _, edge := range d.caller.call(from) {
		if edge.Target == to {
			return true
		}
	}
	return false
}

type sealing uint8

const (
	sealClosed  sealing = iota // nothing outside leads in
	sealOpen                   // a node the search has reached does
	sealUnknown                // too many nodes to tell yet
)

// enclose adds a node to those whose ways in are looked for; false when the
// search has already reached it.
func (d *deadEnd) enclose(pos RelBlockPos, opened *nodeIndex) bool {
	if d.reached(pos, opened) {
		return false
	}
	d.inside[pos] = struct{}{}
	d.pending = append(d.pending, pos)
	return true
}

// seal follows every way in backwards until there is no other.
func (d *deadEnd) seal(opened *nodeIndex, limit int) sealing {
	for ; d.done < len(d.pending); d.done++ {
		if len(d.pending) > limit {
			return sealUnknown
		}
		to := d.pending[d.done]
		for _, offset := range approaches {
			from := to.Add(offset)
			if _, ok := d.inside[from]; ok {
				continue
			}
			if !d.mayEnd(from) && !d.reached(from, opened) || !d.leadsTo(from, to) {
				continue
			}
			if !d.enclose(from, opened) {
				return sealOpen
			}
		}
	}
	return sealClosed
}

// near are the nodes that succeed (with succeeds) or have a heuristic below
// h, the closest first; false when there are too many positions to look at.
func (d *deadEnd) near(h float32, succeeds bool, opened *nodeIndex) ([]weightedPos, bool) {
	var out []weightedPos
	box := d.goal.Within(h)
	low, high := max(box.Lo.Y, d.view.minY), min(box.Hi.Y, d.view.minY+int32(d.ctx.World.Height()))
	if size := func(lo, hi int32) float64 { return max(float64(hi)-float64(lo)+1, 0) }; size(box.Lo.X, box.Hi.X)*size(low, high)*size(box.Lo.Z, box.Hi.Z) > nearLimit {
		return nil, false
	}
	for y := low; y <= high; y++ {
		for z := box.Lo.Z; z <= box.Hi.Z; z++ {
			for x := box.Lo.X; x <= box.Hi.X; x++ {
				p := core.BlockPos{X: x, Y: y, Z: z}
				if (x == box.Lo.X || x&15 == 0) && d.bare(p) {
					x |= 15
					continue
				}
				pos := RelBlockPosFromOrigin(d.view.origin, p)
				if !d.mayEnd(pos) && !d.reached(pos, opened) {
					continue
				}
				away := d.goal.Heuristic(p)
				if succeeds && d.goal.Success(p) || !succeeds && away < h {
					out = append(out, weightedPos{away, pos})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b weightedPos) int { return cmp.Compare(a.h, b.h) })
	return out, true
}

type weightedPos struct {
	h   float32
	pos RelBlockPos
}

// check reports whether the search is at a dead end after opening count
// nodes, and otherwise at how many to ask again.
func (d *deadEnd) check(st *searchState, count int, paths *[7]uint32, scores *[7]float32, start uint32) (bool, int) {
	if !d.begun {
		d.begun = true
		d.view = newCachedWorld(d.ctx.World, d.ctx.Start, true)
		d.caller = newSuccessorsCaller(d.view, d.ctx.Mining, d.ctx.Opts.SuccessorsFn)
		d.mining = d.ctx.Mining.CanMine()
		d.start = OriginRelBlockPos(d.ctx.Start)
		d.inside = map[RelBlockPos]struct{}{}
		goals, ok := d.near(0, true, &st.index)
		if !ok {
			return false, math.MaxInt
		}
		for _, n := range goals {
			if !d.enclose(n.pos, &st.index) {
				return false, math.MaxInt
			}
		}
	}
	if !d.sealed {
		switch d.seal(&st.index, count/deadEndShare) {
		case sealOpen:
			return false, math.MaxInt
		case sealUnknown:
			return false, 2 * count
		}
		d.sealed = true
		// Nodes farther than the best score cannot improve on it.
		d.closest = min(scores[0], closestLimit)
		closer, ok := d.near(d.closest, false, &st.index)
		if !ok {
			d.closest = 0
		}
		for _, n := range closer {
			if _, ok := d.inside[n.pos]; ok {
				continue
			}
			if !d.enclose(n.pos, &st.index) || d.seal(&st.index, len(d.pending)+count/deadEndShare) != sealClosed {
				d.closest = n.h
				break
			}
		}
	}

	// The answer is the first of the seven best nodes that is not the start.
	// It stays when neither that one nor those before it can be improved on.
	least := float32(math.Inf(-1))
	for i, coefficient := range coefficients {
		least = max(least, float32(coefficient*scores[i])-float32((coefficient-1)*d.closest))
		if paths[i] != start {
			break
		}
	}
	if st.leastFloor(d.goal, d.ctx.Start) >= least+roundingSlack {
		return true, 0
	}
	return false, count + count/4
}

// leastFloor is what every node that is opened from here on costs, plus
// its Floor, at the least.
func (st *searchState) leastFloor(goal NearbyGoal, origin core.BlockPos) float32 {
	least := float32(math.Inf(1))
	at := func(g float32, index uint32) {
		_, pos := st.index.at(index)
		least = min(least, g+goal.Floor(pos.Apply(origin)))
	}
	for _, item := range st.open.binary.data {
		at(item.g, item.index)
	}
	for _, bucket := range st.open.radix.buckets {
		for _, item := range bucket {
			at(item.g, item.index)
		}
	}
	return least
}
