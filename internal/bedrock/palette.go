package bedrock

import (
	"encoding/binary"
	"hash/fnv"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// A server numbers block states either by a hash of the name and properties or
// by their place in a list of all states, sorted by a hash of the block's name.
// Custom blocks have states of their own in both.
type blockPalette struct {
	blocks map[string]*customBlock
	hashes map[uint32]customState
	// runs are the places of the custom blocks in the sorted list, lowest first.
	runs []paletteRun
}

type customState struct {
	block *customBlock
	index int
}

type paletteRun struct {
	start, count uint32
	// before counts the custom states up to the end of this run: what a vanilla
	// state after it is shifted by.
	before uint32
	block  *customBlock
}

const (
	maxCustomBlocks = 1 << 14
	maxBlockStates  = 1 << 16
	maxCustomStates = 1 << 19
)

// The first place of every vanilla block in the sorted list.
var vanillaRuns = sync.OnceValue(func() []struct {
	hash uint64
	rid  uint32
} {
	br := world.DefaultBlockRegistry
	br.Finalize()
	var out []struct {
		hash uint64
		rid  uint32
	}
	last := ""
	for rid := range uint32(br.BlockCount()) {
		name, _, _ := br.RuntimeIDToState(rid)
		if name != last {
			last = name
			out = append(out, struct {
				hash uint64
				rid  uint32
			}{nameHash(name), rid})
		}
	}
	return out
})

func nameHash(name string) uint64 {
	h := fnv.New64()
	h.Write([]byte(name))
	return h.Sum64()
}

func newBlockPalette(entries []protocol.BlockEntry, problem func(string, ...any)) *blockPalette {
	p := &blockPalette{blocks: map[string]*customBlock{}, hashes: map[uint32]customState{}}
	if len(entries) == 0 {
		return p
	}
	world.DefaultBlockRegistry.Finalize()
	total := 0
	for _, e := range entries[:min(len(entries), maxCustomBlocks)] {
		if _, ok := world.DefaultBlockRegistry.DefaultProperties(e.Name); ok {
			// Servers also describe the game's own data driven blocks here.
			continue
		}
		b := newCustomBlock(e, problem)
		if total += b.states; total > maxCustomStates {
			problem("custom blocks: more than %d states", maxCustomStates)
			break
		}
		p.blocks[b.name] = b
	}
	var scratch []byte
	for _, name := range slices.Sorted(maps.Keys(p.blocks)) {
		b := p.blocks[name]
		for i := range b.states {
			var h uint32
			h, scratch = stateHash(b.name, b.properties(i), scratch)
			p.hashes[h] = customState{b, i}
		}
		p.runs = append(p.runs, paletteRun{count: uint32(b.states), block: b})
	}
	sort.SliceStable(p.runs, func(i, j int) bool { return nameHash(p.runs[i].block.name) < nameHash(p.runs[j].block.name) })
	vanilla := vanillaRuns()
	count := uint32(world.DefaultBlockRegistry.BlockCount())
	before := uint32(0)
	for i := range p.runs {
		r := &p.runs[i]
		h := nameHash(r.block.name)
		at := sort.Search(len(vanilla), func(k int) bool { return vanilla[k].hash > h })
		r.start = before + count
		if at < len(vanilla) {
			r.start = before + vanilla[at].rid
		}
		before += r.count
		r.before = before
	}
	return p
}

// A state as the client knows it. Vanilla states have no custom block.
type blockState struct {
	name   string
	props  map[string]any
	custom *customBlock
	index  int
}

func (p *blockPalette) state(raw uint32, hashed bool) (blockState, bool) {
	br := world.DefaultBlockRegistry
	br.Finalize()
	if hashed {
		if p != nil {
			if c, ok := p.hashes[raw]; ok {
				return blockState{c.block.name, c.block.properties(c.index), c.block, c.index}, true
			}
		}
		rid, ok := br.HashToRuntimeID(raw)
		if !ok {
			return blockState{}, false
		}
		raw = rid
	} else if p != nil {
		at := sort.Search(len(p.runs), func(i int) bool { return p.runs[i].start > raw }) - 1
		if at >= 0 {
			r := p.runs[at]
			if raw < r.start+r.count {
				i := int(raw - r.start)
				return blockState{r.block.name, r.block.properties(i), r.block, i}, true
			}
			raw -= r.before
		}
	}
	name, props, ok := br.RuntimeIDToState(raw)
	return blockState{name: name, props: props}, ok
}

// network gives the id a server uses for a state.
func (p *blockPalette) network(name string, props map[string]any, hashed bool) (uint32, bool) {
	br := world.DefaultBlockRegistry
	br.Finalize()
	if p != nil {
		if b := p.blocks[name]; b != nil {
			i := b.find(props)
			if hashed {
				h, _ := stateHash(b.name, b.properties(i), nil)
				return h, true
			}
			for _, r := range p.runs {
				if r.block == b {
					return r.start + uint32(i), true
				}
			}
		}
	}
	rid, ok := br.StateToRuntimeID(name, props)
	if !ok {
		return 0, false
	}
	if hashed {
		return br.RuntimeIDToHash(rid)
	}
	shift := uint32(0)
	if p != nil {
		for _, r := range p.runs {
			if rid+shift < r.start {
				break
			}
			shift = r.before
		}
	}
	return rid + shift, true
}

// stateHash is FNV-1a over the state's little-endian NBT with sorted keys.
func stateHash(name string, props map[string]any, data []byte) (uint32, []byte) {
	str := func(s string) {
		data = binary.LittleEndian.AppendUint16(data, uint16(len(s)))
		data = append(data, s...)
	}
	data = append(data[:0], 10, 0, 0, 8)
	str("name")
	str(name)
	data = append(data, 10)
	str("states")
	for _, k := range slices.Sorted(maps.Keys(props)) {
		switch v := props[k].(type) {
		case string:
			data = append(data, 8)
			str(k)
			str(v)
		case uint8:
			data = append(data, 1)
			str(k)
			data = append(data, v)
		case int32:
			data = append(data, 3)
			str(k)
			data = binary.LittleEndian.AppendUint32(data, uint32(v))
		}
	}
	data = append(data, 0, 0)
	h := fnv.New32a()
	h.Write(data)
	return h.Sum32(), data
}

// stateName is how logs and scripts write a state: name[a=1,b=x].
func stateName(name string, props map[string]any) string {
	if len(props) == 0 {
		return name
	}
	parts := make([]string, 0, len(props))
	for _, k := range slices.Sorted(maps.Keys(props)) {
		v := "?"
		switch x := props[k].(type) {
		case string:
			v = x
		case uint8:
			v = [2]string{"false", "true"}[min(x, 1)]
		case int32:
			v = formatNumber(float64(x))
		}
		parts = append(parts, k+"="+v)
	}
	return name + "[" + strings.Join(parts, ",") + "]"
}
