package render

import (
	"time"

	"azaleajs/internal/js/jsonv"
)

// HudSource is where scripts publish their HUD (js.Shared).
type HudSource interface {
	HUD() *jsonv.Object
}

// HudInfoOf reads one bot's published HUD object, as Rust's bridge_hud does.
func HudInfoOf(name string, value jsonv.Value) HudInfo {
	info := HudInfo{Name: name}
	obj, ok := jsonv.AsObject(value)
	if !ok {
		return info
	}
	field := func(key string) jsonv.Value {
		v, _ := obj.Get(key)
		return v
	}
	if s, ok := jsonv.AsString(field("name")); ok {
		info.Name = s
	}
	info.Archetype, _ = jsonv.AsString(field("archetype"))
	info.Step, _ = jsonv.AsString(field("step"))
	health, _ := jsonv.AsF64(field("health"))
	info.Health = float32(health)
	food, _ := jsonv.AsU64(field("food"))
	info.Food = uint32(food)
	if lines, ok := jsonv.AsArray(field("perception")); ok {
		for _, line := range lines {
			if s, ok := jsonv.AsString(line); ok {
				info.Perception = append(info.Perception, s)
			}
		}
	}
	if nodes, ok := jsonv.AsArray(field("path")); ok {
		for _, node := range nodes {
			list, ok := jsonv.AsArray(node)
			if !ok || len(list) < 3 {
				continue
			}
			x, okX := jsonv.AsF64(list[0])
			y, okY := jsonv.AsF64(list[1])
			z, okZ := jsonv.AsF64(list[2])
			if okX && okY && okZ {
				info.Path = append(info.Path, [3]float64{x, y, z})
			}
		}
	}
	return info
}

// BridgeHUD copies source's HUD into board every 250 ms until stop closes.
func BridgeHUD(source HudSource, board *HudBoard, stop <-chan struct{}) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		hud := source.HUD()
		if hud == nil {
			continue
		}
		for _, name := range hud.Keys() {
			value, _ := hud.Get(name)
			board.Set(name, HudInfoOf(name, value))
		}
	}
}
