package mesh

import (
	"sync"

	"azaleajs/internal/block"
	"azaleajs/internal/registry"
)

type stateFlags uint8

const (
	flagAir stateFlags = 1 << iota
	flagCollisionFull
	flagOccludes
	flagWater
)

var flagsTable = sync.OnceValue(func() []stateFlags {
	table := make([]stateFlags, block.StateCount)
	for id := range table {
		state := block.State(id)
		var f stateFlags
		if state.IsAir() {
			f |= flagAir
		}
		full := state.IsCollisionFull()
		if full {
			f |= flagCollisionFull
		}
		if full && CanOcclude(state) {
			f |= flagOccludes
		}
		if state.Block() == registry.BlockKindWater {
			f |= flagWater
		}
		table[id] = f
	}
	return table
})

func flagsOf(table []stateFlags, state block.State) stateFlags {
	if int(state) < len(table) {
		return table[state]
	}
	return 0
}

func CanOcclude(state block.State) bool { return state.Flags().Has(block.FlagCanOcclude) }
