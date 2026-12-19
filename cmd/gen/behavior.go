package main

import "fmt"

func checkExtract(ext *extract, regs *registries, blk *blocks) error {
	if len(ext.Blocks) != len(blk.list) {
		return fmt.Errorf("the jar has %d blocks, the reports %d", len(ext.Blocks), len(blk.list))
	}
	for i, b := range ext.Blocks {
		if stripNamespace(b.Name) != blk.list[i].name {
			return fmt.Errorf("block %d is %s in the jar and %s in the reports", i, b.Name, blk.list[i].name)
		}
		if b.DefaultState != blk.list[i].def {
			return fmt.Errorf("block %s: default state %d in the jar, %d in the reports", b.Name, b.DefaultState, blk.list[i].def)
		}
		if b.OffsetType < 0 || b.OffsetType > 2 {
			return fmt.Errorf("block %s: unknown offset type %d", b.Name, b.OffsetType)
		}
		if b.Item < 0 || b.Item >= len(regs.get("item").entries) {
			return fmt.Errorf("block %s: item id %d out of range", b.Name, b.Item)
		}
	}
	if len(ext.States) != blk.stateCount {
		return fmt.Errorf("the jar has %d block states, the reports %d", len(ext.States), blk.stateCount)
	}
	fluids := len(regs.get("fluid").entries)
	for id, st := range ext.States {
		bd := blk.list[st.Block]
		if id < bd.first || id >= bd.first+bd.count {
			return fmt.Errorf("state %d belongs to %s in the jar, outside its range in the reports", id, bd.name)
		}
		if st.Fluid < 0 || st.Fluid >= fluids || st.Fluid >= 8 || st.FluidAmount < 0 || st.FluidAmount > 15 {
			return fmt.Errorf("state %d: fluid %d amount %d does not fit the packed table", id, st.Fluid, st.FluidAmount)
		}
		if st.LightEmission > 15 || st.LightDampening > 15 {
			return fmt.Errorf("state %d: light out of range", id)
		}
	}
	if len(ext.StateFlags) == 0 || len(ext.StateFlags) > 16 {
		return fmt.Errorf("%d state flags do not fit 16 bits", len(ext.StateFlags))
	}
	entities := regs.get("entity_type").entries
	if len(ext.Entities) != len(entities) {
		return fmt.Errorf("the jar has %d entity types, the reports %d", len(ext.Entities), len(entities))
	}
	for i, e := range ext.Entities {
		if stripNamespace(e.Name) != entities[i] {
			return fmt.Errorf("entity type %d is %s in the jar and %s in the reports", i, e.Name, entities[i])
		}
	}
	return nil
}

type shapeTable struct {
	boxes    [][6]float64
	boxIndex map[[6]float64]int
	shapes   [][]int
	index    map[string]int
}

func newShapeTable() *shapeTable {
	t := &shapeTable{boxIndex: map[[6]float64]int{}, index: map[string]int{}}
	t.add(nil)
	t.add([][6]float64{{0, 0, 0, 1, 1, 1}})
	return t
}

func (t *shapeTable) add(boxes [][6]float64) int {
	key := fmt.Sprint(boxes)
	if id, ok := t.index[key]; ok {
		return id
	}
	parts := make([]int, len(boxes))
	for i, b := range boxes {
		bi, ok := t.boxIndex[b]
		if !ok {
			bi = len(t.boxes)
			t.boxIndex[b] = bi
			t.boxes = append(t.boxes, b)
		}
		parts[i] = bi
	}
	id := len(t.shapes)
	t.index[key] = id
	t.shapes = append(t.shapes, parts)
	return id
}

func runs(values []int) []int {
	var out []int
	for i := 0; i < len(values); {
		j := i
		for j < len(values) && values[j] == values[i] && j-i < 0xffff {
			j++
		}
		out = append(out, j-i, values[i])
		i = j
	}
	return out
}

func genBehavior(w *writer, ext *extract, blk *blocks) error {
	w.p("package block")
	w.p("")
	w.p(`import "azaleajs/internal/registry"`)
	w.p("")
	w.p("const (")
	for i, name := range ext.StateFlags {
		w.iotaConst(i, "Flag"+camel(name), "Flags = 1 << iota")
	}
	w.p(")")
	w.p("")

	offsets := []string{"OffsetNone", "OffsetXZ", "OffsetXYZ"}
	behaviorIndex := map[string]int{}
	var behaviorLines []string
	blockBehavior := make([]int, len(ext.Blocks))
	items := make([]int, len(ext.Blocks))
	for i, b := range ext.Blocks {
		line := fmt.Sprintf("{DestroyTime: %s, ExplosionResistance: %s, Friction: %s, SpeedFactor: %s, JumpFactor: %s, "+
			"BounceRestitution: %s, FallDistanceReduction: %s, HasCollision: %t, DynamicShape: %t, Offset: %s, "+
			"MaxHorizontalOffset: %s, MaxVerticalOffset: %s},",
			f32(b.DestroyTime), f32(b.ExplosionResistance), f32(b.Friction), f32(b.SpeedFactor), f32(b.JumpFactor),
			f32(b.BounceRestitution), f32(b.FallDistanceReduction), b.HasCollision, b.DynamicShape, offsets[b.OffsetType],
			f32(b.MaxHorizontalOffset), f32(b.MaxVerticalOffset))
		id, ok := behaviorIndex[line]
		if !ok {
			id = len(behaviorLines)
			behaviorIndex[line] = id
			behaviorLines = append(behaviorLines, line)
		}
		blockBehavior[i] = id
		items[i] = b.Item
	}
	w.p("var behaviors = [...]Behavior{")
	for _, line := range behaviorLines {
		w.p("%s", line)
	}
	w.p("}")
	w.p("")
	w.p("var blockBehaviors = [registry.NumBlockKind]uint16{")
	ints(w, blockBehavior, 32)
	w.p("}")
	w.p("")
	w.p("var blockItems = [registry.NumBlockKind]registry.ItemKind{")
	ints(w, items, 24)
	w.p("}")

	shapes := newShapeTable()
	kindIndex := map[[5]int]int{}
	var kinds [][5]int
	stateKinds := make([]int, len(ext.States))
	for id, st := range ext.States {
		fluid := st.Fluid<<5 | st.FluidAmount
		if st.FluidFalling {
			fluid |= 1 << 4
		}
		k := [5]int{shapes.add(st.Collision), shapes.add(st.Outline), st.Flags, st.LightEmission<<4 | st.LightDampening, fluid}
		ki, ok := kindIndex[k]
		if !ok {
			ki = len(kinds)
			kindIndex[k] = ki
			kinds = append(kinds, k)
		}
		stateKinds[id] = ki
	}
	if len(shapes.shapes) > 0xffff || len(shapes.boxes) > 0xffff || len(kinds) > 0xffff {
		return fmt.Errorf("%d shapes, %d boxes and %d state kinds do not fit uint16", len(shapes.shapes), len(shapes.boxes), len(kinds))
	}
	w.p("")
	w.p("var stateKinds = [...]stateKind{")
	for _, k := range kinds {
		w.p("{%d, %d, %d, %d, %d},", k[0], k[1], k[2], k[3], k[4])
	}
	w.p("}")

	// Blocks of one family (all wooden stairs, all walls) share their run of
	// state kinds, so each block points at a deduplicated, run-length coded run.
	var pool []int
	runAt := map[string]int{}
	blockRuns := make([]int, len(blk.list))
	for i, bd := range blk.list {
		encoded := runs(stateKinds[bd.first : bd.first+bd.count])
		key := fmt.Sprint(encoded)
		at, ok := runAt[key]
		if !ok {
			at = len(pool)
			runAt[key] = at
			pool = append(pool, encoded...)
		}
		blockRuns[i] = at
	}
	w.p("")
	w.p("var stateKindRuns = [...]uint16{")
	ints(w, pool, 32)
	w.p("}")
	w.p("")
	w.p("var blockStateKindRuns = [registry.NumBlockKind]uint32{")
	ints(w, blockRuns, 24)
	w.p("}")

	w.p("")
	w.p("var shapeBoxes = [...]AABB{")
	for _, b := range shapes.boxes {
		w.p("{%s},", join(b[:], f64))
	}
	w.p("}")
	w.p("")
	var parts, starts []int
	for _, s := range shapes.shapes {
		starts = append(starts, len(parts))
		parts = append(parts, s...)
	}
	starts = append(starts, len(parts))
	w.p("var shapeParts = [...]uint16{")
	ints(w, parts, 32)
	w.p("}")
	w.p("")
	w.p("var shapeStarts = [...]uint32{")
	ints(w, starts, 32)
	w.p("}")
	return nil
}
