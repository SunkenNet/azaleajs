package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	propertyBool = iota
	propertyInt
	propertyEnum
)

type property struct {
	ident  string
	name   string
	values []string
	kind   int
	min    int
}

type blockData struct {
	name   string
	first  int
	count  int
	def    int
	props  []int
	states []stateReport
}

type blocks struct {
	props      []*property
	list       []blockData
	stateCount int
}

// The names of properties that share a name with different values follow
// azalea's get_property_struct_name, so they read like the Rust enums.
var propertyOverrides = map[string]string{
	"north,east,south,west,up,down": "FacingCubic",
	"north,south,west,east":         "FacingCardinal",
	"top,bottom":                    "TopBottom",
	"north_south,east_west,ascending_east,ascending_west,ascending_north,ascending_south": "RailShape",
	"straight,inner_left,inner_right,outer_left,outer_right":                              "StairShape",
	"normal,sticky":         "PistonKind",
	"x,z":                   "AxisXZ",
	"single,left,right":     "ChestKind",
	"compare,subtract":      "ComparatorKind",
	"start,log,fail,accept": "TestMode",
	"save,load,corner,data": "StructureMode",
	"top,bottom,double":     "SlabKind",
	"up,side,none":          "Wire",
	"none,low,tall":         "Wall",
}

func propertyKind(values []string) (kind, lo int) {
	if slices.Equal(values, []string{"true", "false"}) {
		return propertyBool, 0
	}
	for i, v := range values {
		n, err := strconv.Atoi(v)
		if err != nil || strconv.Itoa(n) != v {
			return propertyEnum, 0
		}
		if i == 0 {
			lo = n
		} else if n != lo+i {
			return propertyEnum, 0
		}
	}
	return propertyInt, lo
}

func buildBlocks(reports map[string]blockReport, regs *registries) (*blocks, error) {
	blockReg := regs.get("block")
	if blockReg == nil {
		return nil, fmt.Errorf("registries.json has no block registry")
	}
	if len(reports) != len(blockReg.entries) {
		return nil, fmt.Errorf("blocks.json has %d blocks, the block registry %d", len(reports), len(blockReg.entries))
	}
	b := &blocks{}
	propIndex := map[string]int{}
	variants := map[string]int{}
	next := 0
	for _, name := range blockReg.entries {
		rep, ok := reports["minecraft:"+name]
		if !ok {
			return nil, fmt.Errorf("blocks.json has no %s", name)
		}
		bd := blockData{name: name, first: next, count: len(rep.States), def: -1, states: rep.States}
		for _, propName := range slices.Sorted(maps.Keys(rep.Properties)) {
			values := rep.Properties[propName]
			key := propName + "=" + strings.Join(values, ",")
			idx, ok := propIndex[key]
			if !ok {
				kind, lo := propertyKind(values)
				idx = len(b.props)
				propIndex[key] = idx
				b.props = append(b.props, &property{name: propName, values: values, kind: kind, min: lo})
				variants[propName]++
			}
			bd.props = append(bd.props, idx)
		}
		if err := checkLayout(b, &bd); err != nil {
			return nil, fmt.Errorf("block %s: %w", name, err)
		}
		next += bd.count
		b.list = append(b.list, bd)
	}
	b.stateCount = next
	for _, p := range b.props {
		p.ident = camel(p.name)
		if variants[p.name] == 1 {
			continue
		}
		override, ok := propertyOverrides[strings.Join(p.values, ",")]
		switch {
		case ok && (override == "Wire" || override == "Wall"):
			p.ident = override + camel(p.name)
		case ok:
			p.ident = override
		case p.kind == propertyInt:
			p.ident = fmt.Sprintf("%s%dTo%d", camel(p.name), p.min, p.min+len(p.values)-1)
		}
	}
	return b, nil
}

// checkLayout verifies that state ids follow the order the block package
// relies on: contiguous per block, the last property varying fastest.
func checkLayout(b *blocks, bd *blockData) error {
	total := 1
	for _, pi := range bd.props {
		total *= len(b.props[pi].values)
	}
	if total != bd.count {
		return fmt.Errorf("%d states, but its properties make %d", bd.count, total)
	}
	for i, st := range bd.states {
		if st.ID != bd.first+i {
			return fmt.Errorf("state %d has id %d, want %d", i, st.ID, bd.first+i)
		}
		if st.Default {
			if bd.def >= 0 {
				return fmt.Errorf("two default states")
			}
			bd.def = st.ID
		}
		rest := i
		for j := len(bd.props) - 1; j >= 0; j-- {
			p := b.props[bd.props[j]]
			want := p.values[rest%len(p.values)]
			rest /= len(p.values)
			if st.Properties[p.name] != want {
				return fmt.Errorf("state %d has %s=%s, want %s", st.ID, p.name, st.Properties[p.name], want)
			}
		}
		if len(st.Properties) != len(bd.props) {
			return fmt.Errorf("state %d has %d properties, want %d", st.ID, len(st.Properties), len(bd.props))
		}
	}
	if bd.def < 0 {
		return fmt.Errorf("no default state")
	}
	return nil
}

func genBlocks(w *writer, b *blocks) error {
	ids := idents{}
	w.p("package block")
	w.p("")
	w.p(`import "azaleajs/internal/registry"`)
	w.p("")
	w.p("const StateCount = %d", b.stateCount)
	w.p("")
	w.p("const (")
	for i, p := range b.props {
		if err := ids.add("Prop"+p.ident, "property "+p.name); err != nil {
			return err
		}
		w.iotaConst(i, "Prop"+p.ident, "Property = iota")
	}
	w.p("propertyCount")
	w.p(")")
	w.p("")
	w.p("const (")
	for _, p := range b.props {
		if p.kind != propertyEnum {
			continue
		}
		for vi, v := range p.values {
			ident := p.ident + camel(v)
			if err := ids.add(ident, "value "+p.name+"="+v); err != nil {
				return err
			}
			w.p("%s Value = %d", ident, vi)
		}
	}
	w.p(")")
	w.p("")
	kinds := []string{"PropertyBool", "PropertyInt", "PropertyEnum"}
	w.p("var properties = [propertyCount]propertyInfo{")
	for _, p := range b.props {
		w.p("{name: %q, kind: %s, min: %d, values: []string{%s}},", p.name, kinds[p.kind], p.min, join(p.values, strconv.Quote))
	}
	w.p("}")
	w.p("")

	var pool []int
	poolAt := map[string]int{}
	starts := make([]int, len(b.list))
	for i, bd := range b.list {
		if len(bd.props) == 0 {
			continue
		}
		key := fmt.Sprint(bd.props)
		at, ok := poolAt[key]
		if !ok {
			at = len(pool)
			poolAt[key] = at
			pool = append(pool, bd.props...)
		}
		starts[i] = at
	}
	w.p("var blockProperties = [...]Property{")
	ints(w, pool, 20)
	w.p("}")
	w.p("")
	w.p("var blockInfos = [registry.NumBlockKind]blockInfo{")
	for i, bd := range b.list {
		w.p("{%d, %d, %d, %d, %d},", bd.first, bd.count, bd.def, starts[i], len(bd.props))
	}
	w.p("}")
	return nil
}
