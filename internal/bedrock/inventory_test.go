package bedrock

import (
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestComponentsOfCustomItems(t *testing.T) {
	entry := func(name string, id int16, components map[string]any) protocol.ItemEntry {
		return protocol.ItemEntry{Name: name, RuntimeID: id, ComponentBased: true, Data: map[string]any{"components": components}}
	}
	s, _ := plainsSession(t, map[string][]byte{"texts/en_us.lang": []byte("item.test.blade=Long blade\n")}, func(d *minecraft.GameData) {
		d.Items = []protocol.ItemEntry{
			entry("test:blade", 900, map[string]any{
				"item_properties":                  map[string]any{"minecraft:icon": "blade", "max_stack_size": int32(1), "hand_equipped": byte(1), "foil": byte(1), "use_duration": int32(40)},
				"minecraft:display_name":           map[string]any{"value": "item.test.blade"},
				"minecraft:durability":             map[string]any{"max_durability": int32(250), "damage_chance": map[string]any{"min": int32(100), "max": int32(100)}},
				"item_tags":                        []any{"test:sharp"},
				"minecraft:unheard_of_by_anything": map[string]any{"x": []int32{1, 2}}}),
			entry("test:crown", 901, map[string]any{
				"minecraft:icon":           map[string]any{"texture": "crown"},
				"minecraft:max_stack_size": map[string]any{"value": byte(16)},
				"minecraft:glint":          map[string]any{"value": byte(1)},
				"minecraft:wearable":       map[string]any{"slot": "slot.armor.head", "protection": int32(2)},
				"minecraft:block_placer":   map[string]any{"block": map[string]any{"name": "test:statue"}},
				"minecraft:tags":           map[string]any{"tags": []any{"test:royal", "test:gold"}},
				"minecraft:use_modifiers":  map[string]any{"use_duration": float32(1.5)}}),
			entry("test:broken", 902, map[string]any{"item_properties": int32(4), "minecraft:icon": []any{"a"}, "minecraft:durability": "much"}),
			{Name: "test:bare", RuntimeID: 903}}
	})
	item := func(name string) any {
		t.Helper()
		out, err := s.call(request{Cmd: "registry", Kind: "items", Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	check := func(name string, want map[string]any) {
		t.Helper()
		got := item(name)
		for field, value := range want {
			if v := at(t, got, field); v != value {
				t.Errorf("%s: %s = %v, want %v", name, field, v, value)
			}
		}
	}
	check("test:blade", map[string]any{"icon": "blade", "max_stack_size": 1., "hand_equipped": true, "glint": true, "use_seconds": 2., "display_name": "item.test.blade", "max_durability": 250., "custom": true})
	check("test:crown", map[string]any{"icon": "crown", "max_stack_size": 16., "glint": true, "wearable_slot": "slot.armor.head", "block": "test:statue", "use_seconds": 1.5})
	check("test:broken", map[string]any{"max_stack_size": 64., "glint": false})
	check("test:bare", map[string]any{"id": 903., "custom": false})
	if tags := at(t, item("test:crown"), "tags", 1); tags != "test:gold" || at(t, item("test:blade"), "tags", 0) != "test:sharp" {
		t.Error("tags", tags)
	}
	receive(t, s, &packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: stackItem(900, 1)})
	if held := at(t, s.topic(t, "inventory"), "inventory", 0); at(t, held, "display_name") != "Long blade" {
		t.Error(held)
	}
}

func TestWindowsOfEveryKind(t *testing.T) {
	s, sent := plainsSession(t, map[string][]byte{"texts/en_us.lang": []byte("test.bag=Bag of %s\n")}, testItems)
	tree := func(v map[string]any) []byte {
		b, err := nbt.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	window := func() any { return at(t, s.topic(t, "inventory"), "window") }

	receive(t, s, &packet.VirtualContainerOpen{WindowID: 9, SessionID: 5, Title: "%test.bag", Content: []protocol.ItemInstance{stackItem(344, 3), {}, stackItem(345, 1)}})
	if w := window(); at(t, w, "type") != "virtual_container" || at(t, w, "title") != "Bag of %s" || len(at(t, w, "slots").([]any)) != 3 || at(t, w, "slots", 2, "identifier") != "minecraft:saddle" {
		t.Error(w)
	}
	receive(t, s, &packet.VirtualContainerClose{SessionID: 4, Kind: packet.VirtualContainerCloseKindRequest})
	if window() == nil {
		t.Error("closed by the number of another container")
	}
	*sent = nil
	receive(t, s, &packet.VirtualContainerClose{SessionID: 5, Kind: packet.VirtualContainerCloseKindRequest})
	if p := lastSent[*packet.VirtualContainerClose](t, sent); p.SessionID != 5 || p.Kind != packet.VirtualContainerCloseKindConfirmed || window() != nil {
		t.Error(p, window())
	}

	receive(t, s, &packet.UpdateTrade{WindowID: 10, VillagerUniqueID: 40, DisplayName: "Smith", TradeTier: 2, SerialisedOffers: tree(map[string]any{"Recipes": []any{map[string]any{"maxUses": int32(12), "buyA": map[string]any{"Name": "minecraft:emerald", "Count": byte(3)}}}})})
	if w := window(); at(t, w, "type") != "trade" || at(t, w, "title") != "Smith" || at(t, w, "tier") != 2. || at(t, w, "trades", "Recipes", 0, "buyA", "Count") != 3. {
		t.Error(w)
	}
	receive(t, s, &packet.UpdateEquip{WindowID: 11, EntityUniqueID: 20, SerialisedInventoryData: tree(map[string]any{"slots": []any{map[string]any{"slotNumber": int32(0)}}})})
	if w := window(); at(t, w, "type") != "horse" || at(t, w, "equipment", "slots", 0, "slotNumber") != 0. {
		t.Error(w)
	}
	receive(t, s, &packet.ContainerOpen{WindowID: 12, ContainerType: protocol.ContainerTypeEnchantment}, &packet.PlayerEnchantOptions{Options: []protocol.EnchantmentOption{{Cost: 7, Name: "elder free", RecipeNetworkID: 3}}},
		&packet.ContainerSetData{WindowID: 12, Key: 1, Value: 15}, &packet.ContainerSetData{WindowID: 13, Key: 2, Value: 1})
	if w := window(); at(t, w, "type") != "enchantment" || at(t, w, "enchants", 0, "cost") != 7. || at(t, w, "data", "1") != 15. || at(t, w, "data", "2") != nil {
		t.Error(w)
	}
	receive(t, s, &packet.UpdateTrade{WindowID: 14, SerialisedOffers: []byte{9, 9, 9}})
	if text := strings.Join(s.problemList, "\n"); !strings.Contains(text, "UpdateTrade: ") {
		t.Error("offers that cannot be read are told:", text)
	}
}
