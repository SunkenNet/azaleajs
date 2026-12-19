package backend

import (
	"fmt"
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
		if name, ok := jsonv.AsString(jsonv.Get(item, "identifier")); ok {
			slots = append(slots, jsonv.Obj("slot", jsonv.Int(int64(slot)), "count", jsonv.Get(item, "count"),
				"name", shortName(name)))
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
	return jsonv.Obj("size", jsonv.Int(46), "slots", slots)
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
		entities = append(entities, jsonv.Obj("id", jsonv.Get(actor, "runtime_id"), "kind", kind,
			"category", entityCategory(kind), "position", point(jsonv.Get(actor, "position")), "username", username,
			"customName", jsonv.Get(actor, "custom_name"), "health", jsonv.Get(actor, "health"),
			"velocity", point(jsonv.Get(actor, "velocity")), "yRot", jsonv.Get(actor, "yaw"),
			"xRot", jsonv.Get(actor, "pitch"), "width", jsonv.Float(f64Or(jsonv.Get(actor, "width"), 0.6)),
			"height", jsonv.Float(f64Or(jsonv.Get(actor, "height"), 1.8)), "variant", jsonv.Get(actor, "variant"),
			"properties", jsonv.Get(actor, "properties"), "model", jsonv.Get(actor, "model")))
	}
	s.world = jsonv.Obj("world", fmt.Sprintf("bedrock:%d", id), "tick", jsonv.Get(frame, "frame_count"),
		"entities", entities)
	seconds := saturatingU64(f64Or(jsonv.Get(frame, "game_seconds"), 0))
	previous, ok := jsonv.AsF64(jsonv.Get(s.frame, "game_seconds"))
	if !ok || saturatingU64(previous) != seconds {
		events = append(events, event{"setTime", jsonv.Obj("gameTime", jsonv.Uint(seconds*20))})
	}
	s.frame = frame
	return events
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
	case "bedrockState":
		return jsonv.Clone(jsonv.Obj("particles", jsonv.Get(s.frame, "particles"),
			"screens", jsonv.Get(s.frame, "screens"), "form", jsonv.Get(s.frame, "form"),
			"hud", jsonv.Get(s.frame, "hud"), "chunks", jsonv.Get(s.frame, "chunks"),
			"audio", jsonv.Get(s.frame, "audio"), "frame", jsonv.Get(s.frame, "frame_count"))), nil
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
