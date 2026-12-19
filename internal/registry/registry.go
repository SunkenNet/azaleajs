// Package registry holds every built-in registry of Java Edition 26.3 with
// its entries in protocol id order, a typed enum per registry, and the entity
// types' dimensions and synched data layouts.
//
// Entry names omit the minecraft namespace ("stone"); other namespaces stay
// ("brigadier:bool"). Lookups accept either form.
package registry

import (
	"strings"
	"sync"
)

type Registry uint8

type registryInfo struct {
	name  string
	def   int32
	names string
}

type registryTable struct {
	names []string
	ids   map[string]int32
}

var registryTables [registryCount]struct {
	once  sync.Once
	table registryTable
}

func (r Registry) table() *registryTable {
	if r >= registryCount {
		return &registryTable{}
	}
	t := &registryTables[r]
	t.once.Do(func() {
		blob := registryInfos[r].names
		if blob == "" {
			return
		}
		names := strings.Split(blob, "\n")
		ids := make(map[string]int32, len(names))
		for id, name := range names {
			ids[name] = int32(id)
		}
		t.table = registryTable{names: names, ids: ids}
	})
	return &t.table
}

func (r Registry) entry(id int32) string {
	names := r.table().names
	if id < 0 || int(id) >= len(names) {
		return ""
	}
	return names[id]
}

func (r Registry) Name() string {
	if r >= registryCount {
		return ""
	}
	return registryInfos[r].name
}

func (r Registry) String() string { return r.Name() }

func (r Registry) Len() int { return len(r.table().names) }

func (r Registry) Entry(id int32) (string, bool) {
	name := r.entry(id)
	return name, name != ""
}

func (r Registry) ID(name string) (int32, bool) {
	id, ok := r.table().ids[strings.TrimPrefix(name, "minecraft:")]
	if !ok {
		return -1, false
	}
	return id, true
}

// Default is the entry the game falls back to for unknown names, for the
// registries that have one.
func (r Registry) Default() (int32, bool) {
	if r >= registryCount || registryInfos[r].def < 0 {
		return -1, false
	}
	return registryInfos[r].def, true
}

var registriesByName = sync.OnceValue(func() map[string]Registry {
	m := make(map[string]Registry, registryCount)
	for r := range registryCount {
		m[registryInfos[r].name] = r
	}
	return m
})

func ByName(name string) (Registry, bool) {
	r, ok := registriesByName()[strings.TrimPrefix(name, "minecraft:")]
	return r, ok
}

func All() []Registry {
	all := make([]Registry, registryCount)
	for r := range registryCount {
		all[r] = r
	}
	return all
}
