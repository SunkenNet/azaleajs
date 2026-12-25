// Package block holds every block state of Java Edition 26.4.1: which block a
// state belongs to, its property values, each block's default state, and the
// behaviour, shapes, light and fluid of every state.
//
// A block's states are contiguous ids. Its properties are sorted by name and
// the last one varies fastest, so property values are mixed-radix digits of
// the state's offset from the block's first state.
package block

import (
	"slices"
	"strconv"
	"strings"

	"azaleajs/internal/registry"
)

type State uint32

type Property uint16

// Value is the index of a property value in Property.Values.
type Value uint8

type PropertyKind uint8

const (
	PropertyBool PropertyKind = iota
	PropertyInt
	PropertyEnum
)

type propertyInfo struct {
	name   string
	kind   PropertyKind
	min    int
	values []string
}

type blockInfo struct {
	first     uint32
	count     uint32
	def       uint32
	propStart uint16
	propCount uint8
}

var (
	stateBlocks  [StateCount]uint16
	blockStrides [len(blockProperties)]uint32
)

func init() {
	for k := range blockInfos {
		info := &blockInfos[k]
		for s := info.first; s < info.first+info.count; s++ {
			stateBlocks[s] = uint16(k)
		}
		stride := uint32(1)
		for i := int(info.propCount) - 1; i >= 0; i-- {
			at := int(info.propStart) + i
			blockStrides[at] = stride
			stride *= uint32(len(properties[blockProperties[at]].values))
		}
	}
}

func (p Property) Name() string { return properties[p].name }

func (p Property) Kind() PropertyKind { return properties[p].kind }

// Values lists the property's values in the game's order. Do not modify it.
func (p Property) Values() []string { return properties[p].values }

func (p Property) Valid() bool { return p < propertyCount }

func (p Property) ValueOf(name string) (Value, bool) {
	i := slices.Index(properties[p].values, name)
	return Value(max(i, 0)), i >= 0
}

func (p Property) String() string { return properties[p].name }

func (s State) Valid() bool { return s < StateCount }

func (s State) Block() registry.BlockKind {
	if s >= StateCount {
		return registry.BlockKindAir
	}
	return registry.BlockKind(stateBlocks[s])
}

func (s State) IsDefault() bool { return s < StateCount && blockInfos[stateBlocks[s]].def == uint32(s) }

func Default(k registry.BlockKind) State {
	if !k.Valid() {
		return 0
	}
	return State(blockInfos[k].def)
}

func States(k registry.BlockKind) (first State, count int) {
	if !k.Valid() {
		return 0, 0
	}
	return State(blockInfos[k].first), int(blockInfos[k].count)
}

// Properties lists the block's properties sorted by name. Do not modify it.
func Properties(k registry.BlockKind) []Property {
	if !k.Valid() {
		return nil
	}
	info := &blockInfos[k]
	return blockProperties[info.propStart : int(info.propStart)+int(info.propCount)]
}

func PropertyOf(k registry.BlockKind, name string) (Property, bool) {
	for _, p := range Properties(k) {
		if properties[p].name == name {
			return p, true
		}
	}
	return 0, false
}

func (s State) Properties() []Property { return Properties(s.Block()) }

func (s State) slot(p Property) (info *blockInfo, at int, ok bool) {
	if s >= StateCount {
		return nil, 0, false
	}
	info = &blockInfos[stateBlocks[s]]
	for i := int(info.propStart); i < int(info.propStart)+int(info.propCount); i++ {
		if blockProperties[i] == p {
			return info, i, true
		}
	}
	return nil, 0, false
}

func (s State) Get(p Property) (Value, bool) {
	info, at, ok := s.slot(p)
	if !ok {
		return 0, false
	}
	n := uint32(len(properties[p].values))
	return Value((uint32(s) - info.first) / blockStrides[at] % n), true
}

func (s State) With(p Property, v Value) (State, bool) {
	info, at, ok := s.slot(p)
	if !ok || int(v) >= len(properties[p].values) {
		return s, false
	}
	stride := blockStrides[at]
	n := uint32(len(properties[p].values))
	cur := (uint32(s) - info.first) / stride % n
	return State(uint32(s) - cur*stride + uint32(v)*stride), true
}

func (s State) ValueName(p Property) (string, bool) {
	v, ok := s.Get(p)
	if !ok {
		return "", false
	}
	return properties[p].values[v], true
}

func (s State) Bool(p Property) (value, ok bool) {
	if properties[p].kind != PropertyBool {
		return false, false
	}
	v, ok := s.Get(p)
	return ok && properties[p].values[v] == "true", ok
}

func (s State) WithBool(p Property, value bool) (State, bool) {
	if properties[p].kind != PropertyBool {
		return s, false
	}
	v, _ := p.ValueOf(strconv.FormatBool(value))
	return s.With(p, v)
}

func (s State) Int(p Property) (int, bool) {
	if properties[p].kind != PropertyInt {
		return 0, false
	}
	v, ok := s.Get(p)
	return properties[p].min + int(v), ok
}

func (s State) WithInt(p Property, value int) (State, bool) {
	if properties[p].kind != PropertyInt || value < properties[p].min {
		return s, false
	}
	return s.With(p, Value(value-properties[p].min))
}

// Lookup is the state of block k with the named property values; properties
// left out keep the default state's values.
func Lookup(k registry.BlockKind, values map[string]string) (State, bool) {
	s := Default(k)
	if !k.Valid() {
		return 0, false
	}
	for name, value := range values {
		p, ok := PropertyOf(k, name)
		if !ok {
			return 0, false
		}
		v, ok := p.ValueOf(value)
		if !ok {
			return 0, false
		}
		s, _ = s.With(p, v)
	}
	return s, true
}

// Parse reads the game's state syntax, such as "minecraft:oak_log[axis=x]".
func Parse(text string) (State, bool) {
	name, props, hasProps := strings.Cut(text, "[")
	k, ok := registry.BlockKindByName(name)
	if !ok {
		return 0, false
	}
	values := map[string]string{}
	if hasProps {
		body, ok := strings.CutSuffix(props, "]")
		if !ok {
			return 0, false
		}
		if body != "" {
			for pair := range strings.SplitSeq(body, ",") {
				key, value, ok := strings.Cut(pair, "=")
				if !ok {
					return 0, false
				}
				values[strings.TrimSpace(key)] = strings.TrimSpace(value)
			}
		}
	}
	return Lookup(k, values)
}

// String formats the state as Parse reads it.
func (s State) String() string {
	if s >= StateCount {
		return "invalid(" + strconv.FormatUint(uint64(s), 10) + ")"
	}
	var b strings.Builder
	b.WriteString("minecraft:")
	b.WriteString(s.Block().Name())
	props := s.Properties()
	for i, p := range props {
		if i == 0 {
			b.WriteByte('[')
		} else {
			b.WriteByte(',')
		}
		v, _ := s.ValueName(p)
		b.WriteString(properties[p].name)
		b.WriteByte('=')
		b.WriteString(v)
	}
	if len(props) > 0 {
		b.WriteByte(']')
	}
	return b.String()
}
