package main

import (
	"fmt"
	"slices"
	"strings"
)

type registry struct {
	name     string
	typeName string
	entries  []string
	index    map[string]int
	def      int
}

type registries struct {
	list   []*registry
	byName map[string]*registry
}

func (r *registries) get(name string) *registry { return r.byName[name] }

// registryTypeName follows azalea's registry_name_to_enum_name, so the Go
// types read like the Rust enums they replace.
func registryTypeName(path string) string {
	switch {
	case path == "block_type":
		path = "abstract_block_kind"
	case strings.HasSuffix(path, "_type"):
		path = strings.TrimSuffix(path, "_type") + "_kind"
	case path == "menu" || path == "block" || path == "item" || path == "banner_pattern":
		path += "_kind"
	}
	return camel(path)
}

func buildRegistries(reports map[string]registryReport) (*registries, error) {
	regs := &registries{byName: map[string]*registry{}}
	for name, rep := range reports {
		path := stripNamespace(name)
		r := &registry{name: path, typeName: registryTypeName(path), def: -1, index: map[string]int{}}
		r.entries = make([]string, len(rep.Entries))
		for entry, id := range rep.Entries {
			if id.ID < 0 || id.ID >= len(rep.Entries) || r.entries[id.ID] != "" {
				return nil, fmt.Errorf("registry %s: ids are not 0..%d", name, len(rep.Entries)-1)
			}
			r.entries[id.ID] = stripNamespace(entry)
		}
		for id, entry := range r.entries {
			r.index[entry] = id
		}
		if rep.Default != "" {
			id, ok := r.index[stripNamespace(rep.Default)]
			if !ok {
				return nil, fmt.Errorf("registry %s: default %s is not an entry", name, rep.Default)
			}
			r.def = id
		}
		regs.list = append(regs.list, r)
		regs.byName[path] = r
	}
	slices.SortFunc(regs.list, func(a, b *registry) int {
		return reports["minecraft:"+a.name].ProtocolID - reports["minecraft:"+b.name].ProtocolID
	})
	for i, r := range regs.list {
		if reports["minecraft:"+r.name].ProtocolID != i {
			return nil, fmt.Errorf("registry ids are not 0..%d", len(regs.list)-1)
		}
	}
	return regs, nil
}

func genRegistries(w *writer, regs *registries) error {
	ids := idents{}
	w.p("package registry")
	w.p("")
	w.p("const (")
	for i, r := range regs.list {
		ident := "Registry" + camel(r.name)
		if err := ids.add(ident, "registry "+r.name); err != nil {
			return err
		}
		w.iotaConst(i, ident, "Registry = iota")
	}
	w.p("registryCount")
	w.p(")")
	w.p("")
	w.p("var registryInfos = [registryCount]registryInfo{")
	for _, r := range regs.list {
		w.p("{name: %q, def: %d, names: %sNames},", r.name, r.def, lowerFirst(r.typeName))
	}
	w.p("}")

	for _, r := range regs.list {
		t := r.typeName
		reg := "Registry" + camel(r.name)
		for _, ident := range []string{t, "Num" + t, t + "ByName", lowerFirst(t) + "Names"} {
			if err := ids.add(ident, "registry type "+r.name); err != nil {
				return err
			}
		}
		w.p("")
		w.p("type %s int32", t)
		w.p("")
		w.p("const Num%s = %d", t, len(r.entries))
		w.p("")
		w.p("const (")
		for id, entry := range r.entries {
			ident := t + camel(entry)
			if err := ids.add(ident, r.name+" "+entry); err != nil {
				return err
			}
			w.iotaConst(id, ident, t+" = iota")
		}
		w.p(")")
		w.p("")
		w.p("func (v %s) Name() string { return %s.entry(int32(v)) }", t, reg)
		w.p("func (v %s) String() string { return %s.entry(int32(v)) }", t, reg)
		w.p("func (v %s) Valid() bool { return v >= 0 && v < Num%s }", t, t)
		w.p("")
		w.p("func %sByName(name string) (%s, bool) {", t, t)
		w.p("id, ok := %s.ID(name)", reg)
		w.p("return %s(id), ok", t)
		w.p("}")
		w.p("")
		w.p("const %sNames = %s", lowerFirst(t), rawLines(r.entries))
	}
	return nil
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}
