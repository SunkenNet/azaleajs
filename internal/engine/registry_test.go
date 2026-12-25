package engine

import (
	"strings"
	"testing"

	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/registry"
)

func TestBuildItemsAreItemIDsWithoutTheirNamespace(t *testing.T) {
	if !IsItemName("cobblestone") || !IsItemName("oak_planks") {
		t.Fatal("cobblestone and oak_planks are items")
	}
	if IsItemName("minecraft:cobblestone") || IsItemName("cobble") {
		t.Fatal("only bare item ids are item names")
	}
}

func registryHasNamed(list jsonv.Value, name string) bool {
	entries, _ := jsonv.AsArray(list)
	for _, entry := range entries {
		if text, ok := jsonv.AsString(jsonv.Get(entry, "name")); ok && text == name {
			return true
		}
	}
	return false
}

func TestRegistryHasCommonEntries(t *testing.T) {
	value, err := jsonv.Parse(RegistryJSON())
	if err != nil {
		t.Fatal(err)
	}
	if !registryHasNamed(jsonv.Get(value, "blocks"), "stone") || !registryHasNamed(jsonv.Get(value, "items"), "diamond_sword") ||
		!registryHasNamed(jsonv.Get(value, "foods"), "bread") || !registryHasNamed(jsonv.Get(value, "entities"), "zombie") {
		t.Fatal("missing common entries")
	}
	text := RegistryJSON()
	for _, want := range []string{
		`{"version":"26.4.1","protocol":779,"blocks":[{"id":0,"name":"air","displayName":"Air","hardness":0.0,"resistance":0.0,"diggable":true,"boundingBox":"empty","minStateId":0,"maxStateId":0,"defaultState":0,"transparent":true,"requiresTool":false},{"id":1,"name":"stone","displayName":"Stone","hardness":1.5,"resistance":6.0,"diggable":true,"boundingBox":"block","minStateId":1,"maxStateId":1,"defaultState":1,"transparent":false,"requiresTool":true},`,
		`"name":"bread","displayName":"Bread","foodPoints":5,"stackSize":64}`,
		`"name":"zombie","displayName":"Zombie","category":"hostile"}`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("registry JSON lacks %s", want)
		}
	}
}

// The tool table is vanilla's tool components: iron ore drops with a stone pickaxe, not a wooden one or a hand; logs
// need no tool but an axe is faster; the best tool comes first.
func TestToolsFollowTheItemComponents(t *testing.T) {
	stonePickaxe, woodenPickaxe := registry.ItemKindStonePickaxe, registry.ItemKindWoodenPickaxe
	if !DropsWith(registry.BlockKindIronOre, &stonePickaxe) {
		t.Fatal("iron ore drops with a stone pickaxe")
	}
	if DropsWith(registry.BlockKindIronOre, &woodenPickaxe) || DropsWith(registry.BlockKindIronOre, nil) {
		t.Fatal("iron ore drops nothing with a wooden pickaxe or by hand")
	}
	if !DropsWith(registry.BlockKindOakLog, nil) {
		t.Fatal("logs drop by hand")
	}
	stone := MiningJSON("stone")
	if jsonv.Get(stone, "requiresTool") != true || jsonv.Get(jsonv.At(jsonv.Get(stone, "tools"), 0), "correct") != true {
		t.Fatal(jsonv.Marshal(stone))
	}
	tools, _ := jsonv.AsArray(jsonv.Get(stone, "tools"))
	for _, tool := range tools {
		if name, _ := jsonv.AsString(jsonv.Get(tool, "item")); !strings.HasSuffix(name, "pickaxe") {
			t.Fatalf("%s mines stone: %s", name, jsonv.Marshal(stone))
		}
	}
	log := MiningJSON("minecraft:oak_log")
	if jsonv.Get(log, "requiresTool") != false {
		t.Fatal(jsonv.Marshal(log))
	}
	if name, _ := jsonv.AsString(jsonv.Get(jsonv.At(jsonv.Get(log, "tools"), 0), "item")); !strings.HasSuffix(name, "_axe") {
		t.Fatal(jsonv.Marshal(log))
	}
	if ticks, _ := jsonv.AsU64(jsonv.Get(log, "handTicks")); ticks != 60 {
		t.Fatalf("3 s by hand: %s", jsonv.Marshal(log))
	}
	if MiningJSON("no_such_block") != nil {
		t.Fatal("an unknown block has no tool table")
	}
}
