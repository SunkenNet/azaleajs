package engine

import (
	"math"
	"os"
	"slices"
	"sync"
	"testing"

	"azaleajs/internal/assets"
	"azaleajs/internal/js/jsonv"
)

var realGameData = sync.OnceValues(func() (*GameData, string) {
	jar := assets.ServerJarPath(assets.MCVersion)
	if !gameDataFileExists(jar) {
		return nil, "no cached server jar at " + jar + " (scripts/server.sh fetch)"
	}
	bytes, err := os.ReadFile(jar)
	if err != nil {
		panic(err)
	}
	bundle, err := assets.ExtractServerData(bytes)
	if err != nil {
		panic("extract: " + err.Error())
	}
	data, err := GameDataFromBundle(bundle)
	if err != nil {
		panic("load: " + err.Error())
	}
	return data, ""
})

// realData is the game data from the cached 26.4.1 server jar; the test is skipped without it.
func realData(t *testing.T) *GameData {
	t.Helper()
	data, why := realGameData()
	if data == nil {
		t.Skip("skipped: " + why)
	}
	return data
}

func findDropOf(drops []Drop, item string) (Drop, bool) {
	for _, drop := range drops {
		if drop.Item == item {
			return drop, true
		}
	}
	return Drop{}, false
}

func queryData(t *testing.T, data *GameData, what string, args string) jsonv.Value {
	t.Helper()
	value, err := data.Query(what, jsonv.ParseOrNull(args))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func jsonContains(list jsonv.Value, want string) bool {
	entries, _ := jsonv.AsArray(list)
	return slices.ContainsFunc(entries, func(entry jsonv.Value) bool { return entry == want })
}

func findByKey(list jsonv.Value, key, want string) jsonv.Value {
	entries, _ := jsonv.AsArray(list)
	for _, entry := range entries {
		if jsonv.Get(entry, key) == want {
			return entry
		}
	}
	return nil
}

func jsonU64(value jsonv.Value) uint64 {
	number, _ := jsonv.AsU64(value)
	return number
}

// Recipes resolve with their tags expanded: a crafting table from any planks in the 2x2 grid, an iron pickaxe on a
// table from iron ingots and sticks, iron ingots in a furnace from raw iron.
func TestRecipesResolveFromTheJar(t *testing.T) {
	data := realData(t)
	if data.Version != assets.MCVersion {
		t.Fatalf("version %s", data.Version)
	}
	table := data.RecipesFor("crafting_table")
	if len(table) != 1 {
		t.Fatal(jsonv.Marshal(table))
	}
	if jsonv.Get(table[0], "station") != "inventory" || jsonU64(jsonv.Path(jsonv.At(jsonv.Get(table[0], "needs"), 0), "count")) != 4 {
		t.Fatal(jsonv.Marshal(table))
	}
	planks := jsonv.Get(jsonv.At(jsonv.Get(table[0], "needs"), 0), "items")
	if !jsonContains(planks, "oak_planks") || !jsonContains(planks, "crimson_planks") {
		t.Fatal(jsonv.Marshal(planks))
	}

	pickaxe := data.RecipesFor("iron_pickaxe")[0]
	if jsonv.Get(pickaxe, "station") != "crafting_table" || jsonv.Marshal(jsonv.Get(pickaxe, "pattern")) != `["XXX"," # "," # "]` {
		t.Fatal(jsonv.Marshal(pickaxe))
	}
	needs := map[string]uint64{}
	needList, _ := jsonv.AsArray(jsonv.Get(pickaxe, "needs"))
	for _, need := range needList {
		item, _ := jsonv.AsString(jsonv.At(jsonv.Get(need, "items"), 0))
		needs[item] = jsonU64(jsonv.Get(need, "count"))
	}
	if needs["iron_ingot"] != 3 || needs["stick"] != 2 {
		t.Fatal(jsonv.Marshal(pickaxe))
	}
	if ingredients, _ := jsonv.AsArray(jsonv.Get(pickaxe, "ingredients")); len(ingredients) != 5 {
		t.Fatal(jsonv.Marshal(pickaxe))
	}

	oak := data.RecipesFor("oak_planks")[0]
	if jsonv.Get(oak, "type") != "crafting_shapeless" || jsonU64(jsonv.Path(oak, "result", "count")) != 4 {
		t.Fatal(jsonv.Marshal(oak))
	}
	if !jsonContains(jsonv.At(jsonv.Get(oak, "ingredients"), 0), "stripped_oak_log") {
		t.Fatal(jsonv.Marshal(oak))
	}

	ingot := data.RecipesFor("iron_ingot")
	smelted := findByKey(ingot, "id", "iron_ingot_from_smelting_raw_iron")
	if smelted == nil {
		t.Fatal("smelting")
	}
	if jsonv.Get(smelted, "station") != "furnace" || jsonU64(jsonv.Get(smelted, "cookingTime")) != 200 {
		t.Fatal(jsonv.Marshal(smelted))
	}
	if findByKey(ingot, "station", "blast_furnace") == nil {
		t.Fatal(jsonv.Marshal(ingot))
	}
	if len(data.recipes) <= 1500 {
		t.Fatalf("%d recipes", len(data.recipes))
	}
}

func TestTagsAdvancementsAndIDs(t *testing.T) {
	data := realData(t)
	logs, _ := data.Tag("item/logs")
	if !slices.Contains(logs, "oak_log") || !slices.Contains(logs, "crimson_stem") {
		t.Fatalf("nested tags expand: %v", logs)
	}
	if mineable, _ := data.Tag("block/mineable/pickaxe"); !slices.Contains(mineable, "iron_ore") {
		t.Fatal("iron ore is mineable with a pickaxe")
	}
	if planks, _ := jsonv.AsArray(queryData(t, data, "tag", `{"name":"#minecraft:planks"}`)); len(planks) < 10 {
		t.Fatalf("%d planks", len(planks))
	}
	if queryData(t, data, "tag", `{"name":"no_such_tag"}`) != nil {
		t.Fatal("an unknown tag is null")
	}

	advancements := queryData(t, data, "advancements", `{}`)
	list, _ := jsonv.AsArray(advancements)
	if len(list) <= 50 {
		t.Fatalf("%d advancements", len(list))
	}
	stone := findByKey(advancements, "id", "story/mine_stone")
	if jsonv.Get(stone, "title") != "Stone Age" || jsonv.Get(stone, "parent") != "story/root" ||
		jsonv.Path(stone, "criteria", "get_stone") != "inventory_changed" {
		t.Fatal(jsonv.Marshal(stone))
	}
	for _, advancement := range list {
		if id, _ := jsonv.AsString(jsonv.Get(advancement, "id")); len(id) >= 8 && id[:8] == "recipes/" {
			t.Fatalf("%s has no display", id)
		}
	}
	all, _ := jsonv.AsArray(queryData(t, data, "advancements", `{"all":true}`))
	if len(all) <= len(list) {
		t.Fatalf("%d of %d", len(all), len(list))
	}

	if !slices.Contains(data.biomes, "plains") || !slices.Contains(data.structures, "village_plains") {
		t.Fatal("biome and structure ids")
	}
}

func blockDropsOf(t *testing.T, data *GameData, blockName string, tool string, silkTouch bool) []Drop {
	t.Helper()
	var held *string
	if tool != "" {
		held = &tool
	}
	drops, err := data.BlockDrops(blockName, held, silkTouch)
	if err != nil {
		t.Fatal(err)
	}
	return drops
}

func firstDropItem(t *testing.T, drops []Drop) string {
	t.Helper()
	if len(drops) == 0 {
		t.Fatal("no drops")
	}
	return drops[0].Item
}

// Drops as an unenchanted player gets them: stone gives cobblestone (stone with silk touch, nothing by hand), iron
// ore raw iron with a stone pickaxe, leaves sometimes a sapling and sticks (themselves with shears), wheat grown.
func TestBlockAndEntityDrops(t *testing.T) {
	data := realData(t)
	stone := blockDropsOf(t, data, "stone", "wooden_pickaxe", false)
	if !slices.Equal(stone, []Drop{{Item: "cobblestone", Min: 1, Max: 1, Chance: 1}}) {
		t.Fatalf("%+v", stone)
	}
	if len(blockDropsOf(t, data, "stone", "", false)) != 0 {
		t.Fatal("stone needs a pickaxe")
	}
	if firstDropItem(t, blockDropsOf(t, data, "stone", "iron_pickaxe", true)) != "stone" {
		t.Fatal("stone with silk touch")
	}
	if firstDropItem(t, blockDropsOf(t, data, "iron_ore", "stone_pickaxe", false)) != "raw_iron" {
		t.Fatal("raw iron")
	}
	if len(blockDropsOf(t, data, "iron_ore", "wooden_pickaxe", false)) != 0 {
		t.Fatal("iron ore needs a stone pickaxe")
	}
	if firstDropItem(t, blockDropsOf(t, data, "oak_log", "", false)) != "oak_log" {
		t.Fatal("oak log")
	}

	leaves := blockDropsOf(t, data, "oak_leaves", "", false)
	sapling, ok := findDropOf(leaves, "oak_sapling")
	if !ok || math.Abs(sapling.Chance-0.05) >= 1e-6 {
		t.Fatalf("a sapling sometimes: %+v", leaves)
	}
	_, stick := findDropOf(leaves, "stick")
	_, apple := findDropOf(leaves, "apple")
	_, itself := findDropOf(leaves, "oak_leaves")
	if !stick || !apple || itself {
		t.Fatalf("%+v", leaves)
	}
	if firstDropItem(t, blockDropsOf(t, data, "oak_leaves", "shears", false)) != "oak_leaves" {
		t.Fatal("leaves with shears")
	}

	wheat := blockDropsOf(t, data, "wheat", "", false)
	_, grain := findDropOf(wheat, "wheat")
	_, seeds := findDropOf(wheat, "wheat_seeds")
	if !grain || !seeds {
		t.Fatalf("%+v", wheat)
	}
	if len(blockDropsOf(t, data, "oak_door", "", false)) != 1 {
		t.Fatal("a door drops once")
	}
	if firstDropItem(t, blockDropsOf(t, data, "oak_wall_sign", "", false)) != "oak_sign" {
		t.Fatal("a wall sign drops a sign")
	}

	zombie := queryData(t, data, "entityDrops", `{"entity":"zombie"}`)
	flesh := findByKey(zombie, "item", "rotten_flesh")
	least, _ := jsonv.AsF64(jsonv.Get(flesh, "min"))
	most, _ := jsonv.AsF64(jsonv.Get(flesh, "max"))
	if flesh == nil || least != 0 || most != 2 {
		t.Fatal(jsonv.Marshal(zombie))
	}
	if findByKey(zombie, "item", "iron_ingot") == nil {
		t.Fatal(jsonv.Marshal(zombie))
	}
	if sheep := queryData(t, data, "entityDrops", `{"entity":"sheep"}`); findByKey(sheep, "item", "white_wool") == nil {
		t.Fatal(jsonv.Marshal(sheep))
	}
	if cow := queryData(t, data, "entityDrops", `{"entity":"cow"}`); findByKey(cow, "item", "beef") == nil {
		t.Fatalf("raw, not burning: %s", jsonv.Marshal(cow))
	}

	sources := queryData(t, data, "sourcesOf", `{"item":"raw_iron"}`)
	if !jsonContains(jsonv.Get(sources, "blocks"), "iron_ore") {
		t.Fatal(jsonv.Marshal(sources))
	}
	cobble := queryData(t, data, "sourcesOf", `{"item":"cobblestone"}`)
	if !jsonContains(jsonv.Get(cobble, "blocks"), "stone") {
		t.Fatal(jsonv.Marshal(cobble))
	}
	ingot := queryData(t, data, "sourcesOf", `{"item":"iron_ingot"}`)
	if !jsonContains(jsonv.Get(ingot, "recipes"), "iron_ingot_from_smelting_raw_iron") {
		t.Fatal(jsonv.Marshal(ingot))
	}
}

func TestNumberProvidersAndCounts(t *testing.T) {
	ranges := []struct {
		provider  string
		low, high float64
	}{
		{`3`, 3, 3},
		{`{"type":"minecraft:uniform","min":1,"max":2}`, 1, 2},
		{`{"min":0,"max":4}`, 0, 4},
		{`{"type":"minecraft:binomial","n":3,"p":0.5}`, 0, 3},
	}
	for _, want := range ranges {
		if low, high := numberRange(jsonv.ParseOrNull(want.provider)); low != want.low || high != want.high {
			t.Fatalf("%s: %v..%v", want.provider, low, high)
		}
	}
	entry := jsonv.ParseOrNull(`{"modifier":[{"type":"minecraft:set_count","count":{"type":"minecraft:uniform","min":4,"max":5}}]}`)
	if low, high := countRange(entry); low != 4 || high != 5 {
		t.Fatalf("%v..%v", low, high)
	}
	single := jsonv.ParseOrNull(`{"modifier":{"type":"minecraft:set_count","count":2}}`)
	if low, high := countRange(single); low != 2 || high != 2 {
		t.Fatalf("%v..%v", low, high)
	}
	for key, want := range map[string]string{
		"worldgen/biome/is_forest": "worldgen/biome",
		"item/planks":              "item",
		"block/mineable/pickaxe":   "block",
	} {
		if got := tagRegistry(key); got != want {
			t.Fatalf("%s: %s", key, got)
		}
	}
}

func TestQueryErrors(t *testing.T) {
	data, err := GameDataFromBundle(jsonv.ParseOrNull(`{"format":1,"version":"26.4.1","files":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct{ what, args, want string }{
		{"nope", `{}`, "no game data query `nope`"},
		{"recipesFor", `{}`, "recipesFor needs `item`"},
		{"dropsOf", `{"block":"no_such_block"}`, "no block `no_such_block`"},
		{"dropsOf", `{"block":"stone","tool":"minecraft:nothing"}`, "no item `nothing`"},
	} {
		if _, err := data.Query(check.what, jsonv.ParseOrNull(check.args)); err == nil || err.Error() != check.want {
			t.Fatalf("%s: %v", check.what, err)
		}
	}
	if _, err := GameDataFromBundle(jsonv.ParseOrNull(`[]`)); err == nil || err.Error() != "the game data is not an object" {
		t.Fatal(err)
	}
	if _, err := GameDataFromBundle(jsonv.ParseOrNull(`{}`)); err == nil || err.Error() != "the game data has no files" {
		t.Fatal(err)
	}
}
