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
	packed   uint64 // RelBlockPos.Pack keeps the whole node at 16 bytes
	cameFrom uint32
	g        float32
}

func (n *searchNode) position() RelBlockPos {
	return RelBlockPos{X: int16(n.packed >> 32), Y: int32(n.packed), Z: int16(n.packed >> 48)}
}

type searchState struct {
	open  openSet
	nodes searchNodes
	index nodeIndex
}

const maxPooledNodes = 1 << 17

var searchStates = keptPool[searchState]{limit: 4, fresh: func() *searchState { return &searchState{} }}

// A large mining search can still return an ordinary search's worth of
// pages. Drop the surplus and large frontier buffers before pooling.
func (st *searchState) reset() {
	if st.nodes.count > maxPooledNodes {
		st.nodes.pages = trimPooled(st.nodes.pages, maxPooledNodes>>nodePageBits)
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
	st.nodes.count = 0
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
	return aStar(start, heuristic, successors, success, minTimeout, maxTimeout, nil)
}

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
) Path {
	started := time.Now()
	st := searchStates.get()
	defer func() {
		st.reset()
		searchStates.put(st)
	}()

	st.open.push(weightedNode{})
	st.nodes.add(searchNode{packed: start.Pack(), cameFrom: noParent})
	st.index.getOrInsert(start, 0)

	var bestPaths [7]uint32
	var bestScores [7]float32
	h0 := heuristic(start)
	for i := range bestScores {
		bestScores[i] = h0
	}

	numNodes := 0
	for {
		current, ok := st.open.pop()
		if !ok {
			break
		}
		node := st.nodes.at(current.index)
		if current.g > node.g {
			continue
		}
		numNodes++

		pos := node.position()
		if success(pos) {
			return Path{
				Movements: reconstructPath(&st.nodes, current.index, successors),
				Cost:      current.g,
				NumNodes:  numNodes,
			}
		}

		for _, edge := range successors(pos) {
			tentative := current.g + edge.Cost
			index, existed := st.index.getOrInsert(edge.Target, st.nodes.count)
			if existed {
				target := st.nodes.at(index)
				if target.g <= tentative {
					continue
				}
				target.cameFrom = current.index
				target.g = tentative
			} else {
				st.nodes.add(searchNode{packed: edge.Target.Pack(), cameFrom: current.index, g: tentative})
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
			if bestPaths[6] != 0 || maxTimeout.reached(started, numNodes) {
				break
			}
		}
	}

	best := 0
	for i, node := range bestPaths {
		if node != 0 {
			best = i
			break
		}
	}
	return Path{
		Movements: reconstructPath(&st.nodes, bestPaths[best], successors),
		IsPartial: true,
		Cost:      bestScores[best],
		NumNodes:  numNodes,
	}
}

// reconstructPath walks back from index and finds each step's move again,
// the cheapest edge between the two nodes, since nodes do not keep it.
func reconstructPath(nodes *searchNodes, index uint32, successors func(RelBlockPos) []Edge) []Movement {
	var path []Movement
	for index < nodes.count {
		node := nodes.at(index)
		if node.cameFrom == noParent {
			break
		}
		from := nodes.at(node.cameFrom).position()
		target := node.position()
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

// Stable pages keep growing searches from copying all their existing nodes.
// The open set and parent links still use the original insertion order.
const nodePageBits = 12

type nodePage [1 << nodePageBits]searchNode

type searchNodes struct {
	pages []*nodePage
	count uint32
}

func (n *searchNodes) at(i uint32) *searchNode {
	return &n.pages[i>>nodePageBits][i&((1<<nodePageBits)-1)]
}

func (n *searchNodes) add(node searchNode) {
	if int(n.count>>nodePageBits) == len(n.pages) {
		if n.count < maxPooledNodes {
			n.pages = append(n.pages, new(nodePage))
		} else {
			// Pages above the pool limit are discarded together.
			group := new([4]nodePage)
			for i := range group {
				n.pages = append(n.pages, &group[i])
			}
		}
	}
	*n.at(n.count) = node
	n.count++
}

// A search usually explores neighboring cells. Each occupied 8x8x8 tile
// has a direct index for those cells. Keep the first tile at each directory
// slot for the whole search. Distant tiles that alias it use exact keys in
// overflow, so no insertion can hide an earlier node.
type nodeTile struct {
	origin RelBlockPos
	ids    [512]uint32 // index + 1, zero means unseen
}

type nodeIndex struct {
	// Cover 256 vertical blocks before tall mining searches spill into the map.
	tiles    [16 * 16 * 32]*nodeTile
	blocks   []*[16]nodeTile
	used     int
	sparse   bool
	overflow map[uint64]uint32
}

func tileSlot(p RelBlockPos) int {
	// Fold the high horizontal bits into the vertical slot. A long flat
	// path then keeps using new tiles when it crosses a 128-block boundary.
	y := (p.Y >> 3) ^ int32(p.X>>7) ^ int32(p.Z>>7)
	return int(p.X>>3&15) | int(p.Z>>3&15)<<4 | int(y&31)<<8
}

func (m *nodeIndex) reset() {
	for i := range m.used {
		t := &m.blocks[i/16][i%16]
		m.tiles[tileSlot(t.origin)] = nil
	}
	m.blocks = trimPooled(m.blocks, 32)
	m.used = 0
	m.sparse = false
	m.overflow = nil
}

func (m *nodeIndex) newTile(slot int, origin RelBlockPos) *nodeTile {
	if m.used/16 == len(m.blocks) {
		m.blocks = append(m.blocks, new([16]nodeTile))
	}
	t := &m.blocks[m.used/16][m.used%16]
	m.used++
	clear(t.ids[:])
	t.origin = origin
	m.tiles[slot] = t
	return t
}

func (m *nodeIndex) getOrInsert(p RelBlockPos, value uint32) (uint32, bool) {
	slot := tileSlot(p)
	origin := RelBlockPos{X: p.X &^ 7, Y: p.Y &^ 7, Z: p.Z &^ 7}
	t := m.tiles[slot]
	if t == nil {
		// A custom successor can jump to disconnected locations. If
		// tiles remain sparse, keep all further new tiles in overflow.
		// Never promote them later: previously inserted keys must stay visible.
		if m.sparse || m.used >= 64+int(value/8) {
			m.sparse = true
			return m.insertOverflow(p.Pack(), value)
		}
		t = m.newTile(slot, origin)
	} else if t.origin != origin {
		return m.insertOverflow(p.Pack(), value)
	}
	cell := int(p.X&7) | int(p.Z&7)<<3 | int(p.Y&7)<<6
	if id := t.ids[cell]; id != 0 {
		return id - 1, true
	}
	t.ids[cell] = value + 1
	return value, false
}

func (m *nodeIndex) insertOverflow(key uint64, value uint32) (uint32, bool) {
	if id, ok := m.overflow[key]; ok {
		return id, true
	}
	if m.overflow == nil {
		m.overflow = make(map[uint64]uint32)
	}
	m.overflow[key] = value
	return value, false
}
