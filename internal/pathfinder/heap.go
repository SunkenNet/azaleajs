package pathfinder

import (
	"cmp"
	"math"
	"math/bits"
)

// weightedNode is an open-set entry: the node's f and g scores and its index
// in the node map.
type weightedNode struct {
	f, g  float32
	index uint32
}

// totalOrder is the key f32::total_cmp compares by.
func totalOrder(f float32) int32 {
	b := int32(math.Float32bits(f))
	return b ^ int32(uint32(b>>31)>>1)
}

// compareNodes is WeightedNode's Ord: a lower f is greater, so the max-heap
// pops it first, and among equal f a higher g is greater.
func compareNodes(a, b weightedNode) int {
	if c := cmp.Compare(totalOrder(b.f), totalOrder(a.f)); c != 0 {
		return c
	}
	return cmp.Compare(totalOrder(a.g), totalOrder(b.g))
}

// binaryHeap is std's BinaryHeap with its exact sift order, so equal
// elements come out in the same order as in Rust.
type binaryHeap struct{ data []weightedNode }

func (h *binaryHeap) push(item weightedNode) {
	h.data = append(h.data, item)
	h.siftUp(0, len(h.data)-1)
}

func (h *binaryHeap) pop() (weightedNode, bool) {
	n := len(h.data)
	if n == 0 {
		return weightedNode{}, false
	}
	item := h.data[n-1]
	h.data = h.data[:n-1]
	if n-1 > 0 {
		item, h.data[0] = h.data[0], item
		h.siftDownToBottom(0)
	}
	return item, true
}

func (h *binaryHeap) siftUp(start, pos int) int {
	elem := h.data[pos]
	for pos > start {
		parent := (pos - 1) / 2
		if compareNodes(elem, h.data[parent]) <= 0 {
			break
		}
		h.data[pos] = h.data[parent]
		pos = parent
	}
	h.data[pos] = elem
	return pos
}

func (h *binaryHeap) siftDownToBottom(pos int) {
	end := len(h.data)
	start := pos
	elem := h.data[pos]
	child := 2*pos + 1
	for end >= 2 && child <= end-2 {
		if compareNodes(h.data[child], h.data[child+1]) <= 0 {
			child++
		}
		h.data[pos] = h.data[child]
		pos = child
		child = 2*pos + 1
	}
	if child == end-1 {
		h.data[pos] = h.data[child]
		pos = child
	}
	h.data[pos] = elem
	h.siftUp(start, pos)
}

type radixItem struct {
	key   uint32
	g     float32
	index uint32
}

// radixHeap is the radix-heap crate's RadixHeapMap keyed by
// Reverse(f.to_bits()): a monotone min-heap on the f bits whose buckets pop
// last-in first-out, as the crate's Vec buckets do.
type radixHeap struct {
	top      uint32
	hasTop   bool
	buckets  [64][]radixItem
	occupied uint64 // pending buckets above the current minimum
	current  int    // bucket holding ties at top
}

// For keys larger than top, use the most
// significant differing base-four digit and its value in the key.
// The digit increases, so it is nonzero. Once top reaches a bucket,
// its remaining entries differ only in lower digits.
func radixDistance(key, top uint32) int {
	shift := uint32(bits.Len32(key^top)-1) &^ 1
	return int(shift*2 + ((key >> shift) & 3))
}

// As the minimum advances, large buckets empty and their entries
// move to lower digits. Swap with an idle buffer before allocating.
// The bucket being redistributed still has its original length.
func (h *radixHeap) growBucket(bucket *[]radixItem) {
	items := *bucket
	size := max(8, 2*len(items))
	if size >= 2048 {
		for i := len(h.buckets) - 1; i >= 0; i-- {
			b := h.buckets[i]
			if len(b) == 0 && cap(b) >= size {
				next := b[:len(items)]
				copy(next, items)
				h.buckets[i] = items[:0]
				*bucket = next
				return
			}
		}
	}
	next := make([]radixItem, len(items), size)
	copy(next, items)
	*bucket = next
}

func (h *radixHeap) addToBucket(bucket *[]radixItem, item radixItem) {
	if len(*bucket) == cap(*bucket) {
		h.growBucket(bucket)
	}
	*bucket = append(*bucket, item)
}

func (h *radixHeap) push(key uint32, g float32, index uint32) {
	item := radixItem{key, g, index}
	if h.hasTop {
		d := h.current
		if key != h.top {
			d = radixDistance(key, h.top)
			h.occupied |= 1 << d
		}
		h.addToBucket(&h.buckets[d], item)
		return
	}
	h.buckets[0] = append(h.buckets[0], item)
}

func (h *radixHeap) pop() (radixItem, bool) {
	if (!h.hasTop || len(h.buckets[h.current]) == 0) && !h.constrain() {
		return radixItem{}, false
	}
	bucket := h.buckets[h.current]
	last := len(bucket) - 1
	item := bucket[last]
	h.buckets[h.current] = bucket[:last]
	return item, true
}

// Reuse the selected bucket for ties at the new minimum. While that
// minimum is current no larger key can land here: it must differ in
// another digit or have a larger value in this one.
func (h *radixHeap) constrain() bool {
	if h.hasTop {
		if h.occupied == 0 {
			return false
		}
		h.current = bits.TrailingZeros64(h.occupied)
		h.occupied &= h.occupied - 1
	} else if len(h.buckets[0]) == 0 {
		return false
	}
	items := h.buckets[h.current]
	top := items[0].key
	var different uint32
	for _, item := range items[1:] {
		different |= top ^ item.key
		top = min(top, item.key)
	}
	h.top, h.hasTop = top, true
	if different == 0 {
		return true
	}
	ties := items[:0]
	mask := h.occupied
	for _, item := range items {
		if item.key == top {
			ties = append(ties, item)
			continue
		}
		d := radixDistance(item.key, top)
		mask |= 1 << d
		h.addToBucket(&h.buckets[d], item)
	}
	h.occupied = mask
	h.buckets[h.current] = ties
	return true
}

func (h *radixHeap) reset() {
	h.top, h.hasTop = 0, false
	h.buckets[h.current] = h.buckets[h.current][:0]
	h.current = 0
	for mask := h.occupied; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		h.buckets[i] = h.buckets[i][:0]
	}
	h.occupied = 0
}

// openSet is azalea's PathfinderHeap: the radix heap, with a binary heap for
// the nodes whose f is below the radix heap's top, which happens when the
// heuristic overestimates.
type openSet struct {
	radix  radixHeap
	binary binaryHeap
}

func (s *openSet) push(item weightedNode) {
	if s.radix.hasTop {
		key := math.Float32bits(item.f)
		top := s.radix.top
		// A key below the top would make the radix heap panic in Rust; it
		// only happens for negative f, so that goes to the binary heap too.
		if item.f < math.Float32frombits(top) || key < top {
			s.binary.push(item)
			return
		}
	}
	s.radix.push(math.Float32bits(item.f), item.g, item.index)
}

func (s *openSet) pop() (weightedNode, bool) {
	if len(s.binary.data) != 0 {
		return s.binary.pop()
	}
	item, ok := s.radix.pop()
	if !ok {
		return weightedNode{}, false
	}
	return weightedNode{f: math.Float32frombits(item.key), g: item.g, index: item.index}, true
}

func (s *openSet) reset() {
	s.radix.reset()
	s.binary.data = s.binary.data[:0]
}
