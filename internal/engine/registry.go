package engine

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"azaleajs/internal/block"
	"azaleajs/internal/client"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/registry"
)

func registryDisplayName(name string) string {
	var out strings.Builder
	for index, word := range strings.Split(name, "_") {
		if index > 0 {
			out.WriteByte(' ')
		}
		first, size := utf8.DecodeRuneInString(word)
		if size == 0 {
			continue
		}
		out.WriteString(strings.ToUpper(string(first)))
		out.WriteString(word[size:])
	}
	return out.String()
}

func requiresCorrectTool(kind registry.BlockKind) bool {
	return block.Default(kind).Flags().Has(block.FlagRequiresCorrectToolForDrops)
}

func itemMaxStackSize(kind registry.ItemKind) int32 {
	size, ok := item.DefaultComponent[item.MaxStackSize](kind)
	if !ok {
		return 64
	}
	return size.Count
}

var registryJSON = sync.OnceValue(func() string {
	blocks := []jsonv.Value{}
	for kind := range registry.BlockKind(registry.NumBlockKind) {
		first, count := block.States(kind)
		last := uint64(0)
		if count > 0 {
			last = uint64(first) + uint64(count) - 1
		} else {
			first = 0
		}
		defaultState := block.Default(kind)
		name := kind.Name()
		behavior := block.BehaviorOf(kind)
		empty := defaultState.IsCollisionEmpty()
		boundingBox := "block"
		if empty {
			boundingBox = "empty"
		}
		blocks = append(blocks, jsonv.Obj(
			"id", jsonv.Uint(uint64(kind)),
			"name", name,
			"displayName", registryDisplayName(name),
			"hardness", f32JSON(behavior.DestroyTime),
			"resistance", f32JSON(behavior.ExplosionResistance),
			"diggable", behavior.DestroyTime >= 0,
			"boundingBox", boundingBox,
			"minStateId", jsonv.Uint(uint64(first)),
			"maxStateId", jsonv.Uint(last),
			"defaultState", jsonv.Uint(uint64(defaultState)),
			"transparent", empty,
			"requiresTool", requiresCorrectTool(kind),
		))
	}
	items := []jsonv.Value{}
	foods := []jsonv.Value{}
	for kind := range registry.ItemKind(registry.NumItemKind) {
		name := ShortName(kind.Name())
		id := jsonv.Uint(uint64(kind))
		stack := jsonv.Int(int64(itemMaxStackSize(kind)))
		items = append(items, jsonv.Obj("id", id, "name", name, "displayName", registryDisplayName(name), "stackSize", stack))
		if points, ok := FoodPoints(name); ok {
			foods = append(foods, jsonv.Obj(
				"id", id, "name", name, "displayName", registryDisplayName(name), "foodPoints", jsonv.Uint(uint64(points)),
				"stackSize", stack,
			))
		}
	}
	entities := []jsonv.Value{}
	for kind := range registry.EntityKind(registry.NumEntityKind) {
		name := ShortName(kind.Name())
		entities = append(entities, jsonv.Obj(
			"id", jsonv.Uint(uint64(kind)),
			"name", name,
			"displayName", registryDisplayName(name),
			"category", EntityCategory(name),
		))
	}
	return jsonv.Marshal(jsonv.Obj(
		"version", client.VersionName,
		"protocol", jsonv.Int(client.ProtocolVersion),
		"blocks", blocks,
		"items", items,
		"foods", foods,
		"entities", entities,
	))
})

func RegistryJSON() string {
	return registryJSON()
}

type itemTool struct {
	kind registry.ItemKind
	tool item.Tool
}

var itemTools = sync.OnceValue(func() []itemTool {
	var out []itemTool
	for kind := range registry.ItemKind(registry.NumItemKind) {
		if tool, ok := item.DefaultComponent[item.Tool](kind); ok {
			out = append(out, itemTool{kind: kind, tool: tool})
		}
	}
	return out
})

func toolOn(tool item.Tool, kind registry.BlockKind) (speed float32, correct *bool) {
	speed = tool.DefaultMiningSpeed
	for _, rule := range tool.Rules {
		if rule.Speed != nil && entity.InHolderSet(rule.Blocks, kind, nil) {
			speed = *rule.Speed
			break
		}
	}
	for _, rule := range tool.Rules {
		if rule.CorrectForDrops != nil && entity.InHolderSet(rule.Blocks, kind, nil) {
			correct = rule.CorrectForDrops
			break
		}
	}
	return speed, correct
}

func DropsWith(kind registry.BlockKind, tool *registry.ItemKind) bool {
	if !requiresCorrectTool(kind) {
		return true
	}
	if tool == nil {
		return false
	}
	for _, candidate := range itemTools() {
		if candidate.kind == *tool {
			_, correct := toolOn(candidate.tool, kind)
			return correct != nil && *correct
		}
	}
	return false
}

func ceilTicks(value float32) uint32 {
	rounded := math.Ceil(float64(value))
	switch {
	case math.IsNaN(rounded) || rounded <= 0:
		return 0
	case rounded >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(rounded)
}

type minedWith struct {
	item    string
	speed   float32
	correct bool
}

func MiningJSON(name string) jsonv.Value {
	kind, ok := registry.BlockKindByName("minecraft:" + ShortName(name))
	if !ok {
		return nil
	}
	hardness := block.BehaviorOf(kind).DestroyTime
	requires := requiresCorrectTool(kind)
	ticks := func(speed float32, correct bool) jsonv.Value {
		if hardness < 0 {
			return nil
		}
		if hardness == 0 {
			return jsonv.Int(0)
		}
		// vanilla's getDestroyProgress: speed / hardness / (30 with a tool that drops it, else 100) per tick
		divisor := float32(100)
		if correct || !requires {
			divisor = 30
		}
		product := hardness * divisor
		return jsonv.Uint(uint64(ceilTicks(product / speed)))
	}
	var mined []minedWith
	for _, candidate := range itemTools() {
		speed, correct := toolOn(candidate.tool, kind)
		isCorrect := correct != nil && *correct
		if speed > 1 || isCorrect {
			mined = append(mined, minedWith{item: ShortName(candidate.kind.Name()), speed: speed, correct: isCorrect})
		}
	}
	slices.SortStableFunc(mined, func(a, b minedWith) int {
		if a.correct != b.correct {
			if b.correct {
				return 1
			}
			return -1
		}
		return cmp.Compare(b.speed, a.speed)
	})
	tools := make([]jsonv.Value, 0, len(mined))
	for _, tool := range mined {
		tools = append(tools, jsonv.Obj(
			"item", tool.item, "speed", f32JSON(tool.speed), "correct", tool.correct, "ticks", ticks(tool.speed, tool.correct),
		))
	}
	return jsonv.Obj(
		"block", ShortName(name),
		"hardness", f32JSON(hardness),
		"requiresTool", requires,
		"handTicks", ticks(1, !requires),
		"tools", tools,
	)
}

func IsItemName(name string) bool {
	kind, ok := registry.ItemKindByName(name)
	return ok && kind.Name() == name
}
