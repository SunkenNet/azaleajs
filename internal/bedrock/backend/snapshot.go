package backend

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"azaleajs/internal/js/jsonv"
)

// Translate Bedrock player, inventory and chat into the shared script vocabulary.

func ready(frame jsonv.Value) bool {
	columns, _ := jsonv.AsU64(jsonv.Path(frame, "chunks", "loaded_columns"))
	screens, ok := jsonv.AsArray(jsonv.Get(frame, "screens"))
	_, feet := jsonv.AsArray(jsonv.Get(frame, "feet"))
	return jsonv.Get(frame, "in_world") == true && feet && columns > 0 && ok &&
		slices.ContainsFunc(screens, func(v jsonv.Value) bool { return v == "Gameplay" }) &&
		!slices.ContainsFunc(screens, func(v jsonv.Value) bool { return v == "Loading" })
}

type event struct {
	name string
	data jsonv.Value
}

type snapshot struct {
	state   jsonv.Value
	walking bool
	frame   jsonv.Value
	world   jsonv.Value
}

func point(v jsonv.Value) jsonv.Value {
	return jsonv.Obj("x", jsonv.At(v, 0), "y", jsonv.At(v, 1), "z", jsonv.At(v, 2))
}

// trimReset is trim_end_matches("\u{a7}r"): every trailing formatting reset.
func trimReset(name string) string {
	for strings.HasSuffix(name, "\u00a7r") {
		name = strings.TrimSuffix(name, "\u00a7r")
	}
	return name
}

func inventory(menu jsonv.Value) jsonv.Value {
	slots := []jsonv.Value{}
	add := func(slot int, item jsonv.Value) {
		if stack := itemStack(item); stack != nil {
			stack.Set("slot", jsonv.Int(int64(slot)))
			slots = append(slots, stack)
		}
	}
	for i := range 36 {
		slot := i
		if i < 9 {
			slot = i + 36
		}
		add(slot, jsonv.At(jsonv.Get(menu, "inventory"), i))
	}
	for i := range 4 {
		add(5+i, jsonv.At(jsonv.Get(menu, "armor"), i))
	}
	add(45, jsonv.Get(menu, "offhand"))
	out := jsonv.Obj("size", jsonv.Int(46), "slots", slots)
	if cursor := itemStack(jsonv.Get(menu, "cursor")); cursor != nil {
		out.Set("cursor", cursor)
	}
	return out
}

// itemStack is an item in the words of scripts, or nil for an empty slot.
func itemStack(item jsonv.Value) *jsonv.Object {
	name, ok := jsonv.AsString(jsonv.Get(item, "identifier"))
	if !ok {
		return nil
	}
	out := jsonv.Obj("slot", nil, "count", jsonv.Get(item, "count"), "name", shortName(name))
	for from, to := range map[string]string{"custom_name": "customName", "display_name": "displayName", "lore": "lore", "damage": "damage"} {
		if v := jsonv.Get(item, from); v != nil {
			out.Set(to, v)
		}
	}
	return out
}

// container is the open window as Java numbers its slots: the window's own,
// then the 27 of the inventory, then the hotbar.
func container(menu jsonv.Value) jsonv.Value {
	window := jsonv.Get(menu, "window")
	if window == nil {
		return nil
	}
	own, _ := jsonv.AsArray(jsonv.Get(window, "slots"))
	slots := []jsonv.Value{}
	add := func(slot int, item jsonv.Value) {
		if stack := itemStack(item); stack != nil {
			stack.Set("slot", jsonv.Int(int64(slot)))
			slots = append(slots, stack)
		}
	}
	for i, item := range own {
		add(i, item)
	}
	for i := range 36 {
		add(len(own)+(i+27)%36, jsonv.At(jsonv.Get(menu, "inventory"), i))
	}
	out := jsonv.Obj("id", jsonv.Get(window, "id"), "type", jsonv.Get(window, "type"), "title", jsonv.Get(window, "title"), "titleJson", nil,
		"slots", slots, "size", jsonv.Int(int64(len(own)+36)), "inventoryStart", jsonv.Int(int64(len(own))))
	if cursor := itemStack(jsonv.Get(menu, "cursor")); cursor != nil {
		out.Set("cursor", cursor)
	}
	return out
}

// slotAt turns a slot of Java's numbers into a container and a place in it.
func (s *snapshot) slotAt(slot int64) (jsonv.Value, error) {
	at := func(container string, slot int64) (jsonv.Value, error) {
		return jsonv.Obj("container", container, "slot", jsonv.Int(slot)), nil
	}
	menu := jsonv.Get(s.frame, "inventory")
	if window := jsonv.Get(menu, "window"); window != nil {
		own, _ := jsonv.AsArray(jsonv.Get(window, "slots"))
		n := int64(len(own))
		switch {
		case slot < 0 || slot >= n+36:
		case slot < n:
			return at("window", slot)
		case slot < n+27:
			return at("inventory", slot-n+9)
		default:
			return at("inventory", slot-n-27)
		}
		return nil, fmt.Errorf("the window has slots 0 to %d, not %d", n+35, slot)
	}
	switch {
	case slot >= 1 && slot <= 4:
		return at("crafting", slot-1)
	case slot >= 5 && slot <= 8:
		return at("armor", slot-5)
	case slot >= 9 && slot <= 35:
		return at("inventory", slot)
	case slot >= 36 && slot <= 44:
		return at("inventory", slot-36)
	case slot == 45:
		return at("offhand", 0)
	}
	return nil, fmt.Errorf("the inventory has slots 1 to 45 to click, not %d", slot)
}

// click is a click on a slot in the modes that Java has: 0 a click, 1 with
// shift, 2 with a hotbar key, 4 dropping.
func (s *snapshot) click(op string, args jsonv.Value) (jsonv.Value, error) {
	slot := int64(f64Or(jsonv.Get(args, "slot"), -1))
	if op == "containerClick" && slot == -999 {
		return jsonv.Obj("cmd", "dropItem", "source", jsonv.Obj("container", "cursor", "slot", jsonv.Int(0)),
			"count", jsonv.Int(int64(f64Or(jsonv.Get(args, "button"), 0)))), nil
	}
	at, err := s.slotAt(slot)
	if err != nil {
		return nil, err
	}
	if op == "toss" {
		return jsonv.Obj("cmd", "dropItem", "source", at, "count", jsonv.Int(int64(f64Or(jsonv.Get(args, "count"), 0)))), nil
	}
	button, mode := int64(f64Or(jsonv.Get(args, "button"), 0)), int64(f64Or(jsonv.Get(args, "mode"), 0))
	kind := "left"
	if button == 1 {
		kind = "right"
	}
	switch mode {
	case 0, 1:
		return jsonv.Obj("cmd", "clickSlot", "source", at, "kind", kind, "shift", mode == 1), nil
	case 2:
		to := jsonv.Obj("container", "inventory", "slot", jsonv.Int(button))
		if button == 40 {
			to = jsonv.Obj("container", "offhand", "slot", jsonv.Int(0))
		}
		return jsonv.Obj("cmd", "moveItem", "source", at, "dest", to), nil
	case 4:
		return jsonv.Obj("cmd", "dropItem", "source", at, "count", jsonv.Int(1-button)), nil
	}
	return nil, fmt.Errorf("click mode %d is not supported on Bedrock", mode)
}

// Furnaces count in another order than Java's.
var furnaceData = map[string]int64{"0": 2, "1": 0, "2": 1}

// windowEvents tells what changed of the open window since the last frame.
func windowEvents(before, now jsonv.Value) []event {
	var events []event
	same := before != nil && now != nil && equal(jsonv.Get(before, "id"), jsonv.Get(now, "id")) && equal(jsonv.Get(before, "type"), jsonv.Get(now, "type"))
	if before != nil && !same {
		events = append(events, event{"containerClose", jsonv.Obj("id", jsonv.Get(before, "id"))})
	}
	if now == nil {
		return events
	}
	id := jsonv.Get(now, "id")
	if !same {
		before = nil
		events = append(events, event{"openScreen", jsonv.Obj("id", id, "type", jsonv.Get(now, "type"), "title", jsonv.Get(now, "title"), "titleJson", nil)})
	} else if !equal(jsonv.Get(before, "slots"), jsonv.Get(now, "slots")) {
		events = append(events, event{"containerSetContent", jsonv.Obj("id", id)})
	}
	data, ok := jsonv.AsObject(jsonv.Get(now, "data"))
	if !ok {
		return events
	}
	kind, _ := jsonv.AsString(jsonv.Get(now, "type"))
	for _, key := range data.Keys() {
		value, _ := data.Get(key)
		if equal(jsonv.Path(before, "data", key), value) {
			continue
		}
		var property int64
		if _, err := fmt.Sscan(key, &property); err != nil {
			continue
		}
		if strings.HasSuffix(kind, "furnace") || kind == "smoker" {
			if to, ok := furnaceData[key]; ok {
				property = to
			}
		}
		events = append(events, event{"containerSetData", jsonv.Obj("id", id, "property", jsonv.Int(property), "value", value)})
	}
	return events
}

func bossEvents(before, now jsonv.Value) []event {
	var events []event
	old := map[string]jsonv.Value{}
	list, _ := jsonv.AsArray(before)
	for _, bar := range list {
		id, _ := jsonv.AsString(jsonv.Get(bar, "id"))
		old[id] = bar
	}
	list, _ = jsonv.AsArray(now)
	for _, bar := range list {
		id, _ := jsonv.AsString(jsonv.Get(bar, "id"))
		was, known := old[id]
		delete(old, id)
		if !known || !equal(was, bar) {
			events = append(events, event{"bossEvent", jsonv.Obj("op", "add", "id", id, "title", jsonv.Get(bar, "title"),
				"progress", jsonv.Get(bar, "progress"), "color", jsonv.Get(bar, "color"))})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(old)) {
		events = append(events, event{"bossEvent", jsonv.Obj("op", "remove", "id", id)})
	}
	return events
}

// weatherEvents are the game events of a change of the weather.
func weatherEvents(before, now jsonv.Value) []event {
	var events []event
	was, is := f64Or(jsonv.Get(before, "rain"), 0), f64Or(jsonv.Get(now, "rain"), 0)
	if was <= 0 && is > 0 {
		events = append(events, event{"gameEvent", jsonv.Obj("event", "StartRaining", "param", jsonv.Int(0))})
	} else if was > 0 && is <= 0 {
		events = append(events, event{"gameEvent", jsonv.Obj("event", "StopRaining", "param", jsonv.Int(0))})
	}
	if was, is := f64Or(jsonv.Get(before, "thunder"), 0), f64Or(jsonv.Get(now, "thunder"), 0); was != is {
		events = append(events, event{"gameEvent", jsonv.Obj("event", "ThunderLevelChange", "param", jsonv.Float(is))})
	}
	return events
}

func chat(row jsonv.Value) jsonv.Value {
	var sender jsonv.Value
	if source, ok := jsonv.AsString(jsonv.Get(row, "source")); ok {
		if name := trimReset(source); name != "" {
			sender = name
		}
	}
	text, _ := jsonv.AsString(jsonv.Get(row, "message"))
	message := text
	kind := "system"
	if name, ok := sender.(string); ok {
		message = "<" + name + "> " + text
		kind = "player"
	}
	return jsonv.Obj("sender", sender, "message", message, "content", text, "json", jsonv.Obj("text", message),
		"kind", kind, "overlay", false, "whisper", jsonv.Get(row, "kind") == "Whisper")
}

func (s *snapshot) update(frame jsonv.Value, id uint64) []event {
	var events []event
	motion := jsonv.Get(frame, "player_motion")
	health := jsonv.Path(frame, "health", "current")
	dimension := "unknown"
	number, _ := jsonv.Get(frame, "dimension").(jsonv.Number)
	if value, ok := number.Int64(); ok && value >= 0 && value < 3 {
		dimension = [3]string{"minecraft:overworld", "minecraft:the_nether", "minecraft:the_end"}[value]
	}
	current, ok := jsonv.AsF64(health)
	dead := ok && current <= 0
	if jsonv.Get(s.state, "dead") == false && dead {
		events = append(events, event{"death", jsonv.NewObject()})
	}
	if jsonv.Get(s.state, "dead") == true && !dead {
		events = append(events, event{"respawn", jsonv.NewObject()})
	}
	var eyeHeight jsonv.Value
	eye, eyeOK := jsonv.AsF64(jsonv.At(jsonv.Get(frame, "eye"), 1))
	feet, feetOK := jsonv.AsF64(jsonv.At(jsonv.Get(frame, "feet"), 1))
	if eyeOK && feetOK {
		eyeHeight = jsonv.Float(eye - feet)
	}
	s.state = jsonv.Obj("position", point(jsonv.Get(frame, "feet")), "velocity", point(jsonv.Get(motion, "velocity")),
		"yRot", jsonv.Path(frame, "rotation", "yaw"), "xRot", jsonv.Path(frame, "rotation", "pitch"),
		"eyeHeight", eyeHeight, "entityId", jsonv.Get(frame, "player_id"), "onGround", jsonv.Get(motion, "on_ground"),
		"health", health, "food", jsonv.Get(frame, "food"), "dimension", dimension,
		"gameMode", jsonv.Get(frame, "game_mode"), "dead", dead, "heldSlot", jsonv.Get(frame, "held_slot"))
	if hud := jsonv.Get(frame, "hud"); hud != nil {
		s.hudState(hud)
	}
	if !equal(jsonv.Get(s.frame, "inventory"), jsonv.Get(frame, "inventory")) {
		events = append(events, event{"setPlayerInventory", nil})
	}
	if !equal(jsonv.Get(s.frame, "health"), jsonv.Get(frame, "health")) {
		events = append(events, event{"setHealth", jsonv.Obj("health", health, "food", jsonv.Get(frame, "food"))})
	}
	if messages, ok := jsonv.AsArray(jsonv.Get(frame, "messages")); ok {
		start := 0
		if previous, ok := jsonv.AsArray(jsonv.Get(s.frame, "messages")); ok && len(previous) > 0 {
			last := previous[len(previous)-1]
			for index := len(messages) - 1; index >= 0; index-- {
				if equal(messages[index], last) {
					start = index + 1
					break
				}
			}
		}
		for _, row := range messages[start:] {
			events = append(events, event{"chat", chat(row)})
		}
	}
	entities := []jsonv.Value{}
	actors, _ := jsonv.AsArray(jsonv.Get(frame, "actors"))
	for _, actor := range actors {
		kind := "unknown"
		if name, ok := jsonv.AsString(jsonv.Get(actor, "type")); ok {
			kind = name
		}
		kind = shortName(kind)
		var username jsonv.Value
		if kind == "player" {
			if name, ok := jsonv.AsString(jsonv.Get(actor, "name")); ok {
				username = trimReset(name)
			}
		}
		entity := jsonv.Obj("id", jsonv.Get(actor, "runtime_id"), "kind", kind,
			"category", entityCategory(kind), "position", point(jsonv.Get(actor, "position")), "username", username,
			"customName", jsonv.Get(actor, "custom_name"), "health", jsonv.Get(actor, "health"),
			"velocity", point(jsonv.Get(actor, "velocity")), "yRot", jsonv.Get(actor, "yaw"),
			"xRot", jsonv.Get(actor, "pitch"), "width", jsonv.Float(f64Or(jsonv.Get(actor, "width"), 0.6)),
			"height", jsonv.Float(f64Or(jsonv.Get(actor, "height"), 1.8)), "variant", jsonv.Get(actor, "variant"),
			"properties", jsonv.Get(actor, "properties"), "model", jsonv.Get(actor, "model"))
		if flags, ok := jsonv.AsArray(jsonv.Get(actor, "flags")); ok {
			entity.Set("onGround", jsonv.Get(actor, "on_ground"))
			if item := itemStack(jsonv.Get(actor, "item")); item != nil {
				entity.Set("item", item)
			}
			traits := int64(0)
			for bit, flag := range map[int64]string{1: "baby", 2: "sheared", 4: "tamed", 16: "converting"} {
				if slices.Contains(flags, jsonv.Value(flag)) {
					traits |= bit
				}
			}
			entity.Set("traits", jsonv.Int(traits))
		}
		entities = append(entities, entity)
	}
	s.world = jsonv.Obj("world", fmt.Sprintf("bedrock:%d", id), "tick", jsonv.Get(frame, "frame_count"),
		"entities", entities)
	seconds := saturatingU64(f64Or(jsonv.Get(frame, "game_seconds"), 0))
	previous, ok := jsonv.AsF64(jsonv.Get(s.frame, "game_seconds"))
	if !ok || saturatingU64(previous) != seconds {
		time := jsonv.Obj("gameTime", jsonv.Uint(seconds*20))
		if day := jsonv.Path(frame, "time", "time"); day != nil {
			time.Set("dayTime", day)
		}
		events = append(events, event{"setTime", time})
	}
	events = append(events, windowEvents(jsonv.Path(s.frame, "inventory", "window"), jsonv.Path(frame, "inventory", "window"))...)
	events = append(events, bossEvents(jsonv.Path(s.frame, "hud", "boss_bars"), jsonv.Path(frame, "hud", "boss_bars"))...)
	events = append(events, weatherEvents(jsonv.Get(s.frame, "time"), jsonv.Get(frame, "time"))...)
	if opened := f64Or(jsonv.Path(frame, "hud", "dialogs_opened"), 0); opened > f64Or(jsonv.Path(s.frame, "hud", "dialogs_opened"), 0) {
		screens, _ := jsonv.AsArray(jsonv.Get(frame, "screens"))
		events = append(events, event{"bedrockDialog", jsonv.Obj("screen", jsonv.At(screens, len(screens)-1), "opened", jsonv.Int(int64(opened)))})
	}
	s.frame = frame
	return events
}

// hudState adds what the HUD shows of the player to its state.
func (s *snapshot) hudState(hud jsonv.Value) {
	state := s.state.(*jsonv.Object)
	state.Set("saturation", jsonv.Get(hud, "saturation"))
	state.Set("experience", jsonv.Obj("level", jsonv.Int(int64(f64Or(jsonv.Path(hud, "experience", "level"), 0))), "points", jsonv.Int(0),
		"progress", jsonv.Float(f64Or(jsonv.Path(hud, "experience", "progress"), 0))))
	effects := []jsonv.Value{}
	list, _ := jsonv.AsArray(jsonv.Get(hud, "effects"))
	for _, e := range list {
		effects = append(effects, []jsonv.Value{jsonv.Get(e, "name"), jsonv.Get(e, "amplifier"), jsonv.Get(e, "ticks")})
	}
	state.Set("effects", effects)
}

func (s *snapshot) delta(target jsonv.Value) (float64, float64, float64, error) {
	at := jsonv.Get(s.state, "position")
	var d [3]float64
	for i, key := range []string{"x", "y", "z"} {
		if key == "y" && jsonv.Get(target, "y") == nil {
			continue
		}
		to, ok := jsonv.AsF64(jsonv.Get(target, key))
		if !ok {
			return 0, 0, 0, fmt.Errorf("missing coordinate")
		}
		from, ok := jsonv.AsF64(jsonv.Get(at, key))
		if !ok {
			return 0, 0, 0, fmt.Errorf("no position")
		}
		d[i] = to - from
	}
	return d[0], d[1], d[2], nil
}

func (s *snapshot) lookAt(target jsonv.Value) (jsonv.Value, error) {
	x, y, z, err := s.delta(target)
	if err != nil {
		return nil, err
	}
	y -= f64Or(jsonv.Get(s.state, "eyeHeight"), 1.62)
	return jsonv.Obj("cmd", "input", "look", jsonv.Obj("yaw", jsonv.Float(-degrees(math.Atan2(x, z))),
		"pitch", jsonv.Float(-degrees(math.Atan2(y, math.Hypot(x, z)))))), nil
}

func (s *snapshot) query(op string, args jsonv.Value) (jsonv.Value, error) {
	switch op {
	case "state":
		return jsonv.Clone(s.state), nil
	case "worldEntities":
		return jsonv.Clone(s.world), nil
	case "entity":
		entities, _ := jsonv.AsArray(jsonv.Get(s.world, "entities"))
		for _, entity := range entities {
			if equal(jsonv.Get(entity, "id"), jsonv.Get(args, "id")) {
				return jsonv.Clone(entity), nil
			}
		}
		return nil, nil
	case "inventory":
		return inventory(jsonv.Get(s.frame, "inventory")), nil
	case "container":
		return jsonv.Clone(container(jsonv.Get(s.frame, "inventory"))), nil
	case "bedrockState":
		return jsonv.Clone(jsonv.Obj("particles", jsonv.Get(s.frame, "particles"),
			"screens", jsonv.Get(s.frame, "screens"), "form", jsonv.Get(s.frame, "form"),
			"hud", jsonv.Get(s.frame, "hud"), "chunks", jsonv.Get(s.frame, "chunks"),
			"audio", jsonv.Get(s.frame, "audio"), "frame", jsonv.Get(s.frame, "frame_count"),
			"packets", jsonv.Get(s.frame, "packets"), "session", jsonv.Get(s.frame, "session"), "asserts", jsonv.Get(s.frame, "asserts"),
			"time", jsonv.Get(s.frame, "time"), "disconnect", jsonv.Get(s.frame, "disconnect"))), nil
	case "pathState":
		return jsonv.Obj("calculating", false, "hasGoal", s.walking, "partial", false, "path", []jsonv.Value{}), nil
	}
	return nil, fmt.Errorf("Bedrock does not support op '%s'", op)
}

// degrees is f64::to_degrees: a multiplication by 180/π rounded to an f64, as Rust computes it.
func degrees(radians float64) float64 {
	return radians * toDegrees
}

var toDegrees = 180 / pi

var pi float64 = math.Pi

func f64Or(value jsonv.Value, fallback float64) float64 {
	if number, ok := jsonv.AsF64(value); ok {
		return number
	}
	return fallback
}

// saturatingU64 is Rust's `f64 as u64`: truncated, NaN and negatives to 0, saturating at the top.
func saturatingU64(value float64) uint64 {
	switch {
	case math.IsNaN(value) || value <= 0:
		return 0
	case value >= 18446744073709551615:
		return math.MaxUint64
	}
	return uint64(value)
}

// equal is serde_json's Value equality: objects regardless of key order, numbers by kind and value.
func equal(a, b jsonv.Value) bool {
	switch x := a.(type) {
	case *jsonv.Object:
		y, ok := b.(*jsonv.Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, key := range x.Keys() {
			left, _ := x.Get(key)
			right, found := y.Get(key)
			if !found || !equal(left, right) {
				return false
			}
		}
		return true
	case []jsonv.Value:
		y, ok := b.([]jsonv.Value)
		return ok && slices.EqualFunc(x, y, equal)
	case jsonv.Number:
		y, ok := b.(jsonv.Number)
		return ok && x.String() == y.String()
	}
	return a == b
}
