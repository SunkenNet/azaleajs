package engine

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"azaleajs/internal/assets"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/registry"
)

const maxLootDepth = 8

var loadedGameData struct {
	sync.Mutex
	done bool
	data *GameData
	err  error
}

func SharedGameData() (*GameData, error) {
	loadedGameData.Lock()
	defer loadedGameData.Unlock()
	if loadedGameData.done {
		return loadedGameData.data, loadedGameData.err
	}
	// a failure is kept too, so that a run offline with nothing cached does not try the network again on every call
	data, err := loadGameData()
	if err != nil {
		err = errors.New("the game data could not be loaded: " + err.Error())
	}
	loadedGameData.done, loadedGameData.data, loadedGameData.err = true, data, err
	return data, err
}

func loadGameData() (*GameData, error) {
	file, ok := os.LookupEnv("AZALEAJS_SERVER_DATA")
	if !ok {
		fetched, err := assets.FetchServerData(assets.MCVersion, assets.DefaultDataRoot())
		if err != nil {
			return nil, err
		}
		file = fetched
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file, assets.IOError(err))
	}
	bundle, err := jsonv.Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", file, err)
	}
	return GameDataFromBundle(bundle)
}

func GameDataAvailableOffline() bool {
	if _, ok := os.LookupEnv("AZALEAJS_SERVER_DATA"); ok {
		return true
	}
	return gameDataFileExists(assets.ServerDataFile(assets.DefaultDataRoot(), assets.MCVersion)) ||
		gameDataFileExists(assets.ServerJarPath(assets.MCVersion))
}

func gameDataFileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func GameDataQuery(what string, args jsonv.Value) (jsonv.Value, error) {
	data, err := SharedGameData()
	if err != nil {
		return nil, err
	}
	return data.Query(what, args)
}

type Drop struct {
	Item   string
	Min    float64
	Max    float64
	Chance float64
}

type LootContext struct {
	Block          *string
	Tool           *string
	AnyCorrectTool bool
	SilkTouch      bool
	KilledByPlayer bool
}

type itemDropSources struct {
	blocks   []string
	entities []string
}

type GameData struct {
	Version    string
	files      *jsonv.Object
	lang       *jsonv.Object
	biomes     []string
	structures []string
	tags       map[string][]string
	recipes    []*jsonv.Object
	byResult   map[string][]int
	sources    func() map[string]*itemDropSources
}

func jsonStringList(value jsonv.Value) []string {
	list, _ := jsonv.AsArray(value)
	out := []string{}
	for _, entry := range list {
		if text, ok := jsonv.AsString(entry); ok {
			out = append(out, text)
		}
	}
	return out
}

func GameDataFromBundle(bundle jsonv.Value) (*GameData, error) {
	object, ok := jsonv.AsObject(bundle)
	if !ok {
		return nil, errors.New("the game data is not an object")
	}
	files, ok := jsonv.AsObject(jsonv.Get(object, "files"))
	if !ok {
		return nil, errors.New("the game data has no files")
	}
	lang, ok := jsonv.AsObject(jsonv.Get(object, "lang"))
	if !ok {
		lang = jsonv.NewObject()
	}
	version, _ := jsonv.AsString(jsonv.Get(object, "version"))
	data := &GameData{
		Version:    version,
		files:      files,
		lang:       lang,
		biomes:     jsonStringList(jsonv.Get(object, "biomes")),
		structures: jsonStringList(jsonv.Get(object, "structures")),
		byResult:   map[string][]int{},
	}
	data.tags = data.expandTags()
	for _, path := range files.Keys() {
		id, ok := strings.CutPrefix(path, "recipe/")
		if !ok {
			continue
		}
		raw, _ := files.Get(path)
		if recipe, ok := data.recipeJSON(id, raw); ok {
			data.recipes = append(data.recipes, recipe)
		}
	}
	slices.SortStableFunc(data.recipes, func(a, b *jsonv.Object) int {
		return strings.Compare(jsonObjectString(a, "id"), jsonObjectString(b, "id"))
	})
	for index, recipe := range data.recipes {
		if item, ok := jsonv.AsString(jsonv.Path(recipe, "result", "item")); ok {
			data.byResult[item] = append(data.byResult[item], index)
		}
	}
	data.sources = sync.OnceValue(data.buildSources)
	return data, nil
}

func jsonObjectString(object *jsonv.Object, key string) string {
	text, _ := jsonv.AsString(jsonv.Get(object, key))
	return text
}

// jsonField is serde_json's Value::get: present even when the value is null, absent when value is no object.
func jsonField(value jsonv.Value, key string) (jsonv.Value, bool) {
	object, ok := jsonv.AsObject(value)
	if !ok {
		return nil, false
	}
	return object.Get(key)
}

func jsonFieldString(value jsonv.Value, key string) (string, bool) {
	return jsonv.AsString(jsonv.Get(value, key))
}

func jsonStrings(list []string) jsonv.Value {
	return jsonv.From(list)
}

// queryNeeds is the string each game data query needs, by query.
var queryNeeds = map[string]string{
	"recipesFor": "item", "recipe": "id", "dropsOf": "block", "entityDrops": "entity", "lootOf": "table", "tag": "name",
	"advancement": "id", "sourcesOf": "item", "translate": "key",
}

func (g *GameData) Query(what string, args jsonv.Value) (jsonv.Value, error) {
	var arg string
	if key, needs := queryNeeds[what]; needs {
		text, ok := jsonFieldString(args, key)
		if !ok {
			return nil, fmt.Errorf("%s needs `%s`", what, key)
		}
		arg = text
	}
	switch what {
	case "version":
		return g.Version, nil
	case "recipesFor":
		return g.RecipesFor(ShortName(arg)), nil
	case "recipes":
		list := make([]jsonv.Value, 0, len(g.recipes))
		for _, recipe := range g.recipes {
			list = append(list, jsonv.Obj(
				"id", jsonv.Clone(jsonv.Get(recipe, "id")),
				"type", jsonv.Clone(jsonv.Get(recipe, "type")),
				"result", jsonv.Clone(jsonv.Get(recipe, "result")),
			))
		}
		return list, nil
	case "recipe":
		id := ShortName(arg)
		for _, recipe := range g.recipes {
			if text, ok := jsonFieldString(recipe, "id"); ok && text == id {
				return recipe.Clone(), nil
			}
		}
		return nil, nil
	case "dropsOf":
		var tool *string
		if text, ok := jsonFieldString(args, "tool"); ok {
			short := ShortName(text)
			tool = &short
		}
		drops, err := g.BlockDrops(ShortName(arg), tool, boolOr(args, "silkTouch", false))
		if err != nil {
			return nil, err
		}
		return dropsJSON(drops), nil
	case "entityDrops":
		context := LootContext{KilledByPlayer: boolOr(args, "killedByPlayer", true)}
		return dropsJSON(g.TableDrops("entities/"+ShortName(arg), context, 0)), nil
	case "lootOf":
		return dropsJSON(g.TableDrops(ShortName(arg), LootContext{KilledByPlayer: true}, 0)), nil
	case "tag":
		members, ok := g.tags[strOr(args, "registry", "item")+"/"+ShortName(strings.TrimLeft(arg, "#"))]
		if !ok {
			return nil, nil
		}
		return jsonStrings(members), nil
	case "tags":
		prefix := strOr(args, "registry", "item") + "/"
		names := []string{}
		for key := range g.tags {
			if name, ok := strings.CutPrefix(key, prefix); ok {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		return jsonStrings(names), nil
	case "advancements":
		all := boolOr(args, "all", false)
		list := []jsonv.Value{}
		for _, path := range g.files.Keys() {
			id, ok := strings.CutPrefix(path, "advancement/")
			if !ok {
				continue
			}
			raw, _ := g.files.Get(path)
			if _, hasDisplay := jsonField(raw, "display"); all || hasDisplay {
				list = append(list, g.advancementJSON(id, raw))
			}
		}
		return list, nil
	case "advancement":
		id := ShortName(arg)
		raw, ok := g.files.Get("advancement/" + id)
		if !ok {
			return nil, nil
		}
		return g.advancementJSON(id, raw), nil
	case "sourcesOf":
		item := ShortName(arg)
		blocks, entities := []string{}, []string{}
		if sources, ok := g.sources()[item]; ok {
			blocks, entities = sources.blocks, sources.entities
		}
		recipes := []jsonv.Value{}
		for _, index := range g.byResult[item] {
			recipes = append(recipes, jsonv.Clone(jsonv.Get(g.recipes[index], "id")))
		}
		return jsonv.Obj("recipes", recipes, "blocks", jsonStrings(blocks), "entities", jsonStrings(entities)), nil
	case "biomes":
		return jsonStrings(g.biomes), nil
	case "structures":
		return jsonStrings(g.structures), nil
	case "translate":
		text, _ := g.lang.Get(arg)
		return jsonv.Clone(text), nil
	}
	return nil, fmt.Errorf("no game data query `%s`", what)
}

func (g *GameData) RecipesFor(item string) []jsonv.Value {
	out := []jsonv.Value{}
	for _, index := range g.byResult[item] {
		out = append(out, g.recipes[index].Clone())
	}
	return out
}

func (g *GameData) Tag(key string) ([]string, bool) {
	members, ok := g.tags[key]
	return members, ok
}

func (g *GameData) expandTags() map[string][]string {
	out := map[string][]string{}
	for _, path := range g.files.Keys() {
		if key, ok := strings.CutPrefix(path, "tags/"); ok {
			seen := map[string]bool{}
			members := []string{}
			g.expandTag(key, seen, &members, 0)
			out[key] = members
		}
	}
	return out
}

func (g *GameData) expandTag(key string, seen map[string]bool, members *[]string, depth int) {
	if depth > maxLootDepth*2 || seen[key] {
		return
	}
	seen[key] = true
	tag, _ := g.files.Get("tags/" + key)
	values, ok := jsonv.AsArray(jsonv.Get(tag, "values"))
	if !ok {
		return
	}
	registryName := tagRegistry(key)
	for _, value := range values {
		// "minecraft:x", "#minecraft:tag" or { "id": ..., "required": false }
		id, ok := jsonv.AsString(value)
		if !ok {
			if id, ok = jsonFieldString(value, "id"); !ok {
				continue
			}
		}
		if nested, ok := strings.CutPrefix(id, "#"); ok {
			g.expandTag(registryName+"/"+ShortName(nested), seen, members, depth+1)
			continue
		}
		id = ShortName(id)
		if !slices.Contains(*members, id) {
			*members = append(*members, id)
		}
	}
}

func (g *GameData) ingredient(value jsonv.Value) []string {
	switch typed := value.(type) {
	case string:
		if tag, ok := strings.CutPrefix(typed, "#"); ok {
			members, _ := g.Tag("item/" + ShortName(tag))
			return slices.Clone(members)
		}
		return []string{ShortName(typed)}
	case []jsonv.Value:
		var out []string
		for _, entry := range typed {
			for _, item := range g.ingredient(entry) {
				if !slices.Contains(out, item) {
					out = append(out, item)
				}
			}
		}
		return out
	case *jsonv.Object:
		if tag, ok := jsonFieldString(typed, "tag"); ok {
			return g.ingredient("#" + tag)
		}
		if item, ok := typed.Get("item"); ok {
			return g.ingredient(item)
		}
		if id, ok := typed.Get("id"); ok {
			return g.ingredient(id)
		}
	}
	return nil
}

type recipeNeed struct {
	items []string
	count uint32
}

func (g *GameData) recipeJSON(id string, raw jsonv.Value) (*jsonv.Object, bool) {
	kindText, ok := jsonFieldString(raw, "type")
	if !ok {
		return nil, false
	}
	kind := ShortName(kindText)
	var result *jsonv.Object
	switch typed := jsonv.Get(raw, "result").(type) {
	case string:
		result = jsonv.Obj("item", ShortName(typed), "count", jsonv.Int(1))
	case *jsonv.Object:
		itemValue, ok := typed.Get("id")
		if !ok {
			itemValue, _ = typed.Get("item")
		}
		item, ok := jsonv.AsString(itemValue)
		if !ok {
			return nil, false
		}
		count, ok := jsonv.AsU64(jsonv.Get(typed, "count"))
		if !ok {
			count = 1
		}
		result = jsonv.Obj("item", ShortName(item), "count", jsonv.Uint(count))
	default:
		return nil, false
	}
	out := jsonv.Obj("id", id, "type", kind, "result", result)
	if group, ok := jsonField(raw, "group"); ok {
		out.Set("group", jsonv.Clone(group))
	}
	var ingredients [][]string
	small := false
	switch kind {
	case "crafting_shaped":
		pattern, ok := jsonv.AsArray(jsonv.Get(raw, "pattern"))
		if !ok {
			return nil, false
		}
		rows := []string{}
		for _, row := range pattern {
			if text, ok := jsonv.AsString(row); ok {
				rows = append(rows, text)
			}
		}
		keyObject, ok := jsonv.AsObject(jsonv.Get(raw, "key"))
		if !ok {
			return nil, false
		}
		key := jsonv.NewObject()
		alternatives := map[rune][]string{}
		for _, symbol := range keyObject.Keys() {
			value, _ := keyObject.Get(symbol)
			items := g.ingredient(value)
			key.Set(symbol, jsonStrings(items))
			first, size := utf8.DecodeRuneInString(symbol)
			if size == 0 {
				return nil, false
			}
			alternatives[first] = items
		}
		width := 0
		for _, row := range rows {
			width = max(width, utf8.RuneCountInString(row))
		}
		out.Set("pattern", jsonStrings(rows))
		out.Set("key", key)
		out.Set("width", jsonv.Uint(uint64(width)))
		out.Set("height", jsonv.Uint(uint64(len(rows))))
		for _, row := range rows {
			for _, symbol := range row {
				if items, ok := alternatives[symbol]; ok {
					ingredients = append(ingredients, slices.Clone(items))
				}
			}
		}
		small = width <= 2 && len(rows) <= 2
	case "crafting_shapeless":
		list, ok := jsonv.AsArray(jsonv.Get(raw, "ingredients"))
		if !ok {
			return nil, false
		}
		for _, value := range list {
			ingredients = append(ingredients, g.ingredient(value))
		}
	case "crafting_transmute":
		ingredients = [][]string{g.ingredient(jsonv.Get(raw, "input")), g.ingredient(jsonv.Get(raw, "material"))}
	case "smelting", "blasting", "smoking", "campfire_cooking", "stonecutting":
		if kind != "stonecutting" {
			cookingTime, ok := jsonField(raw, "cookingtime")
			if !ok {
				cookingTime = jsonv.Int(200)
			}
			experience, ok := jsonField(raw, "experience")
			if !ok {
				experience = jsonv.Int(0)
			}
			out.Set("cookingTime", jsonv.Clone(cookingTime))
			out.Set("experience", jsonv.Clone(experience))
		}
		ingredients = [][]string{g.ingredient(jsonv.Get(raw, "ingredient"))}
	case "smithing_transform":
		ingredients = [][]string{
			g.ingredient(jsonv.Get(raw, "template")),
			g.ingredient(jsonv.Get(raw, "base")),
			g.ingredient(jsonv.Get(raw, "addition")),
		}
	default:
		return nil, false
	}
	for _, items := range ingredients {
		if len(items) == 0 {
			return nil, false
		}
	}
	if kind != "crafting_shaped" {
		small = len(ingredients) <= 4
	}
	station := "smithing_table"
	switch kind {
	case "crafting_shaped", "crafting_shapeless", "crafting_transmute":
		station = "crafting_table"
		if small {
			station = "inventory"
		}
	case "smelting":
		station = "furnace"
	case "blasting":
		station = "blast_furnace"
	case "smoking":
		station = "smoker"
	case "campfire_cooking":
		station = "campfire"
	case "stonecutting":
		station = "stonecutter"
	}
	out.Set("station", station)
	var needs []recipeNeed
	for _, items := range ingredients {
		index := slices.IndexFunc(needs, func(need recipeNeed) bool { return slices.Equal(need.items, items) })
		if index >= 0 {
			needs[index].count++
			continue
		}
		needs = append(needs, recipeNeed{items: items, count: 1})
	}
	needList := make([]jsonv.Value, 0, len(needs))
	for _, need := range needs {
		needList = append(needList, jsonv.Obj("items", jsonStrings(need.items), "count", jsonv.Uint(uint64(need.count))))
	}
	out.Set("needs", needList)
	ingredientList := make([]jsonv.Value, 0, len(ingredients))
	for _, items := range ingredients {
		ingredientList = append(ingredientList, jsonStrings(items))
	}
	out.Set("ingredients", ingredientList)
	return out, true
}

func (g *GameData) componentText(value jsonv.Value, present bool) jsonv.Value {
	if !present {
		return nil
	}
	switch typed := value.(type) {
	case string:
		return typed
	case *jsonv.Object:
		if key, ok := jsonFieldString(typed, "translate"); ok {
			if text, ok := g.lang.Get(key); ok {
				return jsonv.Clone(text)
			}
			return key
		}
		text, _ := typed.Get("text")
		return jsonv.Clone(text)
	}
	return nil
}

func jsonShortName(value jsonv.Value) jsonv.Value {
	if text, ok := jsonv.AsString(value); ok {
		return ShortName(text)
	}
	return nil
}

func (g *GameData) advancementJSON(id string, raw jsonv.Value) jsonv.Value {
	display, hasDisplay := jsonField(raw, "display")
	var title, description jsonv.Value
	var icon, frame jsonv.Value
	hidden := false
	if hasDisplay {
		title = g.componentText(jsonField(display, "title"))
		description = g.componentText(jsonField(display, "description"))
		icon = jsonShortName(jsonv.Path(display, "icon", "id"))
		frame = strOr(display, "frame", "task")
		hidden = boolOr(display, "hidden", false)
	}
	criteria := jsonv.NewObject()
	// What each criterion asks (the items an inventory_changed wants, the entity a kill names...), as the jar has it:
	// goals read it to say which advancements they cover.
	conditions := jsonv.NewObject()
	if rawCriteria, ok := jsonv.AsObject(jsonv.Get(raw, "criteria")); ok {
		for _, name := range rawCriteria.Keys() {
			criterion, _ := rawCriteria.Get(name)
			criteria.Set(name, jsonShortName(jsonv.Get(criterion, "trigger")))
			if value, ok := jsonField(criterion, "conditions"); ok {
				conditions.Set(name, jsonv.Clone(value))
			}
		}
	}
	// without requirements every criterion is needed
	requirements, ok := jsonField(raw, "requirements")
	if ok {
		requirements = jsonv.Clone(requirements)
	} else {
		list := []jsonv.Value{}
		for _, name := range criteria.Keys() {
			list = append(list, []jsonv.Value{name})
		}
		requirements = list
	}
	return jsonv.Obj(
		"id", id,
		"parent", jsonShortName(jsonv.Get(raw, "parent")),
		"title", title,
		"description", description,
		"icon", icon,
		"frame", frame,
		"hidden", hidden,
		"criteria", criteria,
		"conditions", conditions,
		"requirements", requirements,
	)
}

func (g *GameData) BlockDrops(blockName string, tool *string, silkTouch bool) ([]Drop, error) {
	kind, ok := registry.BlockKindByName("minecraft:" + blockName)
	if !ok {
		return nil, fmt.Errorf("no block `%s`", blockName)
	}
	var held *registry.ItemKind
	if tool != nil {
		itemKind, ok := registry.ItemKindByName("minecraft:" + *tool)
		if !ok {
			return nil, fmt.Errorf("no item `%s`", *tool)
		}
		held = &itemKind
	}
	// vanilla drops nothing when the block needs a correct tool and this is not one, whatever the table says
	if !DropsWith(kind, held) {
		return []Drop{}, nil
	}
	context := LootContext{Block: &blockName, Tool: tool, SilkTouch: silkTouch, KilledByPlayer: true}
	return g.TableDrops(g.blockTable(blockName), context, 0), nil
}

func (g *GameData) blockTable(blockName string) string {
	own := "blocks/" + blockName
	if _, ok := g.files.Get("loot_table/" + own); ok {
		return own
	}
	// a wall form drops by its standing form's table: oak_wall_sign as oak_sign, wall_torch as torch
	return "blocks/" + strings.Replace(blockName, "wall_", "", 1)
}

func (g *GameData) TableDrops(table string, context LootContext, depth int) []Drop {
	raw, ok := g.files.Get("loot_table/" + ShortName(table))
	if !ok {
		return []Drop{}
	}
	return g.inlineTableDrops(raw, context, depth)
}

type lootCandidate struct {
	weight float64
	chance float64
	drops  []Drop
}

func jsonArray(value jsonv.Value) []jsonv.Value {
	list, _ := jsonv.AsArray(value)
	return list
}

func (g *GameData) inlineTableDrops(raw jsonv.Value, context LootContext, depth int) []Drop {
	out := []Drop{}
	if depth > maxLootDepth {
		return out
	}
	for _, pool := range jsonArray(jsonv.Get(raw, "pools")) {
		chance := g.conditions(pool, context, depth)
		if chance <= 0 {
			continue
		}
		rollsMin, rollsMax := numberRange(jsonv.Get(pool, "rolls"))
		var candidates []lootCandidate
		for _, entry := range jsonArray(jsonv.Get(pool, "entries")) {
			g.expandEntry(entry, 1, context, depth, &candidates)
		}
		total := 0.0
		for _, candidate := range candidates {
			total += candidate.weight
		}
		if total <= 0 {
			continue
		}
		for _, candidate := range candidates {
			pick := chance * candidate.chance * candidate.weight / total
			for _, drop := range candidate.drops {
				dropChance := math.Min(drop.Chance*pick, 1)
				least := 0.0
				if dropChance >= 1 {
					least = drop.Min * rollsMin
				}
				out = addDrop(out, Drop{Item: drop.Item, Min: least, Max: drop.Max * rollsMax, Chance: dropChance})
			}
		}
	}
	return out
}

func (g *GameData) expandEntry(entry jsonv.Value, chance float64, context LootContext, depth int, out *[]lootCandidate) {
	chance *= g.conditions(entry, context, depth)
	if chance <= 0 || depth > maxLootDepth {
		return
	}
	weight := f64Or(entry, "weight", 1)
	single := func(item string) Drop {
		least, most := countRange(entry)
		return Drop{Item: ShortName(item), Min: least, Max: most, Chance: 1}
	}
	kind := ShortName(strOr(entry, "type", ""))
	switch kind {
	case "item":
		if name, ok := jsonFieldString(entry, "name"); ok {
			*out = append(*out, lootCandidate{weight: weight, chance: chance, drops: []Drop{single(name)}})
		}
	case "tag":
		items, _ := g.Tag("item/" + ShortName(strOr(entry, "name", "")))
		if boolOr(entry, "expand", false) {
			for _, item := range items {
				*out = append(*out, lootCandidate{weight: weight, chance: chance, drops: []Drop{single(item)}})
			}
		} else {
			drops := make([]Drop, 0, len(items))
			for _, item := range items {
				drops = append(drops, single(item))
			}
			*out = append(*out, lootCandidate{weight: weight, chance: chance, drops: drops})
		}
	case "loot_table":
		var drops []Drop
		switch table := jsonv.Get(entry, "value").(type) {
		case string:
			drops = g.TableDrops(table, context, depth+1)
		case *jsonv.Object:
			drops = g.inlineTableDrops(table, context, depth+1)
		}
		*out = append(*out, lootCandidate{weight: weight, chance: chance, drops: drops})
	case "empty":
		*out = append(*out, lootCandidate{weight: weight, chance: chance})
	// the first child whose conditions hold; a child that only may hold (a chance) lets the next ones in too
	case "alternatives":
		for _, child := range jsonArray(jsonv.Get(entry, "children")) {
			holds := g.conditions(child, context, depth)
			if holds > 0 {
				g.expandEntry(child, chance, context, depth+1, out)
			}
			if holds >= 1 {
				break
			}
		}
	case "group", "sequence":
		for _, child := range jsonArray(jsonv.Get(entry, "children")) {
			g.expandEntry(child, chance, context, depth+1, out)
		}
	}
}

func (g *GameData) conditions(holder jsonv.Value, context LootContext, depth int) float64 {
	chance := 1.0
	for _, key := range []string{"condition", "conditions"} {
		if value, ok := jsonField(holder, key); ok {
			chance *= g.condition(value, context, depth)
		}
	}
	return chance
}

func lootChance(flag bool) float64 {
	if flag {
		return 1
	}
	return 0
}

func (g *GameData) condition(value jsonv.Value, context LootContext, depth int) float64 {
	if depth > maxLootDepth*2 {
		return 0
	}
	var object *jsonv.Object
	switch typed := value.(type) {
	// a predicate file: minecraft:tool/can_silk_touch
	case string:
		predicate, ok := g.files.Get("predicate/" + ShortName(typed))
		if !ok {
			return 0
		}
		return g.condition(predicate, context, depth+1)
	case []jsonv.Value:
		product := 1.0
		for _, term := range typed {
			product *= g.condition(term, context, depth+1)
		}
		return product
	case *jsonv.Object:
		object = typed
	default:
		return 1
	}
	terms := jsonArray(jsonv.Get(object, "terms"))
	kind := ShortName(strOr(object, "type", ""))
	switch kind {
	case "survives_explosion":
		return 1
	case "killed_by_player":
		return lootChance(context.KilledByPlayer)
	case "random_chance":
		return numberMean(jsonv.Get(object, "chance"))
	case "random_chance_with_enchanted_bonus":
		return numberMean(jsonv.Get(object, "unenchanted_chance"))
	case "table_bonus":
		chance, ok := jsonv.AsF64(jsonv.At(jsonv.Get(object, "chances"), 0))
		if !ok {
			return 0
		}
		return chance
	case "inverted":
		return 1 - g.condition(jsonv.Get(object, "term"), context, depth+1)
	case "all_of":
		product := 1.0
		for _, term := range terms {
			product *= g.condition(term, context, depth+1)
		}
		return product
	case "any_of":
		product := 1.0
		for _, term := range terms {
			product *= 1 - g.condition(term, context, depth+1)
		}
		return 1 - product
	case "reference":
		return g.condition(jsonv.Get(object, "name"), context, depth+1)
	case "match_tool":
		return g.matchTool(jsonv.Get(object, "predicate"), context)
	// the broken block in the state that drops (grown, lower half), if it is this block at all
	case "match_block", "block_state_property":
		blocks, ok := object.Get("blocks")
		if !ok {
			blocks, _ = object.Get("block")
		}
		switch {
		case context.Block == nil:
			return 0
		case blocks == nil:
			return 1
		}
		return lootChance(g.namesMatch(blocks, "block", *context.Block))
	// an ordinary adult mob that is not burning, riding or killed with an enchanted weapon; whatever its colour or
	// size, the first variant listed
	case "entity_properties":
		predicate := jsonv.Get(object, "predicate")
		ordinary := true
		for _, key := range []string{"minecraft:flags", "flags", "minecraft:vehicle", "vehicle", "minecraft:equipment", "equipment"} {
			if _, ok := jsonField(predicate, key); ok {
				ordinary = false
			}
		}
		subject, ok := jsonFieldString(object, "entity")
		return lootChance(ordinary && ok && subject == "this")
	}
	// killed by something other than a player, weather, places, times, scores, enchantments in effect
	return 0
}

func (g *GameData) matchTool(predicate jsonv.Value, context LootContext) float64 {
	if enchantments, ok := jsonField(jsonv.Get(predicate, "predicates"), "minecraft:enchantments"); ok {
		silk := true
		for _, entry := range jsonArray(enchantments) {
			name, ok := jsonFieldString(entry, "enchantments")
			if !ok || ShortName(name) != "silk_touch" {
				silk = false
				break
			}
		}
		if !silk || !context.SilkTouch {
			return 0
		}
	}
	if items, ok := jsonField(predicate, "items"); ok {
		if context.Tool == nil {
			return 0
		}
		return lootChance(g.namesMatch(items, "item", *context.Tool))
	}
	return lootChance(context.Tool != nil || context.AnyCorrectTool)
}

func (g *GameData) namesMatch(value jsonv.Value, registryName, name string) bool {
	switch typed := value.(type) {
	case string:
		if tag, ok := strings.CutPrefix(typed, "#"); ok {
			members, _ := g.Tag(registryName + "/" + ShortName(tag))
			return slices.Contains(members, name)
		}
		return ShortName(typed) == name
	case []jsonv.Value:
		return slices.ContainsFunc(typed, func(entry jsonv.Value) bool { return g.namesMatch(entry, registryName, name) })
	}
	return false
}

func (g *GameData) buildSources() map[string]*itemDropSources {
	out := map[string]*itemDropSources{}
	entry := func(item string) *itemDropSources {
		sources, ok := out[item]
		if !ok {
			sources = &itemDropSources{blocks: []string{}, entities: []string{}}
			out[item] = sources
		}
		return sources
	}
	for _, path := range g.files.Keys() {
		table, ok := strings.CutPrefix(path, "loot_table/")
		if !ok {
			continue
		}
		if blockName, ok := strings.CutPrefix(table, "blocks/"); ok {
			context := LootContext{Block: &blockName, AnyCorrectTool: true, KilledByPlayer: true}
			for _, drop := range g.TableDrops(table, context, 0) {
				sources := entry(drop.Item)
				sources.blocks = append(sources.blocks, blockName)
			}
		} else if entityName, ok := strings.CutPrefix(table, "entities/"); ok && !strings.Contains(entityName, "/") {
			for _, drop := range g.TableDrops(table, LootContext{KilledByPlayer: true}, 0) {
				sources := entry(drop.Item)
				sources.entities = append(sources.entities, entityName)
			}
		}
	}
	return out
}

func tagRegistry(key string) string {
	parts := strings.SplitN(key, "/", 3)
	if parts[0] == "worldgen" && len(parts) > 1 {
		return key[:len(parts[0])+1+len(parts[1])]
	}
	return parts[0]
}

func addDrop(out []Drop, drop Drop) []Drop {
	for index := range out {
		seen := &out[index]
		if seen.Item == drop.Item {
			seen.Min += drop.Min
			seen.Max += drop.Max
			// the explicit conversion keeps the product rounded, as Rust computes it, where Go may fuse a*b+c
			seen.Chance = 1 - float64((1-seen.Chance)*(1-drop.Chance))
			return out
		}
	}
	return append(out, drop)
}

func dropsJSON(drops []Drop) jsonv.Value {
	round := func(value float64) jsonv.Number {
		return jsonv.Float(math.Round(value*10_000) / 10_000)
	}
	out := make([]jsonv.Value, 0, len(drops))
	for _, drop := range drops {
		out = append(out, jsonv.Obj("item", drop.Item, "min", round(drop.Min), "max", round(drop.Max), "chance", round(drop.Chance)))
	}
	return out
}

func numberRange(value jsonv.Value) (float64, float64) {
	if number, ok := jsonv.AsF64(value); ok {
		return number, number
	}
	object, ok := jsonv.AsObject(value)
	if !ok {
		// the Rust version recurses without end on a provider that is neither a number nor an object
		return 0, 1
	}
	kind := ShortName(strOr(object, "type", "uniform"))
	switch kind {
	case "constant":
		number, _ := jsonv.AsF64(jsonv.Get(object, "value"))
		return number, number
	case "uniform":
		least, _ := numberRange(jsonv.Get(object, "min"))
		_, most := numberRange(jsonv.Get(object, "max"))
		return least, most
	case "binomial":
		_, most := numberRange(jsonv.Get(object, "n"))
		return 0, most
	case "linear":
		base, _ := jsonv.AsF64(jsonv.Get(object, "base"))
		return base, base
	}
	return 0, 1
}

func numberMean(value jsonv.Value) float64 {
	least, most := numberRange(value)
	return (least + most) / 2
}

func clampCount(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func countRange(entry jsonv.Value) (float64, float64) {
	least, most := 1.0, 1.0
	for _, key := range []string{"functions", "modifier"} {
		var functions []jsonv.Value
		switch typed := jsonv.Get(entry, key).(type) {
		case []jsonv.Value:
			functions = typed
		case *jsonv.Object:
			functions = []jsonv.Value{typed}
		default:
			continue
		}
		for _, function := range functions {
			kind := ShortName(strOr(function, "type", ""))
			switch kind {
			case "set_count":
				low, high := numberRange(jsonv.Get(function, "count"))
				if boolOr(function, "add", false) {
					least, most = least+low, most+high
				} else {
					least, most = low, high
				}
			case "limit_count":
				limit := jsonv.Get(function, "limit")
				low, high := -math.MaxFloat64, math.MaxFloat64
				if number, ok := jsonv.AsF64(limit); ok {
					low, high = number, number
				} else {
					if value, ok := jsonField(limit, "min"); ok {
						low, _ = numberRange(value)
					}
					if value, ok := jsonField(limit, "max"); ok {
						_, high = numberRange(value)
					}
				}
				least, most = clampCount(least, low, high), clampCount(most, low, high)
			}
		}
	}
	return least, most
}
