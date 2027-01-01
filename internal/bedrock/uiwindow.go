package bedrock

import (
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// The screens of containers. Their files ask for the items by the name of a
// collection, which stands for some slots of a window.

type containerScreen struct {
	name, title string
	// slots are the collections of the window's own slots, and where each
	// begins.
	slots map[string]int
}

func chestOf(name, title string) containerScreen {
	return containerScreen{name, title, map[string]int{"container_items": 0}}
}

var containerScreens = map[int]containerScreen{
	protocol.ContainerTypeDispenser:    chestOf("redstone.dispenser_screen", "container.dispenser"),
	protocol.ContainerTypeDropper:      chestOf("redstone.dropper_screen", "container.dropper"),
	protocol.ContainerTypeHopper:       chestOf("redstone.hopper_screen", "container.hopper"),
	protocol.ContainerTypeCartHopper:   chestOf("redstone.hopper_screen", "container.hopper"),
	protocol.ContainerTypeFurnace:      {"furnace.furnace_screen", "container.furnace", map[string]int{"furnace_ingredient_items": 0, "furnace_fuel_items": 1, "furnace_output_items": 2}},
	protocol.ContainerTypeBrewingStand: {"brewing_stand.brewing_stand_screen", "container.brewing", map[string]int{"brewing_input_item": 0, "brewing_result_items": 1, "brewing_fuel_item": 4}},
}

// containerScreenOf picks the screen of the window that is open.
func (s *session) containerScreenOf(w *window) (containerScreen, bool) {
	kind := int(w.kind)
	switch kind {
	case protocol.ContainerTypeContainer, protocol.ContainerTypeCartChest, protocol.ContainerTypeChestBoat:
		if len(s.slots(w.id)) > 27 {
			return chestOf("chest.large_chest_screen", "container.chestDouble"), true
		}
		switch nbtString(s.blockEntity(w.position)["id"]) {
		case "ShulkerBox":
			return chestOf("chest.shulker_box_screen", "container.shulkerbox"), true
		case "Barrel":
			return chestOf("chest.barrel_screen", "container.barrel"), true
		case "EnderChest":
			return chestOf("chest.ender_chest_screen", "container.enderchest"), true
		}
		return chestOf("chest.small_chest_screen", "container.chest"), true
	case protocol.ContainerTypeVirtualContainer:
		return containerScreen{"virtual_container.virtual_container_screen", "", map[string]int{"virtual_container_items": 0}}, true
	}
	c, ok := containerScreens[kind]
	return c, ok
}

func (s *session) windowScreen(w *window) *openScreen {
	c, ok := s.containerScreenOf(w)
	if !ok {
		return nil
	}
	title, localize := w.title, false
	if title == "" {
		title, localize = c.title, true
	}
	vars := map[string]any{"$container_title": title, "$localize_title": localize}
	rows := max(1, min(6, (len(s.slots(w.id))+8)/9))
	for i := 1; i <= 6; i++ {
		vars["$container_rows_"+strconv.Itoa(i)] = i == rows
	}
	return s.openUI(c.name, w, vars, func(m *uiModel) {
		data := func(key int32, most float64) float64 {
			if most <= 0 {
				return 0
			}
			return max(0, min(1, float64(w.data[key])/most))
		}
		m.globals = map[string]any{"#close_button_visible": true, "#show_persistent_bundle_hover_text": true, "#is_container_screen": true, "#tts_enabled": false,
			"#furnace_arrow_ratio": 1 - data(0, 200), "#furnace_flame_ratio": 1 - data(1, max(1, float64(w.data[2]))),
			"#brewing_arrow_ratio": 1 - data(0, 400), "#brewing_bubbles_ratio": 1 - data(0, 400), "#brewing_fuel_ratio": 1 - data(1, max(1, float64(w.data[2])))}
		m.slots = map[string]slotItem{"inventory_items": {protocol.WindowIDInventory, 9}, "hotbar_items": {protocol.WindowIDInventory, 0}}
		for name, first := range c.slots {
			m.slots[name] = slotItem{w.id, first}
		}
		m.collections = map[string]func(int, string) (any, bool){}
		for name, first := range m.slots {
			m.collections[name] = s.slotReader(first.window, first.index)
		}
	})
}

// slotReader gives what the files ask of the slots of a window.
func (s *session) slotReader(window uint32, first int) func(int, string) (any, bool) {
	return func(i int, name string) (any, bool) {
		var stack itemStack
		if slots := s.slots(window); i+first < len(slots) {
			stack = slots[i+first].Stack
		}
		full := stack.Count > 0
		damage, most := 0, 0
		if name == "#item_durability_visible" || name == "#item_durability_total_amount" || name == "#item_durability_current_amount" {
			if def := s.registry.items[s.itemName(stack.NetworkID)]; def != nil && full {
				damage, most = nbtInt(stack.NBTData["Damage"], 0), def.Durability
			}
		}
		switch name {
		case "#item_renderer_data":
			return slotItem{window, i + first}, true
		case "#inventory_stack_count":
			if stack.Count > 1 {
				return strconv.Itoa(int(stack.Count)), true
			}
			return "", true
		case "#stack_count_visible":
			return stack.Count > 1, true
		case "#hover_text":
			return s.hoverText(stack), true
		case "#slot_selected":
			return window == protocol.WindowIDInventory && first == 0 && i == s.held, true
		case "#item_durability_visible":
			return most > 0 && damage > 0, true
		case "#item_durability_total_amount":
			return float64(most), true
		case "#item_durability_current_amount":
			return float64(most - damage), true
		case "#is_selected_slot", "#inactive_item", "#item_storage_visible", "#item_lock", "#item_lock_in_inventory", "#item_lock_in_slot", "#disabled_filter_visible":
			return false, true
		case "#item_storage_total_amount", "#item_storage_current_amount", "#fade_in_icon_time_seconds":
			return 0., true
		case "#group_item_group_name", "#focus_identifier":
			return "", true
		}
		return nil, false
	}
}

// A slotItem stands for the item of a slot, which whoever draws it looks up.
type slotItem struct {
	window uint32
	index  int
}

func (s *session) stackIn(at slotItem) itemStack {
	if slots := s.slots(at.window); at.index < len(slots) {
		return slots[at.index].Stack
	}
	return itemStack{}
}

// hoverText is what the client writes beside the cursor for an item: its name,
// its enchantments and its lore, a line each.
func (s *session) hoverText(stack itemStack) string {
	if stack.Count == 0 {
		return ""
	}
	display := nbtMap(stack.NBTData["display"])
	lines := []string{s.itemTitle(stack)}
	for _, line := range s.enchantmentLines(stack) {
		if line != "" {
			lines = append(lines, line)
		}
	}
	for _, line := range nbtStrings(display["Lore"], 64) {
		lines = append(lines, "§5§o"+s.readText(line))
	}
	return strings.Join(lines, "\n")
}

// itemTitle is an item's own name, or the one of a language file.
func (s *session) itemTitle(stack itemStack) string {
	if name := nbtString(nbtMap(stack.NBTData["display"])["Name"]); name != "" {
		return s.readText(name)
	}
	full := s.itemName(stack.NetworkID)
	if def := s.registry.items[full]; def != nil && def.DisplayName != "" {
		return s.translate(def.DisplayName)
	}
	name := shortName(full)
	for _, key := range []string{"item." + name + ".name", "tile." + name + ".name", "item." + full, "tile." + full + ".name"} {
		if v, ok := s.lookup(key); ok {
			return v
		}
	}
	return strings.ReplaceAll(name, "_", " ")
}
