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

func TestWindowsBossBarsWeatherAndDialogsBecomeEvents(t *testing.T) {
	var s snapshot
	frame := func(window, more string) []string {
		var out []string
		for _, e := range s.update(parse(t, `{"health":{"current":20},"game_seconds":1,"inventory":{"inventory":[{"identifier":"minecraft:stick","count":2,"lore":["a"],"custom_name":"Wand"}],"window":`+window+`}`+more+`}`), 1) {
			if e.name != "setPlayerInventory" && e.name != "setHealth" && e.name != "setTime" {
				out = append(out, e.name+" "+jsonv.Marshal(e.data))
			}
		}
		return out
	}
	expect := func(what string, got []string, want ...string) {
		t.Helper()
		if jsonv.Marshal(jsonv.From(got)) != jsonv.Marshal(jsonv.From(want)) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	expect("nothing is open", frame("null", ""))
	expect("a furnace opens", frame(`{"id":4,"type":"furnace","title":"Oven","slots":[null,{"identifier":"minecraft:coal","count":1},null],"data":{"1":90}}`, ""),
		`openScreen {"id":4,"type":"furnace","title":"Oven","titleJson":null}`, `containerSetData {"id":4,"property":0,"value":90}`)
	got, err := s.query("container", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":4,"type":"furnace","title":"Oven","titleJson":null,"slots":[{"slot":1,"count":1,"name":"coal"},{"slot":30,"count":2,"name":"stick","customName":"Wand","lore":["a"]}],"size":39,"inventoryStart":3}`
	if same := parse(t, want); !equal(got, same) {
		t.Errorf("container %s", jsonv.Marshal(got))
	}
	for slot, want := range map[int64]string{0: `{"container":"window","slot":0}`, 3: `{"container":"inventory","slot":9}`, 30: `{"container":"inventory","slot":0}`, 38: `{"container":"inventory","slot":8}`} {
		if at, err := s.slotAt(slot); err != nil || jsonv.Marshal(at) != want {
			t.Errorf("slot %d: %s %v", slot, jsonv.Marshal(at), err)
		}
	}
	if _, err := s.slotAt(39); err == nil {
		t.Error("slot 39 of 39 slots")
	}
	expect("the fuel burns", frame(`{"id":4,"type":"furnace","title":"Oven","slots":[null,null,null],"data":{"1":89}}`, ""),
		`containerSetContent {"id":4}`, `containerSetData {"id":4,"property":0,"value":89}`)
	expect("it closes", frame("null", ""), `containerClose {"id":4}`)
	for slot, want := range map[int64]string{1: `{"container":"crafting","slot":0}`, 6: `{"container":"armor","slot":1}`, 12: `{"container":"inventory","slot":12}`, 36: `{"container":"inventory","slot":0}`, 45: `{"container":"offhand","slot":0}`} {
		if at, err := s.slotAt(slot); err != nil || jsonv.Marshal(at) != want {
			t.Errorf("slot %d: %s %v", slot, jsonv.Marshal(at), err)
		}
	}
	expect("rain, a boss and a form", frame("null", `,"time":{"time":500,"rain":1,"thunder":0.75},"screens":["Gameplay","Form"],"hud":{"dialogs_opened":1,"boss_bars":[{"id":"7","title":"Boss","progress":0.5,"color":"red"}],
		"experience":{"level":3,"progress":0.25},"effects":[{"name":"speed","amplifier":1,"ticks":40}]}`),
		`bossEvent {"op":"add","id":"7","title":"Boss","progress":0.5,"color":"red"}`, `gameEvent {"event":"StartRaining","param":0}`, `gameEvent {"event":"ThunderLevelChange","param":0.75}`, `bedrockDialog {"screen":"Form","opened":1}`)
	if got := jsonv.Marshal(jsonv.Get(s.state, "experience")) + jsonv.Marshal(jsonv.Get(s.state, "effects")); got != `{"level":3,"points":0,"progress":0.25}[["speed",1,40]]` {
		t.Error(got)
	}
	expect("the sun and no boss", frame("null", `,"time":{"time":500,"rain":0,"thunder":0.75},"hud":{"dialogs_opened":1}`), `bossEvent {"op":"remove","id":"7"}`, `gameEvent {"event":"StopRaining","param":0}`)
}

func TestClicksBecomeMoves(t *testing.T) {
	var s snapshot
	s.update(parse(t, `{"inventory":{"inventory":[],"window":null}}`), 1)
	for args, want := range map[string]string{
		`{"slot":36,"button":0,"mode":0}`:   `{"cmd":"clickSlot","source":{"container":"inventory","slot":0},"kind":"left","shift":false}`,
		`{"slot":9,"button":1,"mode":1}`:    `{"cmd":"clickSlot","source":{"container":"inventory","slot":9},"kind":"right","shift":true}`,
		`{"slot":9,"button":3,"mode":2}`:    `{"cmd":"moveItem","source":{"container":"inventory","slot":9},"dest":{"container":"inventory","slot":3}}`,
		`{"slot":9,"button":40,"mode":2}`:   `{"cmd":"moveItem","source":{"container":"inventory","slot":9},"dest":{"container":"offhand","slot":0}}`,
		`{"slot":9,"button":0,"mode":4}`:    `{"cmd":"dropItem","source":{"container":"inventory","slot":9},"count":1}`,
		`{"slot":-999,"button":0,"mode":0}`: `{"cmd":"dropItem","source":{"container":"cursor","slot":0},"count":0}`,
	} {
		if got, err := s.click("containerClick", parse(t, args)); err != nil || jsonv.Marshal(got) != want {
			t.Errorf("%s: %s %v", args, jsonv.Marshal(got), err)
		}
	}
	if _, err := s.click("containerClick", parse(t, `{"slot":9,"mode":6}`)); err == nil || err.Error() != "click mode 6 is not supported on Bedrock" {
		t.Error(err)
	}
}
