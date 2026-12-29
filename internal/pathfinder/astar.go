package pathfinder

import (
	"math"
	"slices"
	"sync/atomic"
	"time"
)

// Timeout bounds a search, either by wall-clock time or by the number of
// nodes expanded. Node limits make searches reproducible.
type Timeout struct {
	duration time.Duration
	nodes    int
	byNodes  bool
}

func TimeoutAfter(d time.Duration) Timeout { return Timeout{duration: d} }

func TimeoutNodes(n int) Timeout { return Timeout{nodes: n, byNodes: true} }

// Nodes is the node limit, when the timeout is one.
func (t Timeout) Nodes() (int, bool) { return t.nodes, t.byNodes }

// Duration is the time limit, when the timeout is one.
func (t Timeout) Duration() (time.Duration, bool) { return t.duration, !t.byNodes }

func (t Timeout) reached(started time.Time, nodes int) bool {
	if t.byNodes {
		return nodes >= t.nodes
	}
	return time.Since(started) >= t.duration
}

// Edge is a move from a node to Target, with its cost in ticks.
type Edge struct {
	Target RelBlockPos
	Move   *Move
	Cost   float32
}

// Movement is one step of a found path.
type Movement struct {
	Target RelBlockPos
	Move   *Move
}

// Path is what AStar found.
type Path struct {
	Movements []Movement
	IsPartial bool
	// Cost is the g score of a complete path, or the best partial score.
	Cost float32
	// NumNodes is how many nodes the search expanded.
	NumNodes int
}

// Baritone's coefficients for picking a partial path when a search times
// out (AbstractNodeCostSearch).
var coefficients = [7]float32{1.5, 2, 2.5, 3, 4, 5, 15}

const minImprovement = float32(0.01)

const noParent = math.MaxUint32

type searchNode struct {
	cameFrom uint32 // zero means unseen, noParent marks the start
	g        float32
}

type searchState struct {
	open  openSet
	index nodeIndex
}

const maxPooledNodes = 1 << 17

var searchStates = keptPool[searchState]{limit: 4, fresh: func() *searchState { return &searchState{} }}

// Keep ordinary frontier buffers after a large mining search.
func (st *searchState) reset() {
	if st.index.count > maxPooledNodes {
		const maxBucket = 4096
		for i, bucket := range st.open.radix.buckets {
			if cap(bucket) > maxBucket {
				st.open.radix.buckets[i] = nil
			}
		}
		if cap(st.open.binary.data) > maxBucket {
			st.open.binary.data = nil
		}
	}
	st.open.reset()
	st.index.reset()
}

// AStar searches from start until success holds, the open set runs out or a
// timeout is reached. successors may reuse its returned slice between calls.
func AStar(
	start RelBlockPos,
	heuristic func(RelBlockPos) float32,
	successors func(RelBlockPos) []Edge,
	success func(RelBlockPos) bool,
	minTimeout, maxTimeout Timeout,
) Path {
	return aStar(start, heuristic, successors, success, minTimeout, maxTimeout, nil, nil)
}

// deadEndCheck reports whether a search that has opened count nodes would
// answer the same however many more it opened, and otherwise at how many to
// ask again. paths and scores are the best partial paths so far.
type deadEndCheck func(st *searchState, count int, paths *[7]uint32, scores *[7]float32, start uint32) (bool, int)

// cancelCheckInterval is how often a cancellable search looks at its flag.
// A cancelled search's result is thrown away, so this cannot change a path.
const cancelCheckInterval = 1024

func aStar(
	start RelBlockPos,
	heuristic func(RelBlockPos) float32,
	successors func(RelBlockPos) []Edge,
	success func(RelBlockPos) bool,
	minTimeout, maxTimeout Timeout,
	cancelled *atomic.Bool,
	atDeadEnd deadEndCheck,
) Path {
	started := time.Now()
	st := searchStates.get()
	defer func() {
		st.reset()
		searchStates.put(st)
	}()

	startID, _ := st.index.relax(start, noParent, 0)
	st.open.push(weightedNode{index: startID})

	var bestPaths [7]uint32
	var bestScores [7]float32
	h0 := heuristic(start)
	for i := range bestScores {
		bestScores[i] = h0
		bestPaths[i] = startID
	}

	nextCheck := math.MaxInt
	if atDeadEnd != nil {
		nextCheck = firstDeadEndCheck
	}
	numNodes := 0
	for {
		current, ok := st.open.pop()
		if !ok {
			break
		}
		node, pos := st.index.at(current.index)
		if current.g > node.g {
			continue
		}
		numNodes++

		if success(pos) {
			return Path{
				Movements: reconstructPath(&st.index, current.index, successors),
				Cost:      current.g,
				NumNodes:  numNodes,
			}
		}

		for _, edge := range successors(pos) {
			tentative := current.g + edge.Cost
			index, improved := st.index.relax(edge.Target, current.index, tentative)
			if !improved {
				continue
			}
			h := heuristic(edge.Target)
			st.open.push(weightedNode{f: tentative + h, g: tentative, index: index})

			// Scores only decrease from h0. With nonnegative g the largest
			// coefficient gives the lowest possible score, so if it cannot
			// improve on h0, none of the seven candidates can win.
			if tentative >= 0 && h0-(h+tentative/coefficients[len(coefficients)-1]) <= minImprovement {
				continue
			}
			for i, coefficient := range coefficients {
				score := h + tentative/coefficient
				if bestScores[i]-score > minImprovement {
					bestPaths[i] = index
					bestScores[i] = score
				}
			}
		}

		if cancelled != nil && numNodes%cancelCheckInterval == 0 && cancelled.Load() {
			return Path{IsPartial: true, NumNodes: numNodes}
		}

		if numNodes%10_000 == 0 && minTimeout.reached(started, numNodes) {
			if bestPaths[6] != startID || maxTimeout.reached(started, numNodes) {
				break
			}
		}
		if numNodes >= nextCheck {
			if ok, nextCheck = atDeadEnd(st, numNodes, &bestPaths, &bestScores, startID); ok {
				break
			}
		}
	}

	best := 0
	for i, node := range bestPaths {
		if node != startID {
			best = i
			break
		}
	}
	return Path{
		Movements: reconstructPath(&st.index, bestPaths[best], successors),
		IsPartial: true,
		Cost:      bestScores[best],
		NumNodes:  numNodes,
	}
}

// reconstructPath walks back from index and finds each step's move again,
// the cheapest edge between the two nodes, since nodes do not keep it.
func reconstructPath(nodes *nodeIndex, index uint32, successors func(RelBlockPos) []Edge) []Movement {
	var path []Movement
	for {
		node, target := nodes.at(index)
		if node.cameFrom == noParent {
			break
		}
		_, from := nodes.at(node.cameFrom)
		var best *Move
		found := false
		bestCost := float32(math.Inf(1))
		for _, edge := range successors(from) {
			if edge.Target == target && edge.Cost < bestCost {
				bestCost = edge.Cost
				best = edge.Move
				found = true
			}
		}
		if !found {
			return nil
		}
		path = append(path, Movement{Target: target, Move: best})
		index = node.cameFrom
	}
	slices.Reverse(path)
	return path
}

// A node ID is one plus its directory slot and 8x8x8 cell. Each tile
// keeps its origin for the whole search, so an ID recovers both the
// position and the node without storing coordinates per cell.
const (
	tileSlots        = 16 * 16 * 32
	tiledNodes       = tileSlots * 512
	tilesPerBlock    = 128
	pooledBlocks     = 4
	layersPerPage    = 256
	pooledPages      = 15
	overflowPageSize = 256
)

// Flat paths usually visit one Y level of each tile. Allocate each
// horizontal plane only on its first write.
type nodeLayer [64]searchNode

type nodeTile struct {
	origin RelBlockPos
	layers [8]*nodeLayer
}

type overflowNode struct {
	node   searchNode
	packed uint64
}

// Most small searches fit in one allocation. Larger searches can grow
// their tile directory and layers independently.
type firstTiles struct {
	tiles  [32]nodeTile
	layers [32]nodeLayer
}

type nodeIndex struct {
	tiles    [tileSlots]*nodeTile
	blocks   []*[tilesPerBlock]nodeTile
	used     int
	first    *firstTiles
	pages    []*[layersPerPage]nodeLayer
	layers   int
	count    uint32
	sparse   bool
	overflow map[uint64]uint32
	extra    []*[overflowPageSize]overflowNode
}

func (m *nodeIndex) at(id uint32) (*searchNode, RelBlockPos) {
	i := id - 1
	if i >= tiledNodes {
		entry := m.overflowAt(i - tiledNodes)
		p := entry.packed
		return &entry.node, RelBlockPos{X: int16(p >> 32), Y: int32(p), Z: int16(p >> 48)}
	}
	t := m.tiles[i>>9]
	p := t.origin
	p.X += int16(i&3 | i>>3&4)
	p.Z += int16(i >> 2 & 7)
	p.Y += int32(i >> 6 & 7)
	return &t.layers[i>>6&7][i&63], p
}

// has reports whether a search has reached p.
func (m *nodeIndex) has(p RelBlockPos) bool {
	if t := m.tiles[tileSlot(p)]; t != nil && t.origin == tileOrigin(p) {
		layer := t.layers[p.Y&7]
		return layer != nil && layer[tileCell(p)].cameFrom != 0
	}
	_, ok := m.overflow[p.Pack()]
	return ok
}

func tileOrigin(p RelBlockPos) RelBlockPos {
	return RelBlockPos{X: p.X &^ 7, Y: p.Y &^ 7, Z: p.Z &^ 7}
}

func tileSlot(p RelBlockPos) int {
	// Fold the high horizontal bits into the vertical slot. A long flat
	// path then keeps using new tiles when it crosses a 128-block boundary.
	// Slot bits 0..3 are X, 4..7 are Z and 8..12 are the folded Y.
	x, z := uint16(p.X), uint16(p.Z)
	y := uint16(p.Y)<<5 ^ (x^z)<<1
	return int(x>>3&15 | z<<1&0xf0 | y&0x1f00)
}

func (m *nodeIndex) reset() {
	for i := range m.used {
		t := m.tile(i)
		m.tiles[tileSlot(t.origin)] = nil
		clear(t.layers[:])
	}
	m.blocks = trimPooled(m.blocks, pooledBlocks)
	m.pages = trimPooled(m.pages, pooledPages)
	m.layers = 0
	m.count = 0
	m.extra = nil
	m.used = 0
	m.sparse = false
	m.overflow = nil
}

func (m *nodeIndex) tile(i int) *nodeTile {
	if i < len(m.first.tiles) {
		return &m.first.tiles[i]
	}
	i -= len(m.first.tiles)
	return &m.blocks[i/tilesPerBlock][i%tilesPerBlock]
}

func (m *nodeIndex) newTile(slot int, origin RelBlockPos) *nodeTile {
	if m.first == nil {
		m.first = new(firstTiles)
	}
	if m.used == len(m.first.tiles)+len(m.blocks)*tilesPerBlock {
		m.blocks = append(m.blocks, new([tilesPerBlock]nodeTile))
	}
	t := m.tile(m.used)
	m.used++
	t.origin = origin
	m.tiles[slot] = t
	return t
}

func (m *nodeIndex) newLayer() *nodeLayer {
	i := m.layers
	m.layers++
	var layer *nodeLayer
	if i < len(m.first.layers) {
		layer = &m.first.layers[i]
	} else {
		i -= len(m.first.layers)
		if i/layersPerPage == len(m.pages) {
			m.pages = append(m.pages, new([layersPerPage]nodeLayer))
		}
		layer = &m.pages[i/layersPerPage][i%layersPerPage]
	}
	clear(layer[:])
	return layer
}

// relax returns a stable, nonzero ID only when p is new or its cost improves.
func (m *nodeIndex) relax(p RelBlockPos, parent uint32, g float32) (uint32, bool) {
	slot := tileSlot(p)
	t := m.tiles[slot]
	y := p.Y & 7
	if t != nil {
		layer := t.layers[y]
		if layer != nil && t.origin == tileOrigin(p) {
			return m.relaxCell(layer, slot, p, parent, g)
		}
	}
	return m.relaxMissing(slot, p, parent, g)
}

// Group four columns of two rows in each eight-node run. This
// keeps more of a node's horizontal neighbors in the same cache line.
func tileCell(p RelBlockPos) int { return int(p.X&3) | int(p.Z&7)<<2 | int(p.X&4)<<3 }

func (m *nodeIndex) relaxCell(layer *nodeLayer, slot int, p RelBlockPos, parent uint32, g float32) (uint32, bool) {
	cell := tileCell(p)
	node := &layer[cell]
	if node.cameFrom == 0 {
		m.count++
	} else if node.g <= g {
		return 0, false
	}
	*node = searchNode{cameFrom: parent, g: g}
	return uint32(slot<<9|int(p.Y&7)<<6|cell) + 1, true
}

// Keep allocation and alias handling off the common path. A tile
// collision must use overflow even if this particular layer is empty.
func (m *nodeIndex) relaxMissing(slot int, p RelBlockPos, parent uint32, g float32) (uint32, bool) {
	origin := tileOrigin(p)
	t := m.tiles[slot]
	if t == nil {
		// A custom successor can jump to disconnected locations. If
		// tiles remain sparse, keep all further new tiles in overflow.
		// Never promote them later: previously inserted keys must stay visible.
		if m.sparse || m.used >= 64+int(m.count/8) {
			m.sparse = true
			return m.relaxOverflow(p.Pack(), parent, g)
		}
		t = m.newTile(slot, origin)
	} else if t.origin != origin {
		return m.relaxOverflow(p.Pack(), parent, g)
	}
	y := p.Y & 7
	// An existing layer of the matching tile was handled in relax.
	layer := m.newLayer()
	t.layers[y] = layer
	return m.relaxCell(layer, slot, p, parent, g)
}

// Aliases and sparse positions need their full packed keys. Allocate
// their nodes in pages so growth never copies previously recorded paths.
func (m *nodeIndex) overflowAt(i uint32) *overflowNode {
	return &m.extra[i/overflowPageSize][i%overflowPageSize]
}

func (m *nodeIndex) relaxOverflow(key uint64, parent uint32, g float32) (uint32, bool) {
	i, ok := m.overflow[key]
	if !ok {
		if m.overflow == nil {
			m.overflow = make(map[uint64]uint32)
		}
		i = uint32(len(m.overflow))
		if i%overflowPageSize == 0 {
			m.extra = append(m.extra, new([overflowPageSize]overflowNode))
		}
		m.overflow[key] = i
		m.count++
	}
	entry := m.overflowAt(i)
	if ok && entry.node.g <= g {
		return 0, false
	}
	entry.packed = key
	entry.node = searchNode{cameFrom: parent, g: g}
	return tiledNodes + 1 + i, true
}
