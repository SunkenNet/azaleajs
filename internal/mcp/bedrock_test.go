package mcp

import (
	"encoding/json"
	"fmt"
	"os"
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
				case "chest":
					_ = c.WritePacket(&packet.ContainerOpen{WindowID: 3, ContainerType: protocol.ContainerTypeContainer, ContainerPosition: protocol.BlockPos{1, bedrocktest.Ground, 1}, ContainerEntityUniqueID: -1})
					_ = c.WritePacket(&packet.InventoryContent{WindowID: 3, Content: make([]protocol.ItemInstance, 27)})
				case "bye":
					_ = l.Disconnect(c, "see you")
				}
			case *packet.ModalFormResponse:
				_ = c.WritePacket(&packet.Text{TextType: packet.TextTypeSystem, Message: "form said " + string(optional(p.ResponseData))})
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
