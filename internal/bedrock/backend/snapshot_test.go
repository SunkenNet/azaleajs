package backend

import (
	"testing"

	"azaleajs/internal/js/jsonv"
)

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	value, err := jsonv.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestWaitForTheLoadingOverlayBeforeScreenshots(t *testing.T) {
	frame := parse(t, `{"in_world":true,"feet":[0,64,0],"chunks":{"loaded_columns":1},
		"screens":["Gameplay","Hud","Loading"]}`).(*jsonv.Object)
	if ready(frame) {
		t.Fatal("ready under the loading overlay")
	}
	frame.Set("screens", []jsonv.Value{"Gameplay", "Hud"})
	if !ready(frame) {
		t.Fatal("not ready in gameplay")
	}
	jsonv.Get(frame, "chunks").(*jsonv.Object).Set("loaded_columns", jsonv.Int(0))
	if ready(frame) {
		t.Fatal("ready without chunks")
	}
}

func TestChatIsDispatchedOnceAndPlayerAndItemNamesMatchScripts(t *testing.T) {
	var s snapshot
	text := `{"messages":[{"source":"Alex\u00a7r","message":"come","kind":"Chat","sequence":2}],
		"inventory":{"inventory":[{"identifier":"minecraft:stone","count":3}]},
		"actors":[{"runtime_id":23,"type":"minecraft:player","name":"Alex","position":[1,2,3]}]}`
	events := s.update(parse(t, text), 7)
	var chat jsonv.Value
	for _, e := range events {
		if e.name == "chat" {
			chat = e.data
		}
	}
	if jsonv.Get(chat, "sender") != "Alex" {
		t.Fatalf("sender %v", jsonv.Marshal(chat))
	}
	if username := jsonv.Get(jsonv.At(jsonv.Get(s.world, "entities"), 0), "username"); username != jsonv.Get(chat, "sender") {
		t.Fatalf("username %v", username)
	}
	inventory, err := s.query("inventory", nil)
	if err != nil {
		t.Fatal(err)
	}
	if slot := jsonv.Get(jsonv.At(jsonv.Get(inventory, "slots"), 0), "slot"); jsonv.Marshal(slot) != "36" {
		t.Fatalf("slot %v", jsonv.Marshal(slot))
	}
	for _, e := range s.update(parse(t, text), 7) {
		if e.name == "chat" {
			t.Fatal("chat dispatched twice")
		}
	}
}

func TestStateAndEntitiesAsTheRustBridgeWritesThem(t *testing.T) {
	var s snapshot
	frame := parse(t, `{"in_world":true,"feet":[0.5,64,-2.25],"eye":[0.5,65.62,-2.25],"player_id":1,
		"dimension":1,"rotation":{"yaw":90,"pitch":-12.5},"player_motion":{"velocity":[0,-0.0784,0],"on_ground":true},
		"food":20,"health":{"current":20},"game_mode":"survival","held_slot":0,"game_seconds":1.5,"frame_count":30,
		"actors":[{"runtime_id":5,"type":"minecraft:zombie","name":"","position":[1,2,3],"velocity":[0,0,0],
		"yaw":0,"pitch":0,"width":1,"variant":0}]}`)
	events := s.update(frame, 3)
	var names []string
	for _, e := range events {
		names = append(names, e.name+" "+jsonv.Marshal(e.data))
	}
	want := []string{`setHealth {"health":20,"food":20}`, `setTime {"gameTime":20}`}
	if jsonv.Marshal(jsonv.From(names)) != jsonv.Marshal(jsonv.From(want)) {
		t.Fatalf("events %v", names)
	}
	state := `{"position":{"x":0.5,"y":64,"z":-2.25},"velocity":{"x":0,"y":-0.0784,"z":0},"yRot":90,"xRot":-12.5,` +
		`"eyeHeight":1.6200000000000045,"entityId":1,"onGround":true,"health":20,"food":20,` +
		`"dimension":"minecraft:the_nether","gameMode":"survival","dead":false,"heldSlot":0}`
	if got := jsonv.Marshal(s.state); got != state {
		t.Fatalf("state\n%s\n%s", got, state)
	}
	world := `{"world":"bedrock:3","tick":30,"entities":[{"id":5,"kind":"zombie","category":"hostile",` +
		`"position":{"x":1,"y":2,"z":3},"username":null,"customName":null,"health":null,` +
		`"velocity":{"x":0,"y":0,"z":0},"yRot":0,"xRot":0,"width":1.0,"height":1.8,"variant":0,` +
		`"properties":null,"model":null}]}`
	if got := jsonv.Marshal(s.world); got != world {
		t.Fatalf("world\n%s\n%s", got, world)
	}
	frame = jsonv.Clone(frame)
	frame.(*jsonv.Object).Set("health", parse(t, `{"current":0}`))
	events = s.update(frame, 3)
	if len(events) != 2 || events[0].name != "death" || events[1].name != "setHealth" {
		t.Fatalf("events %v", events)
	}
	look, err := s.lookAt(parse(t, `{"x":1.5,"y":65.62,"z":-2.25}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonv.Marshal(look); got != `{"cmd":"input","look":{"yaw":-90.0,"pitch":-0.0}}` {
		t.Fatalf("look %s", got)
	}
	if _, err := s.query("dig", nil); err == nil || err.Error() != "Bedrock does not support op 'dig'" {
		t.Fatalf("unsupported op: %v", err)
	}
}

func TestEntityCategories(t *testing.T) {
	for name, category := range map[string]string{"minecraft:player": "player", "zombie": "hostile",
		"minecraft:cow": "animal", "squid": "water_creature", "bat": "ambient", "villager": "passive",
		"oak_boat": "object", "hopper_minecart": "object", "minecraft:labtest:lantern": "mob"} {
		if got := entityCategory(name); got != category {
			t.Errorf("%s: %s, want %s", name, got, category)
		}
	}
}
