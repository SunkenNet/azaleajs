package pathfinder

import (
	"math"
	"slices"
	"testing"
)

func TestRadixOrder(t *testing.T) {
	var h radixHeap
	// Exercise all digit positions, mixed buckets and ties, including
	// a reset with entries still pending.
	for _, drain := range []bool{false, true} {
		var want []radixItem
		for shift := 0; shift < 32; shift += 2 {
			for _, digit := range []uint32{3, 1, 2, 0, 1, 3} {
				key := digit << shift
				item := radixItem{key: key, index: uint32(len(want))}
				h.push(key, 0, item.index)
				want = append(want, item)
			}
		}
		slices.SortFunc(want, func(a, b radixItem) int {
			if a.key < b.key {
				return -1
			}
			if a.key > b.key {
				return 1
			}
			return int(b.index) - int(a.index)
		})
		for i, item := range want {
			if !drain && i == 40 {
				break
			}
			if got, ok := h.pop(); !ok || got != item {
				t.Fatalf("pop %d = %+v, %v, want %+v", i, got, ok, item)
			}
		}
		h.reset()
		if _, ok := h.pop(); ok {
			t.Fatal("entry survived reset")
		}
	}
}

func TestOpenSetBelowTop(t *testing.T) {
	var q openSet
	q.push(weightedNode{f: 5})
	q.push(weightedNode{f: 6, index: 1})
	q.push(weightedNode{f: 6, index: 2})
	q.pop()
	q.push(weightedNode{f: 5, index: 3})
	q.push(weightedNode{f: 4, index: 4})
	q.push(weightedNode{f: 4, g: 1, index: 5})
	for _, want := range []uint32{5, 4, 3, 2, 1} {
		if got, ok := q.pop(); !ok || got.index != want {
			t.Fatalf("pop = %+v, %v, want index %d", got, ok, want)
		}
	}
	if _, ok := q.pop(); ok {
		t.Fatal("expected empty queue")
	}
}

func TestXZHeuristicRounding(t *testing.T) {
	coords := []float32{0, 1, -1, 2, -17, 32767, -32768, 1 << 24, 1<<24 + 2, -1 << 31}
	for _, dx := range coords {
		for _, dz := range coords {
			x, z := abs32f(dx), abs32f(dz)
			if x > z {
				x, z = z, x
			}
			want := (float32(x*sqrt2) + (z - x)) * CostHeuristic
			if got := xzHeuristic(dx, dz); math.Float32bits(got) != math.Float32bits(want) {
				t.Fatalf("xzHeuristic(%v,%v) = %v, want %v", dx, dz, got, want)
			}
		}
	}
}

func TestPartialScoreBound(t *testing.T) {
	start, target := RelBlockPos{}, RelBlockPos{X: 1}
	for _, tc := range []struct {
		g, h, want float32
		steps      int
	}{
		{30, 8, 10, 0},                // even the largest coefficient only ties
		{30, 7.98, 7.98 + 30.0/15, 1}, // only the largest coefficient improves
		{-1.5, 10.5, 9.5, 1},          // for negative costs the smallest coefficient wins
	} {
		path := AStar(start, func(p RelBlockPos) float32 {
			if p == start {
				return 10
			}
			return tc.h
		},
			func(p RelBlockPos) []Edge {
				if p == start {
					return []Edge{{Target: target, Cost: tc.g}}
				}
				return nil
			},
			func(RelBlockPos) bool { return false }, TimeoutNodes(100), TimeoutNodes(100))
		if !path.IsPartial || path.Cost != tc.want || len(path.Movements) != tc.steps {
			t.Errorf("g=%v h=%v: got %+v, want score %v and %d steps", tc.g, tc.h, path, tc.want, tc.steps)
		}
	}
}

func TestRadixReuseIdleBucket(t *testing.T) {
	var h radixHeap
	h.push(0, 0, 0)
	h.pop()
	// Leave a large idle buffer at a high digit, then grow a lower
	// bucket while another bucket still has pending entries.
	const count = 4096
	h.buckets[63] = make([]radixItem, 0, count)
	buffer := &h.buckets[63][:1][0]
	for i := range count {
		h.push(1, 0, uint32(i))
		h.push(2, 0, uint32(i))
	}
	if &h.buckets[1][0] != buffer {
		t.Fatal("idle storage was not reused")
	}
	for _, key := range []uint32{1, 2} {
		for i := count - 1; i >= 0; i-- {
			got, ok := h.pop()
			if !ok || got.index != uint32(i) || got.key != key {
				t.Fatalf("want key %d index %d, got %+v", key, i, got)
			}
		}
	}
}
