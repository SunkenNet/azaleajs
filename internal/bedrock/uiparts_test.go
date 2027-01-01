package bedrock

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// smallUI is a set of UI files with the screens that the client asks for, each
// only as large as the tests need it. Names of screens, factories, collections
// and bindings are those that the client knows.
func smallUI() map[string]string {
	return map[string]string{
		"textures/ui/white.png": string(pngBytes(drawn(4, 4, func(x, y int) color.NRGBA { return opaque(0xffffff) }))),
		"ui/_ui_defs.json":      `{"ui_defs": ["ui/hud_screen.json", "ui/scoreboards.json", "ui/server_form.json", "ui/chest_screen.json", "ui/npc_interact_screen.json", "ui/toast_screen.json"]}`,
		"ui/hud_screen.json": `{"namespace": "hud",
			"at": {"anchor_from": "top_left", "anchor_to": "top_left"},
			"hud_screen": {"type": "screen", "controls": [
				{"sidebar@scoreboard.sidebar": {}},
				{"titles": {"type": "panel", "factory": {"name": "hud_title_text_factory", "control_ids": {"hud_title_text": "title@hud.title"}}}},
				{"bars": {"type": "panel", "factory": {"name": "hud_actionbar_text_factory", "control_ids": {"hud_actionbar_text": "bar@hud.action_bar"}}}},
				{"popups": {"type": "panel", "anchor_from": "bottom_middle", "anchor_to": "bottom_middle", "size": [200, 50], "factory": {"name": "item_text_factory", "control_ids": {"item_text": "popup@hud.popup"}}}},
				{"chat@hud.at": {"type": "stack_panel", "orientation": "vertical", "size": [160, "100%c"], "offset": [4, 20], "collection_name": "chat_text_grid", "factory": {"name": "chat_item_factory", "control_ids": {"chat_item": "line@hud.chat_line"}}}},
				{"bosses": {"type": "grid", "size": [182, "default"], "anchor_from": "top_middle", "anchor_to": "top_middle", "grid_item_template": "hud.boss", "collection_name": "boss_bars", "grid_dimension_binding": "#boss_grid_dimension", "bindings": [{"binding_name": "#boss_grid_dimension"}]}}]},
			"title": {"type": "label", "text": "#hud_title_text_string", "font_size": "extra_large", "bindings": [{"binding_name": "#hud_title_text_string"}]},
			"action_bar": {"type": "label", "text": "$actionbar_text", "anchor_from": "bottom_middle", "anchor_to": "bottom_middle", "offset": [0, -60]},
			"popup": {"type": "label", "text": "#item_text", "anchor_from": "bottom_middle", "anchor_to": "bottom_middle", "bindings": [{"binding_name": "#item_text"}, {"binding_name": "#item_name_text_offset", "binding_name_override": "#offset"}]},
			"chat_line": {"type": "label", "text": "#chat_text", "size": ["100%", "default"], "bindings": [{"binding_name": "#chat_text", "binding_type": "collection", "binding_collection_name": "chat_text_grid"}]},
			"boss": {"type": "panel", "size": ["100%", 19], "controls": [
				{"boss_name": {"type": "label", "text": "#bossName", "anchor_from": "top_middle", "anchor_to": "top_middle", "bindings": [{"binding_name": "#bossName", "binding_type": "collection", "binding_collection_name": "boss_bars"}]}},
				{"boss_fill": {"type": "image", "texture": "textures/ui/white", "keep_ratio": false, "size": [182, 5], "offset": [0, 7], "clip_direction": "left", "color": "#color", "bindings": [
					{"binding_name": "#progress_percentage", "binding_name_override": "#clip_ratio", "binding_type": "collection", "binding_collection_name": "boss_bars"},
					{"binding_name": "#bar_color", "binding_name_override": "#color", "binding_type": "collection", "binding_collection_name": "boss_bars"}]}}]}}`,
		"ui/scoreboards.json": `{"namespace": "scoreboard",
			"sidebar": {"type": "panel", "size": [120, 100], "anchor_from": "right_middle", "anchor_to": "right_middle", "bindings": [{"binding_name": "#scoreboard_sidebar_visible", "binding_name_override": "#visible"}], "controls": [
				{"head": {"type": "label", "text": "#objective_sidebar_name", "anchor_from": "top_middle", "anchor_to": "top_middle", "bindings": [{"binding_name": "#objective_sidebar_name"}]}},
				{"rows": {"type": "stack_panel", "orientation": "vertical", "size": ["100%", "100%c"], "anchor_from": "top_left", "anchor_to": "top_left", "offset": [0, 12], "collection_name": "scoreboard_players",
					"factory": {"name": "rows", "control_name": "scoreboard.row"}, "bindings": [{"binding_name": "#scoreboard_sidebar_size", "binding_name_override": "#collection_length"}]}}]},
			"row": {"type": "label", "$widest|default": 60, "text": "#player_name_sidebar", "max_size": ["$widest", 10], "bindings": [{"binding_name": "#player_name_sidebar", "binding_type": "collection", "binding_collection_name": "scoreboard_players"}]}}`,
		"ui/server_form.json": `{"namespace": "server_form",
			"third_party_server_screen": {"type": "screen", "controls": [
				{"forms": {"type": "panel", "factory": {"name": "server_form_factory", "control_ids": {"long_form": "server_form.long_form", "custom_form": "server_form.custom_form"}}}},
				{"questions": {"type": "panel", "factory": {"name": "popup_dialog_factory", "control_ids": {"modal_dialog_popup": "server_form.question"}}}}]},
			"long_form": {"type": "panel", "size": [200, 180], "controls": [
				{"title": {"type": "label", "text": "#title_text", "layer": 2, "anchor_from": "top_middle", "anchor_to": "top_middle"}},
				{"buttons": {"type": "stack_panel", "orientation": "vertical", "size": ["100%", "100%c"], "offset": [0, 20], "anchor_from": "top_left", "anchor_to": "top_left", "collection_name": "form_buttons",
					"factory": {"name": "buttons", "control_ids": {"button": "@server_form.button", "label": "@server_form.words", "header": "@server_form.words", "divider": "@server_form.words"}}, "bindings": [{"binding_name": "#form_button_contents", "binding_name_override": "#collection_length"}]}}]},
			"words": {"type": "label", "text": "#form_button_text", "size": ["100%", 12], "bindings": [{"binding_name": "#form_button_text", "binding_type": "collection", "binding_collection_name": "form_buttons"}]},
			"button": {"type": "button", "size": ["100%", 30], "default_control": "rest", "hover_control": "over", "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "button.form_button_click", "mapping_type": "pressed"}], "controls": [
				{"rest": {"type": "image", "texture": "textures/ui/white", "color": [0, 0, 1]}}, {"over": {"type": "image", "texture": "textures/ui/white", "color": [0, 1, 0]}},
				{"button_text@server_form.words": {"layer": 1, "size": ["100%", "default"]}}]},
			"custom_form": {"type": "panel", "size": [200, 180], "controls": [
				{"inputs": {"type": "stack_panel", "orientation": "vertical", "size": ["100%", "100%c"], "anchor_from": "top_left", "anchor_to": "top_left", "collection_name": "custom_form",
					"factory": {"name": "inputs", "control_ids": {"toggle": "@server_form.switch", "slider": "@server_form.slide", "input": "@server_form.field"}}, "bindings": [{"binding_name": "#custom_form_length", "binding_name_override": "#collection_length"}]}},
				{"submit": {"type": "button", "size": [100, 20], "anchor_from": "bottom_middle", "anchor_to": "bottom_middle", "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "button.submit_custom_form", "mapping_type": "pressed"}]}}]},
			"switch": {"type": "toggle", "size": ["100%", 20], "toggle_name": "switch", "controls": [{"switch_text": {"type": "label", "text": "#custom_text", "bindings": [{"binding_name": "#custom_text", "binding_type": "collection", "binding_collection_name": "custom_form"}]}}]},
			"slide": {"type": "panel", "size": ["100%", 30], "controls": [{"slide_text": {"type": "label", "text": "#custom_slider_text", "anchor_from": "top_left", "anchor_to": "top_left", "bindings": [{"binding_name": "#custom_slider_text", "binding_type": "collection", "binding_collection_name": "custom_form"}]}},
				{"slide_bar": {"type": "slider", "size": [100, 10], "anchor_from": "bottom_left", "anchor_to": "bottom_left", "bindings": [{"binding_name": "#custom_slider_value", "binding_name_override": "#slider_value", "binding_type": "collection", "binding_collection_name": "custom_form"}]}}]},
			"field": {"type": "edit_box", "size": ["100%", 20], "controls": [{"field_text": {"type": "label", "text": "#custom_input_text", "bindings": [{"binding_name": "#custom_input_text", "binding_type": "collection", "binding_collection_name": "custom_form"}]}}]},
			"question": {"type": "panel", "size": [200, 100], "controls": [{"asked": {"type": "label", "text": "#modal_label_text"}},
				{"yes": {"type": "button", "size": [90, 20], "anchor_from": "bottom_left", "anchor_to": "bottom_left", "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "popup_dialog.left_button", "mapping_type": "pressed"}], "controls": [{"yes_text": {"type": "label", "text": "#modal_left_button_text"}}]}},
				{"no": {"type": "button", "size": [90, 20], "anchor_from": "bottom_right", "anchor_to": "bottom_right", "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "popup_dialog.rightcancel_button", "mapping_type": "pressed"}], "controls": [{"no_text": {"type": "label", "text": "#modal_rightcancel_button_text"}}]}}]}}`,
		"ui/chest_screen.json": `{"namespace": "chest",
			"small_chest_screen": {"type": "screen", "controls": [{"chest_panel": {"type": "panel", "size": [176, 120], "controls": [
				{"title": {"type": "label", "text": "$container_title", "anchor_from": "top_left", "anchor_to": "top_left"}},
				{"slots": {"type": "grid", "size": [162, 54], "offset": [7, 15], "anchor_from": "top_left", "anchor_to": "top_left", "grid_dimensions": [9, 3], "grid_item_template": "chest.slot", "collection_name": "container_items"}}]}}]},
			"slot": {"type": "button", "size": [18, 18], "default_control": "", "hover_control": "tip", "controls": [
				{"item": {"type": "custom", "renderer": "inventory_item_renderer", "size": [16, 16], "bindings": [{"binding_name": "#item_renderer_data", "binding_type": "collection", "binding_collection_name": "container_items"}]}},
				{"tip": {"type": "custom", "renderer": "hover_text_renderer", "layer": 30, "hover_text": "#hover_text", "bindings": [{"binding_name": "#hover_text", "binding_type": "collection", "binding_collection_name": "container_items"}]}}]}}`,
		"ui/npc_interact_screen.json": `{"namespace": "npc_interact",
			"npc_screen": {"type": "screen", "controls": [
				{"name": {"type": "label", "text": "#title_text", "anchor_from": "top_middle", "anchor_to": "top_middle", "bindings": [{"binding_name": "#title_text"}]}},
				{"said": {"type": "label", "text": "#dialogtext", "bindings": [{"binding_name": "#dialogtext"}]}},
				{"who": {"type": "custom", "renderer": "actor_portrait_renderer", "size": [80, 100], "anchor_from": "left_middle", "anchor_to": "left_middle"}},
				{"answers": {"type": "grid", "size": [300, "default"], "anchor_from": "bottom_middle", "anchor_to": "bottom_middle", "grid_item_template": "npc_interact.answer", "collection_name": "student_buttons_collection", "grid_dimension_binding": "#student_button_grid_dimensions", "bindings": [{"binding_name": "#student_button_grid_dimensions"}]}}]},
			"answer": {"type": "panel", "size": ["33.3333%", 20], "bindings": [{"binding_name": "#student_button_visible", "binding_name_override": "#visible", "binding_type": "collection", "binding_collection_name": "student_buttons_collection"}], "controls": [
				{"press": {"type": "button", "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "button.student_button", "mapping_type": "pressed"}], "controls": [
					{"answer_text": {"type": "label", "text": "#student_button_text", "bindings": [{"binding_name": "#student_button_text", "binding_type": "collection", "binding_collection_name": "student_buttons_collection"}]}}]}}]}}`,
		"ui/toast_screen.json": `{"namespace": "toast_screen",
			"toast_screen": {"type": "screen", "controls": [{"toasts": {"type": "panel", "factory": {"name": "toast_factory", "control_ids": {"popup": "toast_screen.popup"}}}}]},
			"popup": {"type": "panel", "$toast_label_offset|default": [0, 5], "size": "$popup_size", "anchor_from": "top_middle", "anchor_to": "top_middle", "controls": [
				{"toast_title": {"type": "label", "text": "#toast_title", "anchor_from": "top_left", "anchor_to": "top_left", "offset": "$toast_label_offset", "bindings": [{"binding_name": "#toast_title"}]}},
				{"toast_more": {"type": "label", "text": "#toast_subtitle", "anchor_from": "bottom_left", "anchor_to": "bottom_left", "bindings": [{"binding_name": "#toast_subtitle"}]}}]}}`,
	}
}

// partsOf are the parts that show, by name. Those of one name are in a list.
func partsOf(t testing.TB, s *session) map[string][]object {
	t.Helper()
	layout, err := s.screenLayout("")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]object{}
	for _, row := range layout["parts"].([]object) {
		name := row["name"].(string)
		out[name] = append(out[name], row)
	}
	return out
}

func textsOf(rows []object) string {
	var out []string
	for _, row := range rows {
		if shown, ok := row["shown"]; ok {
			out = append(out, fmt.Sprint(shown))
			continue
		}
		out = append(out, fmt.Sprint(row["text"]))
	}
	return strings.Join(out, "|")
}

func middleOf(t testing.TB, rows []object, i int) (float64, float64) {
	t.Helper()
	if i >= len(rows) {
		t.Fatalf("there are only %d of them", len(rows))
	}
	r := rows[i]
	return r["x"].(float64) + r["width"].(float64)/2, r["y"].(float64) + r["height"].(float64)/2
}

func showSidebar(t testing.TB, s *session, title string, lines ...string) {
	receive(t, s, &packet.SetDisplayObjective{DisplaySlot: "sidebar", ObjectiveName: "o", DisplayName: title, CriteriaName: "dummy"})
	var entries []protocol.ScoreboardEntry
	for i, line := range lines {
		entries = append(entries, protocol.ScoreboardEntry{EntryID: int64(i + 1), ObjectiveName: "o", Score: int32(i), IdentityType: protocol.ScoreboardIdentityFakePlayer, DisplayName: line})
	}
	receive(t, s, &packet.SetScore{Entries: entries})
}

func TestTheHUDOfThePacks(t *testing.T) {
	s, _ := uiSession(t, smallUI(), nil)
	s.ui.size = [2]float64{480, 278}
	parts := partsOf(t, s)
	if len(parts["head"]) != 0 {
		t.Error("a sidebar without an objective")
	}
	showSidebar(t, s, "Town", "short", "a line that is too long for it", "§alast")
	receive(t, s, &packet.BossEvent{BossEntityUniqueID: 9, EventType: packet.BossEventShow, BossBarTitle: "Dragon", HealthPercentage: .25, Colour: 2},
		&packet.Text{TextType: packet.TextTypeChat, SourceName: "Ann", Message: "hello"}, &packet.Text{TextType: packet.TextTypeRaw, Message: "welcome"},
		&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "Level up", FadeInDuration: 10, RemainDuration: 20, FadeOutDuration: 10}, &packet.SetTitle{ActionType: packet.TitleActionSetActionBar, Text: "+5"})
	stepTicksScreen(s, 1)
	parts = partsOf(t, s)
	for name, want := range map[string]string{"head": "Town", "row": "short|a line that...|§alast", "boss_name": "Dragon", "line": "<Ann> hello|welcome", "title": "Level up", "bar": "+5"} {
		if got := textsOf(parts[name]); got != want {
			t.Errorf("%s says %q, not %q", name, got, want)
		}
	}
	// The rows lie below each other at the left of the sidebar, which is in the
	// middle of the right side.
	for i, row := range parts["row"] {
		if row["x"] != 360. || row["y"] != 89.+12+10*float64(i) || (row["shown"] != nil) != (i == 1) {
			t.Errorf("line %d is at %v,%v, and shows %v", i, row["x"], row["y"], row["shown"])
		}
	}
	if w := parts["row"][1]["width"].(float64); w > 60 {
		t.Errorf("the line that is cut is %g wide", w)
	}
	// A quarter of the bar's health is left.
	im := s.shot(1920, 1111)
	bar := parts["boss_fill"][0]
	at := func(x float64) color.RGBA {
		return im.RGBAAt(int((bar["x"].(float64)+x)*4), int((bar["y"].(float64)+2)*4))
	}
	if full, empty := at(40), at(60); full == empty || !(full.R > 200 || full.G > 200 || full.B > 200) {
		t.Errorf("the bar is %v where it is full and %v where it is not", full, empty)
	}
	// Titles go when their time is over, and so do lines of the chat.
	stepTicksScreen(s, 50)
	if parts = partsOf(t, s); len(parts["title"]) != 0 || len(parts["line"]) != 2 {
		t.Error("after the title's time", textsOf(parts["title"]), textsOf(parts["line"]))
	}
	stepTicksScreen(s, 250)
	if parts = partsOf(t, s); len(parts["line"]) != 0 {
		t.Error("the chat stays", textsOf(parts["line"]))
	}
}

// The name of an item that is taken into the hand stands higher above a row of
// armour.
func TestTheNameOfAnItemStandsAboveTheArmour(t *testing.T) {
	s, _ := uiSession(t, smallUI(), nil)
	s.ui.size = [2]float64{480, 278}
	s.setItems([]protocol.ItemEntry{{Name: "minecraft:compass", RuntimeID: 400}, {Name: "minecraft:iron_chestplate", RuntimeID: 401}})
	name := func() float64 {
		item := stackItem(400, 1)
		item.Stack.NBTData = map[string]any{"display": map[string]any{"Name": "Map"}}
		receive(t, s, &packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: protocol.ItemInstance{}})
		stepTicksScreen(s, 2)
		receive(t, s, &packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: item})
		stepTicksScreen(s, 2)
		p := partsOf(t, s)["popup"]
		if textsOf(p) != "Map" {
			t.Fatalf("the popup says %q", textsOf(p))
		}
		return p[0]["y"].(float64)
	}
	plain := name()
	// An empty hand leaves it there.
	if err := s.selectSlot(4); err != nil {
		t.Fatal(err)
	}
	stepTicksScreen(s, 1)
	if p := partsOf(t, s)["popup"]; textsOf(p) != "Map" {
		t.Errorf("with an empty hand the popup says %q", textsOf(p))
	}
	if err := s.selectSlot(0); err != nil {
		t.Fatal(err)
	}
	receive(t, s, &packet.InventoryContent{WindowID: protocol.WindowIDArmour, Content: []protocol.ItemInstance{{}, stackItem(401, 1), {}, {}}})
	if worn := name(); worn != plain-10 {
		t.Errorf("with armour it is at %g, without at %g", worn, plain)
	}
}

// The client names enchantments below the name. An empty list of them leaves a
// line of its own.
func TestEnchantmentsAreNamed(t *testing.T) {
	ui := smallUI()
	ui["texts/en_US.lang"] = "enchantment.damage.all=Sharpness\nenchantment.curse.binding=Curse of Binding\nenchantment.level.2=II\nitem.compass.name=Compass\n"
	s, _ := uiSession(t, ui, nil)
	s.setItems([]protocol.ItemEntry{{Name: "minecraft:compass", RuntimeID: 400}})
	item := func(ench any) itemStack {
		stack := stackItem(400, 1).Stack
		if ench != nil {
			stack.NBTData = map[string]any{"ench": ench, "display": map[string]any{"Lore": []any{"old"}}}
		}
		return stack
	}
	two := item([]any{map[string]any{"id": int16(9), "lvl": int16(2)}, map[string]any{"id": int16(27), "lvl": int16(30)}, map[string]any{"id": int16(-4)}, 3})
	if got := s.hoverText(two); got != "Compass\n§7Sharpness II\n§cCurse of Binding 30\n§5§oold" {
		t.Errorf("%q", got)
	}
	if got := s.hoverText(item([]any{})); got != "Compass\n§5§oold" {
		t.Errorf("without one: %q", got)
	}
	s.receive(&packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: protocol.ItemInstance{Stack: item([]any{})}})
	stepTicksScreen(s, 1)
	if got := s.screen.itemText.text; got != "Compass\n" {
		t.Errorf("in the hand: %q", got)
	}
}

// Packs keep a title that says something to them, also when the next one comes
// before anybody takes a picture.
func TestAPackKeepsATitle(t *testing.T) {
	s, _ := uiSession(t, smallUI(), map[string][]byte{"ui/hud_screen.json": []byte(`{"hud_screen": {"modifications": [{"array_name": "controls", "operation": "insert_back", "value": [
		{"kept": {"type": "label", "text": "#text", "size": [200, 10], "property_bag": {"#text": "nothing yet"}, "bindings": [
			{"binding_name": "#hud_title_text_string"},
			{"binding_name": "#hud_title_text_string", "binding_name_override": "#text", "binding_condition": "visibility_changed"},
			{"binding_type": "view", "source_property_name": "(not (#hud_title_text_string = '') and (('%.3s' * #hud_title_text_string) = 'tab'))", "target_property_name": "#visible"}]}}]}]},
		"title": {"bindings": [{"binding_name": "#hud_title_text_string"}, {"binding_type": "view", "source_property_name": "(not (('%.3s' * #hud_title_text_string) = 'tab'))", "target_property_name": "#visible"}]}}`)})
	title := func(text string) {
		receive(t, s, &packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: text, RemainDuration: 20})
		stepTicksScreen(s, 1)
	}
	title("tabAnn, Ben")
	if p := partsOf(t, s); textsOf(p["kept"]) != "tabAnn, Ben" || len(p["title"]) != 0 {
		t.Error("the title for the pack", textsOf(p["kept"]), textsOf(p["title"]))
	}
	title("tabAnn")
	title("Hello")
	if p := partsOf(t, s); len(p["kept"]) != 0 || textsOf(p["title"]) != "Hello" {
		t.Error("the title for the player", textsOf(p["kept"]), textsOf(p["title"]))
	}
}

func openForm(t testing.TB, s *session, id uint32, form string) map[string][]object {
	t.Helper()
	receive(t, s, &packet.ModalFormRequest{FormID: id, FormData: []byte(form)})
	stepTicksScreen(s, 1)
	return partsOf(t, s)
}

// answered is the last answer to a form.
func lastAnswer(t testing.TB, sent *[]packet.Packet) (uint32, string) {
	t.Helper()
	for i := len(*sent) - 1; i >= 0; i-- {
		if p, ok := (*sent)[i].(*packet.ModalFormResponse); ok {
			data, _ := p.ResponseData.Value()
			return p.FormID, strings.TrimSpace(string(data))
		}
	}
	t.Fatal("no form was answered")
	return 0, ""
}

func TestFormsAreClickedWhereTheFilesPutThem(t *testing.T) {
	s, sent := uiSession(t, smallUI(), map[string][]byte{
		// The pack lays out forms whose title begins with a word of its own.
		"ui/server_form.json": []byte(`{"long_form": {"modifications": [{"array_name": "controls", "control_name": "title", "operation": "insert_after", "value": [
			{"banner": {"type": "image", "texture": "textures/ui/white", "size": [200, 40], "offset": [0, -60], "bindings": [{"binding_type": "view", "source_property_name": "(('%.4s' * #title_text) = 'shop')", "target_property_name": "#visible"}]}}]}]}}`)})
	s.ui.size = [2]float64{480, 278}
	list := `{"type":"form","title":%q,"content":"","buttons":[{"text":"First"},{"text":"Second"}]}`
	p := openForm(t, s, 1, fmt.Sprintf(list, "menu"))
	if textsOf(p["button_text"]) != "First|Second" || len(p["banner"]) != 0 || len(p["rest"]) != 2 {
		t.Fatalf("the form shows %v", p)
	}
	x, y := middleOf(t, p["rest"], 1)
	if over, err := s.pointAt(x, y); err != nil || at(t, over, "over", "button") != "button.form_button_click" {
		t.Errorf("over the second button: %v %v", over, err)
	}
	if p = partsOf(t, s); len(p["over"]) != 1 || len(p["rest"]) != 1 {
		t.Error("the button under the mouse does not change", len(p["over"]), len(p["rest"]))
	}
	if out, err := s.clickAt(0, 0, false, false, nil); err != nil || out["over"] != nil {
		t.Errorf("a click beside the form: %v %v", out, err)
	}
	if _, err := s.clickAt(x, y, false, false, nil); err != nil {
		t.Fatal(err)
	}
	if id, answer := lastAnswer(t, sent); id != 1 || answer != "1" {
		t.Errorf("form %d is answered with %s", id, answer)
	}
	if p = openForm(t, s, 2, fmt.Sprintf(list, "shop of Ann")); len(p["banner"]) != 1 {
		t.Error("the pack does not see its title")
	}

	p = openForm(t, s, 3, `{"type":"custom_form","title":"t","content":[{"type":"toggle","text":"Sound","default":false},{"type":"slider","text":"Size","min":0,"max":10,"step":1,"default":5},{"type":"input","text":"Name","placeholder":"","default":""}]}`)
	if textsOf(p["switch_text"]) != "Sound" || textsOf(p["slide_text"]) != "Size: 5" {
		t.Fatalf("the inputs show %v", p)
	}
	press := func(name string, share float64, text *string) object {
		t.Helper()
		r := partsOf(t, s)[name]
		if len(r) == 0 {
			t.Fatal("no", name)
		}
		_, y := middleOf(t, r, 0)
		out, err := s.clickAt(r[0]["x"].(float64)+share*r[0]["width"].(float64), y, false, false, text)
		if err != nil {
			t.Fatal(name, err)
		}
		return out
	}
	said := "Ann"
	press("switch", .5, nil)
	press("slide_bar", .8, nil)
	press("field", .5, &said)
	press("submit", .5, nil)
	if id, answer := lastAnswer(t, sent); id != 3 || answer != `[true,8,"Ann"]` {
		t.Errorf("form %d is answered with %s", id, answer)
	}

	p = openForm(t, s, 4, `{"type":"modal","title":"t","content":"Sure?","button1":"Yes","button2":"No"}`)
	if textsOf(p["asked"]) != "Sure?" || textsOf(p["yes_text"])+textsOf(p["no_text"]) != "YesNo" {
		t.Errorf("the question shows %v", p)
	}
	press("no", .5, nil)
	if id, answer := lastAnswer(t, sent); id != 4 || answer != "false" {
		t.Errorf("question %d is answered with %s", id, answer)
	}
}

func openChest(t testing.TB, s *session, title string, items map[int]protocol.ItemInstance) {
	t.Helper()
	slots := make([]protocol.ItemInstance, 27)
	for i, item := range items {
		item.StackNetworkID = int32(i + 1)
		slots[i] = item
	}
	receive(t, s, &packet.ContainerOpen{WindowID: 7, ContainerType: 0, ContainerPosition: protocol.BlockPos{0, 5, 0}}, &packet.InventoryContent{WindowID: 7, Content: slots})
	if s.window == nil {
		t.Fatal("no window")
	}
	s.window.title = title
}

// A pack reads more out of a chest's title than the client shows: this one cuts
// off what it knows by its length, from a variable in its property bag.
func TestAChestOfThePacks(t *testing.T) {
	files := map[string][]byte{
		"ui/chest_screen.json": []byte(`{"small_chest_screen": {"modifications": [{"array_name": "controls", "operation": "insert_back", "value": [
			{"rest_of_title": {"type": "label", "text": "#text", "property_bag": {"#own": "$container_title"}, "bindings": [{"binding_type": "view", "source_property_name": "(#own - ('%.111s' * #own))", "target_property_name": "#text"}]}}]}]}}`),
		"textures/item_texture.json": []byte(`{"texture_data": {"gem": {"textures": "textures/items/gem"}}}`),
		"textures/items/gem.png":     pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return opaque(0xff00ff) })),
	}
	s, _ := uiSession(t, smallUI(), files)
	s.ui.size = [2]float64{480, 278}
	s.setItems([]protocol.ItemEntry{{Name: "test:gem", RuntimeID: 400, ComponentBased: true, Data: map[string]any{"components": map[string]any{"item_properties": map[string]any{"minecraft:icon": map[string]any{"textures": map[string]any{"default": "gem"}}}}}}})
	gem := stackItem(400, 3)
	gem.Stack.NBTData = map[string]any{"display": map[string]any{"Name": "§bGem", "Lore": []any{"§7shines"}}}
	openChest(t, s, strings.Repeat("-", 111)+"Offers", map[int]protocol.ItemInstance{10: gem})
	stepTicksScreen(s, 1)
	p := partsOf(t, s)
	if textsOf(p["rest_of_title"]) != "Offers" || len(p["item"]) != 27 {
		t.Fatalf("the chest shows %v and %d slots", textsOf(p["rest_of_title"]), len(p["item"]))
	}
	x, y := middleOf(t, p["item"], 10)
	im := s.shot(1920, 1111)
	if c := im.RGBAAt(int(x*4), int(y*4)); c != (color.RGBA{255, 0, 255, 255}) {
		t.Error("the picture of the item is", c)
	}
	if over, err := s.pointAt(x, y); err != nil || over["hover_text"] != "§bGem\n§5§o§7shines" {
		t.Errorf("over the item: %v %v", over, err)
	}
	// The hover text stands ten pixels to the right of the mouse and as many above.
	lit := s.shot(1920, 1111)
	box := image.Rectangle{}
	for py := range 1111 {
		for px := range 1920 {
			if im.RGBAAt(px, py) != lit.RGBAAt(px, py) {
				box = box.Union(image.Rect(px, py, px+1, py+1))
			}
		}
	}
	if want := image.Pt(int((x+10)*4), int((y-10)*4)); box.Min.X < want.X-1 || box.Min.X > want.X+24 || box.Min.Y < want.Y-1 || box.Min.Y > want.Y+24 {
		t.Errorf("the hover text is in %v, and the mouse at %g,%g", box, x*4, y*4)
	}
	if _, err := s.pointAt(1, 1); err != nil {
		t.Fatal(err)
	}
	if got := s.shot(1920, 1111); string(got.Pix) != string(im.Pix) {
		t.Error("the hover text stays")
	}
	out, err := s.clickAt(x, y, false, false, nil)
	if did, _ := json.Marshal(out["did"]); err != nil || !strings.Contains(string(did), `"slot":{"container":"window","slot":10}`) {
		t.Errorf("a click on the item: %v %v", out, err)
	}
}

func TestAnNPCInThePacksFiles(t *testing.T) {
	s, sent := uiSession(t, smallUI(), nil)
	s.ui.size = [2]float64{480, 278}
	joinPlayer(t, s, 31, "Ann", vec{4, 4, 6}, 90, skinOf(markedSkin(0xff00ff), nil), flagsOf())
	stepTicks(s, 1)
	receive(t, s, &packet.NPCDialogue{EntityUniqueID: 31, ActionType: packet.NPCDialogueActionOpen, NPCName: "Ann", Dialogue: "Hello!",
		ActionJSON: `[{"button_name":"Hi","text":"","mode":0,"type":1},{"button_name":"Who?","text":"","mode":0,"type":1},{"button_name":"So","text":"","mode":0,"type":1},{"button_name":"Bye","text":"","mode":0,"type":1}]`})
	stepTicksScreen(s, 1)
	p := partsOf(t, s)
	if textsOf(p["name"]) != "Ann" || textsOf(p["said"]) != "Hello!" || textsOf(p["answer_text"]) != "Hi|Who?|So|Bye" {
		t.Fatalf("the dialogue shows %v", p)
	}
	if a, b := p["press"][0], p["press"][3]; a["x"] != b["x"] || b["y"].(float64) != a["y"].(float64)+20 {
		t.Error("the fourth answer is not below the first", a, b)
	}
	// The hair of who speaks is seen on the left.
	im, hair := s.shot(1920, 1111), 0
	for y := 300; y < 800; y += 4 {
		for x := 0; x < 320; x += 4 {
			if c := im.RGBAAt(x, y); c.R > 120 && c.G < 40 && c.B > 120 {
				hair++
			}
		}
	}
	if hair < 40 {
		t.Error("nobody speaks", hair)
	}
	x, y := middleOf(t, p["press"], 1)
	if _, err := s.clickAt(x, y, false, false, nil); err != nil {
		t.Fatal(err)
	}
	done := false
	for _, pk := range *sent {
		if r, ok := pk.(*packet.NPCRequest); ok && r.ActionType == 1 {
			done = true
		}
	}
	if !done {
		t.Errorf("the second answer is not sent: %v", *sent)
	}
}

func TestAToastOfThePacks(t *testing.T) {
	s, _ := uiSession(t, smallUI(), nil)
	for _, c := range []struct {
		message string
		y       float64
	}{{"more", 0}, {"", 5}} {
		s.screen.toasts, s.ui.toasts = nil, nil
		receive(t, s, &packet.ToastRequest{Title: "Done", Message: c.message})
		stepTicksScreen(s, 1)
		s.shot(1920, 1111)
		if s.ui.toasts == nil {
			t.Fatal("no toast")
		}
		title := s.ui.toasts.Find("toast_title")
		if title.Written() != "Done" || title.Box().Y != c.y {
			t.Errorf("with %q below it the title is %q at %g, not at %g", c.message, title.Written(), title.Box().Y, c.y)
		}
	}
}

// What a control says about its picture is what is drawn.
func TestPicturesOnAScreen(t *testing.T) {
	ui := smallUI()
	delete(ui, "ui/hud_screen.json")
	place := func(name, more string) string {
		return fmt.Sprintf(`{%q: {"type": "image", "anchor_from": "top_left", "anchor_to": "top_left", %s}}`, name, more)
	}
	parts := []string{
		// A frame of three pixels around a red middle, stretched without its rim.
		place("sliced", `"texture": "textures/ui/frame", "size": [40, 20], "offset": [0, 0]`),
		// The right half of a picture with two halves.
		place("cut_out", `"texture": "textures/ui/halves", "uv": [8, 0], "uv_size": [8, 16], "size": [20, 20], "offset": [50, 0], "keep_ratio": false`),
		// Two squares side by side keep their shape in a place that is too high.
		place("kept", `"texture": "textures/ui/wide", "size": [20, 40], "offset": [80, 0], "keep_ratio": true`),
		place("stretched", `"texture": "textures/ui/wide", "size": [20, 40], "offset": [110, 0], "keep_ratio": false`),
		place("painted", `"texture": "textures/ui/white", "color": [0, 1, 0], "alpha": 0.5, "size": [20, 20], "offset": [140, 0]`),
		place("clipped", `"texture": "textures/ui/white", "clip_direction": "down", "clip_ratio": 0.5, "size": [20, 20], "offset": [170, 0]`),
		`{"window": {"type": "panel", "anchor_from": "top_left", "anchor_to": "top_left", "size": [10, 10], "offset": [200, 0], "clips_children": true, "controls": [` + place("large", `"texture": "textures/ui/white", "size": [20, 20]`) + `]}}`,
		`{"low": {"type": "panel", "anchor_from": "top_left", "anchor_to": "top_left", "layer": 5, "controls": [` + place("below", `"texture": "textures/ui/white", "color": [1, 0, 0], "size": [20, 20], "offset": [230, 0]`) + `]}}`,
		place("above", `"texture": "textures/ui/white", "color": [0, 0, 1], "layer": 9, "size": [10, 20], "offset": [230, 0]`),
	}
	ui["ui/hud_screen.json"] = `{"namespace": "hud", "hud_screen": {"type": "screen", "controls": [` + strings.Join(parts, ",") + `]}}`
	halves := func(x, y int) color.NRGBA {
		if x < 8 {
			return opaque(0xff0000)
		}
		return opaque(0x0000ff)
	}
	s, _ := uiSession(t, ui, map[string][]byte{
		"textures/ui/frame.png": pngBytes(drawn(8, 8, func(x, y int) color.NRGBA {
			if x < 3 || y < 3 || x > 4 || y > 4 {
				return opaque(0xffff00)
			}
			return opaque(0xff0000)
		})),
		"textures/ui/frame.json": []byte(`{"nineslice_size": 3, "base_size": [8, 8]}`),
		"textures/ui/halves.png": pngBytes(drawn(16, 16, halves)),
		"textures/ui/wide.png":   pngBytes(drawn(16, 8, halves)),
		"textures/ui/white.png":  pngBytes(drawn(4, 4, func(x, y int) color.NRGBA { return opaque(0xffffff) })),
	})
	s.hideBody = true
	im := s.shot(1920, 1111)
	stepTicksScreen(s, 1)
	empty := im.RGBAAt(4*300, 4*5)
	near := func(a, b color.RGBA) bool {
		d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
		return d(a.R, b.R)+d(a.G, b.G)+d(a.B, b.B) < 90
	}
	red, blue, yellow, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 0, 255}, color.RGBA{255, 255, 255, 255}
	half := color.RGBA{empty.R / 2, uint8((int(empty.G) + 255) / 2), empty.B / 2, 255}
	for _, c := range []struct {
		name string
		x, y float64
		want color.RGBA
	}{
		{"the rim", 2, 10, yellow}, {"beside the rim", 4, 10, red}, {"the far rim", 38, 10, yellow}, {"before the far rim", 36, 10, red}, {"the lower rim", 20, 18, yellow},
		{"what is cut out", 52, 10, blue}, {"all of what is cut out", 68, 10, blue},
		{"above what keeps its shape", 85, 10, empty}, {"what keeps its shape", 85, 20, red}, {"its other half", 95, 20, blue},
		{"what is stretched", 115, 3, red}, {"all of it", 125, 38, blue},
		{"half of green", 150, 10, half},
		{"in the window", 205, 5, white}, {"beside the window", 215, 5, empty}, {"below the window", 205, 15, empty},
		{"the higher layer", 233, 10, blue}, {"the lower layer", 245, 10, red},
	} {
		if got := im.RGBAAt(int(c.x*4), int(c.y*4)); !near(got, c.want) {
			t.Errorf("%s is %v, not %v", c.name, got, c.want)
		}
	}
	if a, b := im.RGBAAt(4*180, 4*5), im.RGBAAt(4*180, 4*15); near(a, b) {
		t.Errorf("half of it is clipped away: %v and %v", a, b)
	}
}

// Whatever a server's packs and forms hold, a tick and a picture stay quick and
// nothing breaks.
func TestHostileInterfaces(t *testing.T) {
	many := func(n int, part string) string { return strings.TrimSuffix(strings.Repeat(part+",", n), ",") }
	long := strings.Repeat("§a§l長い ", 4000)
	data, _ := json.Marshal(map[string]any{"type": "form", "title": long, "content": long, "buttons": json.RawMessage("[" + many(3000, `{"text":"b","image":{"type":"path","data":"textures/ui/none"}}`) + "]")})
	for name, c := range map[string]struct {
		files map[string][]byte
		form  string
	}{
		"a long form":     {nil, string(data)},
		"many inputs":     {nil, `{"type":"custom_form","title":"t","content":[` + many(3000, `{"type":"toggle","text":"x"}`) + `]}`},
		"files of no use": {map[string][]byte{"ui/_ui_defs.json": []byte(`{"ui_defs": [3, "../../x", "ui/a.json"]}`), "ui/server_form.json": []byte(`{"long_form": []}`), "ui/hud_screen.json": []byte(`{"hud_screen`), "ui/a.json": []byte("\x00")}, `{"type":"form","title":"t","content":"","buttons":[]}`},
		"a screen that holds itself": {map[string][]byte{"ui/server_form.json": []byte(`{"long_form": {"controls": [{"again@server_form.long_form": {}}, {"more@server_form.long_form": {}}]}}`)},
			`{"type":"form","title":"t","content":"","buttons":[]}`},
		"huge pictures": {map[string][]byte{"ui/server_form.json": []byte(`{"long_form": {"controls": [` + many(300, `{"x": {"type": "image", "texture": "textures/ui/white", "size": ["100000%", "1e30px"], "offset": ["-1e9%", -5000]}}`) + `]}}`)},
			`{"type":"form","title":"t","content":"","buttons":[]}`},
		"a list for a word": {map[string][]byte{"ui/server_form.json": []byte(`{"long_form": {"controls": [{"x": {"type": "image", "texture": "textures/ui/white", "size": [10, 10], "tiled": ["x"]}}, {"y": {"type": "image", "texture": "textures/ui/white", "size": [10, 10], "tiled": {"x": true}}}]}}`)},
			`{"type":"form","title":"t","content":"","buttons":[]}`},
		"endless texts": {map[string][]byte{"ui/server_form.json": []byte(`{"long_form": {"controls": [` + many(400, `{"x": {"type": "label", "text": "#title_text", "font_scale_factor": 1e9, "size": [3, "default"], "line_padding": -1e9}}`) + `]}}`)}, string(data)},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := uiSession(t, smallUI(), c.files)
			_ = s.receive(&packet.ModalFormRequest{FormID: 1, FormData: []byte(c.form)})
			start := time.Now()
			stepTicksScreen(s, 1)
			s.shot(960, 540)
			if took := time.Since(start); took > 8*time.Second {
				t.Errorf("the first picture took %v", took)
			}
			start = time.Now()
			for range 5 {
				stepTicksScreen(s, 1)
				_, _ = s.clickAt(240, 135, false, false, nil)
				s.shot(960, 540)
			}
			if took := time.Since(start) / 5; took > 2*time.Second {
				t.Errorf("a picture takes %v", took)
			}
		})
	}
}

func TestShapesOfBlocksWithSlimTextures(t *testing.T) {
	files := gamePack()
	maps.Copy(files, map[string][]byte{
		"blocks.json":                   []byte(`{"lightning_rod":{"textures":"rod"},"purple_stained_glass_pane":{"textures":{"north":"glass","south":"glass","east":"rim","west":"glass","up":"glass","down":"glass"}}}`),
		"textures/terrain_texture.json": []byte(`{"texture_data":{"rod":{"textures":"textures/blocks/rod"},"glass":{"textures":"textures/blocks/glass"},"rim":{"textures":"textures/blocks/rim"}}}`),
		"textures/blocks/rod.png": pngBytes(drawn(16, 16, func(x, y int) color.NRGBA {
			if x < 4 && y < 4 || x < 2 {
				return opaque(0xff8000)
			}
			return color.NRGBA{}
		})),
		"textures/blocks/glass.png": pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return color.NRGBA{160, 0, 200, 102} })),
		"textures/blocks/rim.png":   pngBytes(drawn(16, 16, func(x, y int) color.NRGBA { return color.NRGBA{0, 255, 0, 255} })),
	})
	s := gameSession(t, files, func(d *minecraft.GameData) {
		d.Items = []protocol.ItemEntry{{Name: "minecraft:lightning_rod", RuntimeID: 400}, {Name: "minecraft:purple_stained_glass_pane", RuntimeID: 401}}
	})
	icon := func(id int32, name string) *image.NRGBA {
		im := s.blockIcon(blockItem(t, s, id, 1, name).Stack, 64)
		if im == nil {
			t.Fatal("no icon for", name)
		}
		return im
	}
	// The head of a rod is above its stem.
	rod := icon(400, "minecraft:lightning_rod")
	width := func(y int) int {
		n := 0
		for x := range 64 {
			n += boolInt(rod.NRGBAAt(x, y).A > 0)
		}
		return n
	}
	if head, stem := width(17), width(44); head <= stem || stem == 0 {
		t.Errorf("the rod is %d wide above and %d below", head, stem)
	}
	// A pane shows one layer of its glass, and the rim of its east side.
	pane, rim := icon(401, "minecraft:purple_stained_glass_pane"), 0
	if c := pane.NRGBAAt(28, 32); c.A < 92 || c.A > 112 || c.G > 20 {
		t.Error("the glass of the pane is", c)
	}
	for i := 0; i < len(pane.Pix); i += 4 {
		rim += boolInt(pane.Pix[i+1] > 100 && pane.Pix[i] < 20)
	}
	if rim < 40 {
		t.Error("the pane has no rim", rim)
	}
}
