package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func genEntities(w *writer, ext *extract, regs *registries) error {
	ids := idents{}
	w.p("package registry")
	w.p("")
	w.p("const (")
	for i, name := range ext.Serializers {
		ident := "DataSerializer" + camel(name)
		if err := ids.add(ident, "serializer "+name); err != nil {
			return err
		}
		w.iotaConst(i, ident, "DataSerializer = iota")
	}
	w.p("dataSerializerCount")
	w.p(")")
	w.p("")
	w.p("var dataSerializerNames = [dataSerializerCount]string{")
	for _, name := range ext.Serializers {
		w.p("%q,", name)
	}
	w.p("}")
	w.p("")
	w.p("const (")
	categories := map[string]int{}
	for i, name := range ext.MobCategories {
		categories[name] = i
		w.iotaConst(i, "MobCategory"+camel(name), "MobCategory = iota")
	}
	w.p("mobCategoryCount")
	w.p(")")
	w.p("")
	w.p("var mobCategoryNames = [mobCategoryCount]string{")
	for _, name := range ext.MobCategories {
		w.p("%q,", name)
	}
	w.p("}")

	classes := map[string]*extractClass{}
	for i := range ext.Classes {
		classes[ext.Classes[i].Name] = &ext.Classes[i]
	}
	depth := func(name string) int {
		d := 0
		for c := classes[name]; c != nil && c.Parent != ""; c = classes[c.Parent] {
			d++
		}
		return d
	}
	order := slices.Clone(ext.Classes)
	slices.SortFunc(order, func(a, b extractClass) int {
		return cmp.Or(cmp.Compare(depth(a.Name), depth(b.Name)), strings.Compare(a.Name, b.Name))
	})
	classIndex := map[string]int{}
	shortNames := map[string]bool{}
	fieldTotal := map[string]int{}
	type fieldLine struct {
		serializer int
		name       string
	}
	var fields []fieldLine
	w.p("")
	w.p("var entityClasses = [...]entityClass{")
	for i, c := range order {
		classIndex[c.Name] = i
		short := c.Name[strings.LastIndex(c.Name, ".")+1:]
		short = strings.ReplaceAll(short, "$", ".")
		if shortNames[short] {
			return fmt.Errorf("two entity classes are named %s", short)
		}
		shortNames[short] = true
		parent, next := -1, 0
		if c.Parent != "" {
			p, ok := classIndex[c.Parent]
			if !ok {
				return fmt.Errorf("class %s comes before its parent %s", c.Name, c.Parent)
			}
			parent, next = p, fieldTotal[c.Parent]
		}
		first := len(fields)
		for _, f := range c.Fields {
			if f.Index != next {
				return fmt.Errorf("class %s: field %s has index %d, want %d", c.Name, f.Name, f.Index, next)
			}
			if f.Serializer < 0 || f.Serializer >= len(ext.Serializers) {
				return fmt.Errorf("class %s: field %s has an unknown serializer %d", c.Name, f.Name, f.Serializer)
			}
			fields = append(fields, fieldLine{f.Serializer, f.Name})
			next++
		}
		fieldTotal[c.Name] = next
		w.p("{%q, %d, %d, %d},", short, parent, first, len(c.Fields))
	}
	w.p("}")
	w.p("")
	w.p("var entityFields = [...]entityField{")
	for _, f := range fields {
		w.p("{DataSerializer%s, %q},", camel(ext.Serializers[f.serializer]), f.name)
	}
	w.p("}")

	valueIndex := map[string]int{}
	var values []string
	w.p("")
	w.p("var entityInfos = [NumEntityKind]entityInfo{")
	defaults := make([][]int, len(ext.Entities))
	for i, e := range ext.Entities {
		ci, ok := classIndex[e.Class]
		if !ok {
			return fmt.Errorf("entity %s: class %s is not in the class list", e.Name, e.Class)
		}
		cat, ok := categories[e.Category]
		if !ok {
			return fmt.Errorf("entity %s: unknown mob category %s", e.Name, e.Category)
		}
		if len(e.Defaults) > 0 && len(e.Defaults) != fieldTotal[e.Class] {
			return fmt.Errorf("entity %s: %d default values for %d fields", e.Name, len(e.Defaults), fieldTotal[e.Class])
		}
		for _, v := range e.Defaults {
			vi, ok := valueIndex[v]
			if !ok {
				vi = len(values)
				valueIndex[v] = vi
				values = append(values, v)
			}
			defaults[i] = append(defaults[i], vi)
		}
		w.p("{%s, %s, %s, %t, %d, %t, %d, %d, %d},", f32(e.Width), f32(e.Height), f32(e.EyeHeight), e.Fixed,
			cat, e.FireImmune, e.ClientTrackingRange, e.UpdateInterval, ci)
	}
	w.p("}")
	w.p("")
	w.p("var entityDefaultValues = [...]string{")
	for _, v := range values {
		w.p("%s,", strconv.Quote(v))
	}
	w.p("}")
	w.p("")
	w.p("var entityDefaults = [NumEntityKind][]uint16{")
	for _, d := range defaults {
		if d == nil {
			w.p("nil,")
			continue
		}
		w.p("{%s},", join(d, strconv.Itoa))
	}
	w.p("}")
	return nil
}
