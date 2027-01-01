package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azaleajs/internal/bedrock/bedrocktest"
	"azaleajs/internal/cli/common"
	"azaleajs/internal/js/jsonv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// featureServer shows a little of everything to whoever joins, and answers what the player does.
func featureServer(t *testing.T, received chan<- packet.Packet) string {
	return bedrocktest.Serve(t, func(l *minecraft.Listener, c *minecraft.Conn) {
		d := bedrocktest.Game()
		d.Items = []protocol.ItemEntry{{Name: "minecraft:stick", RuntimeID: 300}, {Name: "minecraft:filled_map", RuntimeID: 301}}
		if c.StartGame(d) != nil || bedrocktest.Field(c) != nil {
			return
		}
		stick := protocol.ItemInstance{StackNetworkID: 11, Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 300}, Count: 5}}
		chart := protocol.ItemInstance{StackNetworkID: 12, Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 301}, Count: 1, NBTData: map[string]any{"map_uuid": int64(9)}}}
		pixels := make([]protocol.ItemInstance, 36)
		pixels[0], pixels[1] = stick, chart
		size := protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(.9), protocol.EntityDataKeyHeight: float32(.9), protocol.EntityDataKeyName: "Piglet",
			protocol.EntityDataKeyFlags: int64(1<<protocol.EntityDataFlagAlwaysShowName | 1<<protocol.EntityDataFlagShowName)}
		for _, pk := range []packet.Packet{
			&packet.InventoryContent{WindowID: protocol.WindowIDInventory, Content: pixels},
			&packet.AddActor{EntityUniqueID: 70, EntityRuntimeID: 7, EntityType: "minecraft:pig", Position: mgl32.Vec3{.5, bedrocktest.Ground, 3}, EntityMetadata: size},
			&packet.SetTitle{ActionType: packet.TitleActionSetTitle, Text: "Hello", FadeInDuration: 1, RemainDuration: 400, FadeOutDuration: 1},
			&packet.BossEvent{BossEntityUniqueID: 70, EventType: packet.BossEventShow, BossBarTitle: "Boss", HealthPercentage: .5},
			&packet.PrimitiveShapes{Shapes: []protocol.PrimitiveShape{{NetworkID: 1, Type: protocol.Option(uint8(protocol.PrimitiveShapeText)), Location: protocol.Option(mgl32.Vec3{2, 50, 4}),
				ExtraShapeData: &protocol.TextShape{Text: "a shape", DepthTest: true}}}},
			&packet.PlaySound{SoundName: "test.ding", Position: mgl32.Vec3{0, 50, 0}, Volume: 1, Pitch: 1, LoopCount: -1},
			&packet.LabTable{},
		} {
			_ = c.WritePacket(pk)
		}
		_ = c.Flush()
		forms := uint32(1)
		for {
			pk, err := c.ReadPacket()
			if err != nil {
				return
			}
			switch p := pk.(type) {
			case *packet.PlayerAuthInput:
				continue
			case *packet.Text:
				switch p.Message {
				case "form":
					_ = c.WritePacket(&packet.ModalFormRequest{FormID: forms, FormData: []byte(`{"type":"custom_form","title":"Details","content":[{"type":"input","text":"Name"},{"type":"toggle","text":"Loud","default":false}]}`)})
					forms++
				case "screen":
					_ = c.WritePacket(dataScreen())
					_ = c.WritePacket(&packet.ClientBoundDataDrivenUIShowScreen{ScreenID: "minecraft:custom_form", FormID: 8, DataInstanceID: protocol.Option(uint32(8))})
				case "chest":
					_ = c.WritePacket(&packet.ContainerOpen{WindowID: 3, ContainerType: protocol.ContainerTypeContainer, ContainerPosition: protocol.BlockPos{1, bedrocktest.Ground, 1}, ContainerEntityUniqueID: -1})
					_ = c.WritePacket(&packet.InventoryContent{WindowID: 3, Content: make([]protocol.ItemInstance, 27)})
				case "bye":
					_ = l.Disconnect(c, "see you")
				}
			case *packet.ModalFormResponse:
				_ = c.WritePacket(&packet.Text{TextType: packet.TextTypeSystem, Message: "form said " + string(optional(p.ResponseData))})
			case *packet.ServerBoundDataStore:
				value := p.Update.Value.StringValue
				if p.Update.Value.ControlType == protocol.DataStoreControlDouble {
					value = fmt.Sprint(p.Update.Value.DoubleValue)
				}
				_ = c.WritePacket(&packet.Text{TextType: packet.TextTypeSystem, Message: strings.TrimPrefix(p.Update.VariableName, screenRoot) + " is " + value})
			case *packet.ItemStackRequest:
				_ = c.WritePacket(&packet.ItemStackResponse{Responses: []protocol.ItemStackResponse{{Status: protocol.ItemStackResponseStatusOK, RequestID: p.Requests[0].RequestID}}})
			case *packet.MapInfoRequest:
				_ = c.WritePacket(&packet.ClientBoundMapItemData{MapID: p.MapID, Decorations: protocol.Option([]protocol.MapDecoration{{Label: "here"}})})
			}
			_ = c.Flush()
			select {
			case received <- pk:
			default:
			}
		}
	})
}

const screenRoot = "minecraft.custom_form_data_8."

// dataScreen has a dropdown, a text and two buttons, of which one is disabled.
func dataScreen() packet.Packet {
	pk := &packet.ClientBoundDataStore{}
	set := func(name string, v protocol.DataStoreValue) {
		pk.Updates = append(pk.Updates, protocol.DataStoreChangeEntry{ChangeType: protocol.DataStoreChangeTypeChange, Change: protocol.DataStoreChange{VariableName: screenRoot + name, NewValue: v, UpdateCount: 1}})
	}
	text := func(name, v string) {
		set(name, protocol.DataStoreValue{ControlType: protocol.DataStoreControlString, StringValue: v})
	}
	number := func(name string, v float64) {
		set(name, protocol.DataStoreValue{ControlType: protocol.DataStoreControlDouble, DoubleValue: v})
	}
	on := func(names ...string) {
		for _, name := range names {
			set(name, protocol.DataStoreValue{ControlType: protocol.DataStoreControlBoolean, BoolValue: true})
		}
	}
	text("title", "Shop")
	number("layout.length", 4)
	on("layout[0].dropdown_visible", "layout[0].visible", "layout[0].items.__is_array")
	text("layout[0].label", "Colour")
	text("layout[0].items", `[{"value":0,"label":"Red"},{"value":5,"label":"Blue"}]`)
	number("layout[0].value", 0)
	on("layout[1].textfield_visible", "layout[1].visible")
	text("layout[1].label", "Name")
	text("layout[1].text", "")
	on("layout[2].button_visible", "layout[2].visible")
	text("layout[2].label", "Buy")
	number("layout[2].onClick", 0)
	on("layout[3].button_visible", "layout[3].visible", "layout[3].disabled")
	text("layout[3].label", "Sell")
	number("layout[3].onClick", 0)
	on("closeButton.button_visible", "closeButton.visible")
	text("closeButton.label", "Close")
	number("closeButton.onClick", 0)
	return pk
}

func optional[T any](v protocol.Optional[T]) T {
	x, _ := v.Value()
	return x
}

func TestBedrockToolsOverALocalConnection(t *testing.T) {
	received := make(chan packet.Packet, 1024)
	address := featureServer(t, received)
	folder := scriptsFolder(t, "bedrock")
	// Pictures and recordings go to the working folder.
	t.Chdir(t.TempDir())
	connect := common.DefaultConnectArgs()
	connect.Edition = common.EditionBedrock
	connect.Server = &address
	stdio := newServer(connect, folder, 1)
	defer stdio.close()
	call := func(name string, args string) any {
		t.Helper()
		answer := rpc(t, stdio, name, fmt.Sprintf(`{"player":"Tester"%s}`, args))
		if isErrorOf(answer) != false {
			t.Fatalf("%s: %s", name, jsonv.Marshal(answer))
		}
		var out any
		if text := textOf(answer); json.Unmarshal([]byte(text), &out) != nil {
			return text
		}
		return out
	}
	at := func(v any, path ...any) any {
		t.Helper()
		for _, p := range path {
			switch x := v.(type) {
			case map[string]any:
				v = x[p.(string)]
			case []any:
				if i := p.(int); i < len(x) {
					v = x[i]
				} else {
					return nil
				}
			default:
				return nil
			}
		}
		return v
	}
	expect := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	joined := call("mc_launch", "")
	expect("joined", at(joined, "joined"), true)
	met := call("mc_wait_for", `,"near":{"x":0.5,"y":48,"z":0.5},"seconds":5`)
	expect("stands on the field", at(met, "met"), true)
	expect("the block below", at(call("mc_block", `,"x":0,"y":47,"z":0`), "state"), "minecraft:stone")
	pig := call("mc_entities", "")
	expect("the pig", at(pig, 0, "kind"), "pig")
	expect("its name tag", at(pig, 0, "nameTag", "text"), "Piglet")
	expect("the title", at(call("mc_hud", ""), "title", "text"), "Hello")
	state := call("mc_bedrock_state", `,"topics":["packets","shapes","sounds","problems"]`)
	expect("an ignored packet", strings.Contains(fmt.Sprint(at(state, "packets", "ignored")), "LabTable"), true)
	expect("the shape", at(state, "shapes", 0, "text"), "a shape")
	expect("the sound", at(state, "sounds", "recent", 0, "name"), "test.ding")
	expect("what an unknown topic is told", strings.Contains(jsonv.Marshal(rpc(t, stdio, "mc_bedrock_state", `{"player":"Tester","topics":["nothing"]}`)), "expected one of actors"), true)
	expect("a layout without a copy of the game's pack", strings.Contains(jsonv.Marshal(rpc(t, stdio, "mc_ui", `{"player":"Tester"}`)), "only with a copy of the game's own resource pack"), true)
	expect("the registry", at(call("mc_bedrock_registry", `,"kind":"items","name":"minecraft:stick"`), "name"), "minecraft:stick")

	// A form: it is announced, shown, filled in and answered.
	call("mc_chat", `,"message":"form"`)
	met = call("mc_wait_for", `,"dialog":true,"seconds":5`)
	expect("a dialog opened", at(met, "by", "dialog", "title"), "Details")
	expect("its inputs", at(call("mc_dialog", ""), "inputs", 0, "label"), "Name")
	clicked := call("mc_dialog_click", `,"button":0,"values":{"Name":"Ada","Loud":true}`)
	expect("the answer", at(clicked, "did"), "submitted")
	expect("the server got it", at(clicked, "chat"), `[form said ["Ada",true]]`)
	expect("nothing is open", at(call("mc_dialog", ""), "open"), false)
	expect("closing nothing", at(call("mc_dialog_close", ""), "closed"), false)

	// A data driven screen: its inputs change the server's variables, and what is disabled is refused.
	call("mc_chat", `,"message":"screen"`)
	met = call("mc_wait_for", `,"dialog":true,"seconds":5`)
	expect("a screen opened", at(met, "by", "dialog", "title"), "Shop")
	shop := call("mc_dialog", "")
	expect("the choices", at(shop, "inputs", 0, "options"), "[Red Blue]")
	expect("the chosen one", at(shop, "inputs", 0, "selected"), "Red")
	expect("a text field is an input", at(shop, "inputs", 1, "type"), "input")
	expect("the disabled button", at(shop, "buttons", 1, "disabled"), true)
	clicked = call("mc_dialog_click", `,"button":"Buy","values":{"Name":"Ada","Colour":"Blue"}`)
	expect("the press", at(clicked, "did"), "pressed Buy")
	expect("the server's variables", at(clicked, "chat"), "[layout[0].value is 5 layout[1].text is Ada layout[2].onClick is 1]")
	expect("values alone", at(call("mc_dialog_click", `,"values":{"Colour":0}`), "dialog", "inputs", 0, "selected"), "Red")
	refused := rpc(t, stdio, "mc_dialog_click", `{"player":"Tester","button":"Sell"}`)
	expect("a disabled button", strings.Contains(textOf(refused), "is disabled, so a player cannot use it"), true)
	expect("closed by its button", at(call("mc_dialog_click", `,"button":"Close"`), "dialog", "open"), false)

	// A container, with Java's numbers for its slots.
	call("mc_chat", `,"message":"chest"`)
	met = call("mc_wait_for", `,"window":true,"seconds":5`)
	expect("a window opened", at(met, "by", "window", "size"), 27)
	window := call("mc_window", `,"inventory":true`)
	expect("the stick in the hotbar", at(window, "inventory", 0, "slot"), 54)
	after := call("mc_click_slot", `,"slot":54,"shift":true`)
	expect("the stick is in the chest", at(after, "window", "slots", 0, "kind"), "stick")
	moved := call("mc_move_item", `,"from":{"container":"window","slot":0},"to":{"container":"inventory","slot":4},"count":2`)
	expect("moved", at(moved, "moved"), 2)
	expect("the server agreed", at(moved, "server", "ok"), true)
	expect("closed", at(call("mc_close_window", ""), "closed"), true)

	// What the player does to the pig and the field.
	expect("attack", at(call("mc_use_entity", `,"id":7,"action":"attack"`), "done"), true)
	call("mc_look", `,"yaw":0,"pitch":15`)
	expect("under the crosshair", at(call("mc_mouse", `,"button":"right"`), "result"), "used pig")
	expect("use a block", at(call("mc_use_block", `,"x":1,"y":47,"z":1`), "block"), "stone")
	expect("the map asks", at(call("mc_map", `,"id":"9"`), "known"), true)
	if shot := rpc(t, stdio, "mc_screenshot", `{"player":"Tester","width":320,"height":180}`); jsonv.Get(jsonv.At(jsonv.Path(shot, "result", "content"), 1), "mimeType") != "image/png" {
		t.Error("no picture", jsonv.Marshal(shot)[:200])
	}
	expect("the state", at(call("mc_state", ""), "screens", 0), "Gameplay")
	kinds := map[string]bool{}
	for len(received) > 0 {
		kinds[fmt.Sprintf("%T", <-received)] = true
	}
	for _, name := range []string{"ModalFormResponse", "ItemStackRequest", "ContainerClose", "InventoryTransaction", "Animate", "MapInfoRequest"} {
		if !kinds["*packet."+name] {
			t.Errorf("the server got no %s: %v", name, kinds)
		}
	}
	expect("left", at(call("mc_close", "")), "Tester left the server")
}

// With a copy of the game's pack the screens are laid out from its UI files, and
// the mouse works on them.
func TestTheMouseOnABedrockScreen(t *testing.T) {
	address := featureServer(t, make(chan packet.Packet, 1024))
	folder := scriptsFolder(t, "bedrock-ui")
	pack := t.TempDir()
	for name, data := range map[string]string{
		"blocks.json": `{}`, "ui/_ui_defs.json": `{"ui_defs": ["ui/hud_screen.json", "ui/server_form.json"]}`,
		"ui/hud_screen.json": `{"namespace": "hud", "hud_screen": {"type": "screen", "controls": [{"title": {"type": "label", "text": "#hud_title_text_string", "bindings": [{"binding_name": "#hud_title_text_string"}]}}]}}`,
		"ui/server_form.json": `{"namespace": "server_form",
			"third_party_server_screen": {"type": "screen", "controls": [{"forms": {"type": "panel", "factory": {"name": "server_form_factory", "control_ids": {"custom_form": "server_form.custom_form"}}}}]},
			"custom_form": {"type": "stack_panel", "orientation": "vertical", "size": [200, "100%c"], "controls": [
				{"inputs": {"type": "stack_panel", "orientation": "vertical", "size": ["100%", "100%c"], "collection_name": "custom_form", "factory": {"name": "inputs", "control_ids": {"toggle": "@server_form.switch", "input": "@server_form.field"}},
					"bindings": [{"binding_name": "#custom_form_length", "binding_name_override": "#collection_length"}]}},
				{"submit": {"type": "button", "size": ["100%", 20], "button_mappings": [{"from_button_id": "button.menu_select", "to_button_id": "button.submit_custom_form", "mapping_type": "pressed"}]}}]},
			"switch": {"type": "toggle", "size": ["100%", 20], "toggle_name": "x"},
			"field": {"type": "edit_box", "size": ["100%", 20], "controls": [{"typed": {"type": "label", "text": "#custom_input_text", "bindings": [{"binding_name": "#custom_input_text", "binding_type": "collection", "binding_collection_name": "custom_form"}]}}]}}`,
	} {
		file := filepath.Join(pack, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(data), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir())
	connect := common.DefaultConnectArgs()
	connect.Edition = common.EditionBedrock
	connect.Server, connect.BedrockAssets = &address, &pack
	stdio := newServer(connect, folder, 1)
	defer stdio.close()
	call := func(name, args string) jsonv.Value {
		t.Helper()
		answer := rpc(t, stdio, name, fmt.Sprintf(`{"player":"Tester"%s}`, args))
		if isErrorOf(answer) != false {
			t.Fatalf("%s: %s", name, jsonv.Marshal(answer))
		}
		if text := textOf(answer); strings.HasPrefix(text, "{") {
			return mustParse(t, text)
		}
		return nil
	}
	at := func(v jsonv.Value, path ...string) string { return jsonv.Marshal(jsonv.Path(v, path...)) }
	part := func(layout jsonv.Value, name string) jsonv.Value {
		t.Helper()
		list, _ := jsonv.AsArray(jsonv.Get(layout, "parts"))
		for _, p := range list {
			if at(p, "name") == `"`+name+`"` {
				return p
			}
		}
		t.Fatalf("no %s in %s", name, jsonv.Marshal(layout))
		return nil
	}
	call("mc_launch", "")
	call("mc_wait_for", `,"near":{"x":0.5,"y":48,"z":0.5},"seconds":5`)
	if hud := call("mc_ui", ""); at(hud, "screen") != `"hud.hud_screen"` || at(part(hud, "title"), "text") != `"Hello"` {
		t.Error("the HUD", jsonv.Marshal(hud))
	}
	call("mc_chat", `,"message":"form"`)
	call("mc_wait_for", `,"dialog":true,"seconds":5`)
	click := func(name, more string) jsonv.Value {
		t.Helper()
		p := part(call("mc_ui", ""), name)
		x, _ := jsonv.AsF64(jsonv.Get(p, "x"))
		y, _ := jsonv.AsF64(jsonv.Get(p, "y"))
		return call("mc_ui", fmt.Sprintf(`,"action":"click","x":%g,"y":%g%s`, x+5, y+5, more))
	}
	// Parts that a factory made have the names of their definitions.
	click("field", `,"text":"Ada"`)
	click("switch", "")
	if typed := part(call("mc_ui", `,"name":"label"`), "typed"); at(typed, "text") != `"Ada"` {
		t.Error("the field", jsonv.Marshal(typed))
	}
	if sent := click("submit", ""); at(sent, "chat") != `["form said [\"Ada\",true]"]` || at(sent, "dialog") != "null" {
		t.Error("the form", jsonv.Marshal(sent))
	}
	if state := call("mc_bedrock_state", `,"topics":["asserts"]`); at(state, "asserts") != "[]" {
		t.Error("asserts", jsonv.Marshal(state))
	}
}

func TestBedrockFeatureReport(t *testing.T) {
	address := featureServer(t, make(chan packet.Packet, 1))
	folder := scriptsFolder(t, "bedrock-features")
	t.Chdir(t.TempDir())
	t.Setenv("FEATURES_SECONDS", "2")
	t.Setenv("FEATURES_EXPECT", "PlaySound,CameraInstruction")
	connect := common.DefaultConnectArgs()
	connect.Edition = common.EditionBedrock
	connect.Server = &address
	stdio := newServer(connect, folder, 1)
	defer stdio.close()
	rpc(t, stdio, "script_copy", `{"from":"azaleajs:examples/bedrock-features","to":"features.js"}`)
	answer := rpc(t, stdio, "bots_play", `{"bots":"features.js","edition":"bedrock","seconds":30}`)
	result := mustParse(t, textOf(answer))
	path, _ := jsonv.AsString(jsonv.Get(result, "report"))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err, jsonv.Marshal(answer))
	}
	report := mustParse(t, string(data))
	features := jsonv.Get(report, "features")
	for _, c := range []struct {
		path []string
		want string
	}{{[]string{"screen", "titles"}, `["Hello"]`}, {[]string{"screen", "boss_bars"}, `["Boss"]`}, {[]string{"shapes"}, `["text: a shape"]`}, {[]string{"entities", "total"}, `1`},
		{[]string{"entities", "name_tags"}, `["Piglet"]`}, {[]string{"packets", "errors"}, `[]`}, {[]string{"sounds", "heard"}, `{"test.ding":1}`}} {
		if got := jsonv.Marshal(jsonv.Path(features, c.path...)); got != c.want {
			t.Errorf("%v is %s, want %s", c.path, got, c.want)
		}
	}
	problems := jsonv.Marshal(jsonv.Get(report, "problems"))
	if !strings.Contains(problems, "CameraInstruction never came") || strings.Contains(problems, "PlaySound") {
		t.Error(problems)
	}
}
