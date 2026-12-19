package physics

import (
	"math"
	"slices"

	"azaleajs/internal/core"
)

type mergerKind uint8

const (
	mergerIdentical mergerKind = iota
	mergerNonOverlapping
	mergerIndirect
)

// indexMerger pairs the cells of two coordinate lists along one axis. azalea
// also has a discrete-cube merger, but never builds one, so it is left out.
type indexMerger struct {
	kind          mergerKind
	coords        []float64
	lower, upper  []float64
	swap          bool
	result        []float64
	firstIndices  []int
	secondIndices []int
	resultLength  int
}

func createIndexMerger(coords1, coords2 []float64, opTrueFalse, opFalseTrue bool) *indexMerger {
	last1, last2 := len(coords1)-1, len(coords2)-1
	switch {
	case coords1[last1] < coords2[0]-core.Epsilon:
		return &indexMerger{kind: mergerNonOverlapping, lower: coords1, upper: coords2}
	case coords2[last2] < coords1[0]-core.Epsilon:
		return &indexMerger{kind: mergerNonOverlapping, lower: coords2, upper: coords1, swap: true}
	case last1 == last2 && slices.Equal(coords1, coords2):
		return &indexMerger{kind: mergerIdentical, coords: coords1}
	}
	return newIndirectMerger(coords1, coords2, opTrueFalse, opFalseTrue)
}

func newIndirectMerger(coords1, coords2 []float64, opTrueFalse, opFalseTrue bool) *indexMerger {
	last := math.NaN()
	n1, n2 := len(coords1), len(coords2)
	total := n1 + n2
	result := make([]float64, total)
	first := make([]int, total)
	second := make([]int, total)
	skipFirstOnly := !opTrueFalse
	skipSecondOnly := !opFalseTrue
	count, i1, i2 := 0, 0, 0
	for {
		var fromFirst bool
		for {
			end1, end2 := i1 >= n1, i2 >= n2
			if end1 && end2 {
				return &indexMerger{
					kind:          mergerIndirect,
					result:        result,
					firstIndices:  first,
					secondIndices: second,
					resultLength:  max(1, count),
				}
			}
			fromFirst = !end1 && (end2 || coords1[i1] < coords2[i2]+core.Epsilon)
			if fromFirst {
				i1++
				if !skipFirstOnly || i2 != 0 && !end2 {
					break
				}
			} else {
				i2++
				if !skipSecondOnly || i1 != 0 && !end1 {
					break
				}
			}
		}
		idx1, idx2 := i1-1, i2-1
		var value float64
		if fromFirst {
			value = coords1[idx1]
		} else {
			value = coords2[idx2]
		}
		if math.IsNaN(last) || last < value-core.Epsilon {
			result[count] = value
			first[count] = idx1
			second[count] = idx2
			count++
			last = value
		} else {
			first[count-1] = idx1
			second[count-1] = idx2
		}
	}
}

func (m *indexMerger) list() []float64 {
	switch m.kind {
	case mergerIdentical:
		return slices.Clone(m.coords)
	case mergerNonOverlapping:
		return slices.Concat(m.lower, m.upper)
	}
	if m.resultLength <= 1 {
		return []float64{}
	}
	return slices.Clone(m.result[:m.resultLength])
}

func (m *indexMerger) size() int {
	switch m.kind {
	case mergerIdentical:
		return len(m.coords)
	case mergerNonOverlapping:
		return len(m.lower) + len(m.upper)
	}
	return m.resultLength
}

func (m *indexMerger) forMergedIndexes(consumer func(first, second, result int32) bool) bool {
	switch m.kind {
	case mergerIdentical:
		for i := range len(m.coords) - 1 {
			if !consumer(int32(i), int32(i), int32(i)) {
				return false
			}
		}
		return true
	case mergerNonOverlapping:
		if m.swap {
			return forNonSwappedIndexes(m.lower, m.upper, func(a, b, c int32) bool { return consumer(b, a, c) })
		}
		return forNonSwappedIndexes(m.lower, m.upper, consumer)
	}
	for i := range m.resultLength - 1 {
		if !consumer(int32(m.firstIndices[i]), int32(m.secondIndices[i]), int32(i)) {
			return false
		}
	}
	return true
}

func forNonSwappedIndexes(lower, upper []float64, consumer func(first, second, result int32) bool) bool {
	n := len(lower)
	for i := range n {
		if !consumer(int32(i), -1, int32(i)) {
			return false
		}
	}
	for j := range len(upper) - 1 {
		if !consumer(int32(n-1), int32(j), int32(n+j)) {
			return false
		}
	}
	return true
}
