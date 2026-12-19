package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const defaultComponentsPath = "internal/item/defaults_gen.go"

type itemComponentsReport struct {
	Components map[string]json.RawMessage `json:"components"`
}

type itemDefaults struct {
	values []defaultComponentValue
	items  [][]int
}

type defaultComponentValue struct {
	kind int
	json string
}

// readDefaultComponents reads reports/minecraft/components/item/*.json: the
// default data components of every item, in the vanilla codec's JSON form.
// Each distinct value is kept once.
func readDefaultComponents(dir string, reg *registries) (*itemDefaults, error) {
	items := reg.get("item")
	kinds := reg.get("data_component_type")
	if items == nil || kinds == nil {
		return nil, fmt.Errorf("default components: no item or data_component_type registry")
	}
	componentDir := filepath.Join(dir, "minecraft", "components", "item")
	entries, err := os.ReadDir(componentDir)
	if err != nil {
		return nil, fmt.Errorf("default components: %w", err)
	}
	out := &itemDefaults{items: make([][]int, len(items.entries))}
	index := map[defaultComponentValue]int{}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		item, ok := items.index[name]
		if !ok {
			return nil, fmt.Errorf("default components: %s is not an item", name)
		}
		data, err := os.ReadFile(filepath.Join(componentDir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var rep itemComponentsReport
		if err := json.Unmarshal(data, &rep); err != nil {
			return nil, fmt.Errorf("default components of %s: %w", name, err)
		}
		var values []int
		for component, raw := range rep.Components {
			kind, ok := kinds.index[stripNamespace(component)]
			if !ok {
				return nil, fmt.Errorf("default components of %s: unknown component %s", name, component)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, raw); err != nil {
				return nil, err
			}
			v := defaultComponentValue{kind: kind, json: compact.String()}
			i, seen := index[v]
			if !seen {
				i = len(out.values)
				index[v] = i
				out.values = append(out.values, v)
			}
			values = append(values, i)
		}
		slices.SortFunc(values, func(a, b int) int { return out.values[a].kind - out.values[b].kind })
		out.items[item] = values
	}
	order := make([]int, len(out.values))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		va, vb := out.values[a], out.values[b]
		return cmp.Or(cmp.Compare(va.kind, vb.kind), strings.Compare(va.json, vb.json))
	})
	renumber := make([]int, len(order))
	sorted := make([]defaultComponentValue, len(order))
	for to, from := range order {
		renumber[from] = to
		sorted[to] = out.values[from]
	}
	out.values = sorted
	for _, values := range out.items {
		for i, v := range values {
			values[i] = renumber[v]
		}
	}
	return out, nil
}

func goString(s string) string {
	if !strings.Contains(s, "`") {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

func genDefaultComponents(w *writer, defaults *itemDefaults, reg *registries) error {
	items := reg.get("item")
	kinds := reg.get("data_component_type")
	if len(defaults.values) > 1<<16 {
		return fmt.Errorf("default components: %d distinct values do not fit in uint16", len(defaults.values))
	}
	w.p("package item")
	w.p("")
	w.p(`import "azaleajs/internal/registry"`)
	w.p("")
	w.p("var defaultComponentValues = [...]defaultValue{")
	for _, v := range defaults.values {
		w.p("{registry.%s%s, %s},", kinds.typeName, camel(kinds.entries[v.kind]), goString(v.json))
	}
	w.p("}")
	w.p("")
	w.p("var defaultItemComponents = [registry.Num%s][]uint16{", items.typeName)
	for item, values := range defaults.items {
		if len(values) == 0 {
			continue
		}
		w.p("registry.%s%s: {%s},", items.typeName, camel(items.entries[item]), join(values, strconv.Itoa))
	}
	w.p("}")
	return nil
}
