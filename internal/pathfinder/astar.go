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
	pos      RelBlockPos
	cameFrom uint32
	g        float32
}

type searchState struct {
	open  openSet
	nodes []searchNode
	index nodeIndex
}

const maxPooledNodes = 1 << 17

var searchStates = keptPool[searchState]{limit: 4, fresh: func() *searchState { return &searchState{} }}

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
		// hundreds of bots share the pool, so the state of a huge search is
		// left to the collector rather than kept
		if cap(st.nodes) > maxPooledNodes {
			return
		}
		st.open.reset()
		st.nodes = st.nodes[:0]
		st.index.reset()
		searchStates.put(st)
	}()

	st.open.push(weightedNode{})
	st.nodes = append(st.nodes, searchNode{pos: start, cameFrom: noParent})
	st.index.getOrInsert(start.Pack(), 0)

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
		node := st.nodes[current.index]
		if current.g > node.g {
			continue
		}
		numNodes++

		if success(node.pos) {
			return Path{
				Movements: reconstructPath(st.nodes, current.index, successors),
				Cost:      current.g,
				NumNodes:  numNodes,
			}
		}

		for _, edge := range successors(node.pos) {
			tentative := current.g + edge.Cost
			index, existed := st.index.getOrInsert(edge.Target.Pack(), uint32(len(st.nodes)))
			if existed {
				if st.nodes[index].g <= tentative {
					continue
				}
				st.nodes[index].cameFrom = current.index
				st.nodes[index].g = tentative
			} else {
				st.nodes = append(st.nodes, searchNode{pos: edge.Target, cameFrom: current.index, g: tentative})
			}
			h := heuristic(edge.Target)
			st.open.push(weightedNode{f: tentative + h, g: tentative, index: index})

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
		Movements: reconstructPath(st.nodes, bestPaths[best], successors),
		IsPartial: true,
		Cost:      bestScores[best],
		NumNodes:  numNodes,
	}
}

// reconstructPath walks back from index and finds each step's move again,
// the cheapest edge between the two nodes, since nodes do not keep it.
func reconstructPath(nodes []searchNode, index uint32, successors func(RelBlockPos) []Edge) []Movement {
	var path []Movement
	for int(index) < len(nodes) {
		node := nodes[index]
		if node.cameFrom == noParent {
			break
		}
		from := nodes[node.cameFrom].pos
		var best *Move
		found := false
		bestCost := float32(math.Inf(1))
		for _, edge := range successors(from) {
			if edge.Target == node.pos && edge.Cost < bestCost {
				bestCost = edge.Cost
				best = edge.Move
				found = true
			}
		}
		if !found {
			return nil
		}
		path = append(path, Movement{Target: node.pos, Move: best})
		index = node.cameFrom
	}
	slices.Reverse(path)
	return path
}

// nodeIndex maps packed positions to node indices with open addressing.
// Indices are insertion order, as in azalea's IndexMap, so the hash does not
// affect the search. Keys and values share a slot so that a probe touches
// one cache line.
type nodeIndex struct {
	slots []nodeSlot
	count int
	shift uint
}

type nodeSlot struct {
	key uint64
	val uint32
}

const nodeIndexMinBits = 12

func (m *nodeIndex) reset() {
	if m.count == 0 {
		return
	}
	clear(m.slots)
	m.count = 0
}

func (m *nodeIndex) init(bitCount uint) {
	m.slots = make([]nodeSlot, 1<<bitCount)
	m.shift = 64 - bitCount
	m.count = 0
}

func (m *nodeIndex) slot(key uint64) uint64 { return (key * 0x9E3779B97F4A7C15) >> m.shift }

// getOrInsert returns the index stored for key, or stores value and returns
// it with existed false. Stored values are index+1 so that zero is empty.
func (m *nodeIndex) getOrInsert(key uint64, value uint32) (uint32, bool) {
	if m.slots == nil {
		m.init(nodeIndexMinBits)
	}
	if (m.count+1)*4 > len(m.slots)*3 {
		m.grow()
	}
	mask := uint64(len(m.slots) - 1)
	for i := m.slot(key); ; i = (i + 1) & mask {
		s := &m.slots[i]
		if s.val == 0 {
			s.key = key
			s.val = value + 1
			m.count++
			return value, false
		}
		if s.key == key {
			return s.val - 1, true
		}
	}
}

func (m *nodeIndex) grow() {
	old := m.slots
	m.init(uint(64-m.shift) + 1)
	mask := uint64(len(m.slots) - 1)
	for _, s := range old {
		if s.val == 0 {
			continue
		}
		i := m.slot(s.key)
		for m.slots[i].val != 0 {
			i = (i + 1) & mask
		}
		m.slots[i] = s
		m.count++
	}
}
