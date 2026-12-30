package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/chat"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func joinedCtl(t *testing.T, e *Engine, name string, x, z int32) (*SimulatedBot, chanSink, *BotCtl) {
	t.Helper()
	bot, sink := joinSim(t, e, name, x, z)
	ctl := sink.started(t)
	return bot, sink, ctl
}

func keysOf(t *testing.T, value jsonv.Value) []string {
	t.Helper()
	object, ok := jsonv.AsObject(value)
	if !ok {
		t.Fatalf("not an object: %s", jsonv.Marshal(value))
	}
	return object.Keys()
}

func TestStateOpHasTheRustKeysInOrder(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	_, _, ctl := joinedCtl(t, e, "sim_state", 0, 0)
	if !waitUntil(5*time.Second, func() bool {
		y, _ := jsonv.AsF64(jsonv.Get(jsonv.Get(call(t, ctl, "state", nil), "position"), "y"))
		return y == 64
	}) {
		t.Fatalf("the bot does not stand on the floor: %s", callJSON(t, ctl, "state", "null"))
	}
	state := call(t, ctl, "state", nil)
	want := "position velocity yRot xRot onGround isInWater isInLava horizontalCollision health food saturation oxygen " +
		"experience height width eyeHeight entityId dimension heldSlot dead gameMode onFire fallDistance"
	if got := strings.Join(keysOf(t, state), " "); got != want {
		t.Fatalf("keys\n got %s\nwant %s", got, want)
	}
	if got := jsonv.Marshal(jsonv.Get(state, "position")); got != `{"x":0.5,"y":64.0,"z":0.5}` {
		t.Fatalf("position %s", got)
	}
	if got := jsonv.Marshal(jsonv.Get(state, "dimension")); got != `"minecraft:overworld"` {
		t.Fatalf("dimension %s", got)
	}
	if onGround, _ := jsonv.AsBool(jsonv.Get(state, "onGround")); !onGround {
		t.Fatal("on the stone floor")
	}
}

func emptyInventory() []item.ItemStack {
	return make([]item.ItemStack, 46)
}

func TestInventoryOpGivesTheExactJSON(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _, ctl := joinedCtl(t, e, "sim_inventory", 0, 0)
	items := emptyInventory()
	items[9] = item.NewItemStack(registry.ItemKindBread, 5)
	items[36] = item.NewItemStack(registry.ItemKindDiamond, 3)
	if err := bot.Receive(&game.ClientboundContainerSetContent{ContainerID: 0, StateID: 1, Items: items}); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(5*time.Second, func() bool {
		slots, _ := jsonv.AsArray(jsonv.Get(call(t, ctl, "inventory", nil), "slots"))
		return len(slots) == 2
	}) {
		t.Fatalf("the inventory never fills: %s", callJSON(t, ctl, "inventory", "null"))
	}
	bread := fmt.Sprintf(`{"slot":9,"name":"bread","type":%d,"count":5,"displayName":"Bread","customName":null,"lore":[],"food":5,"damage":null,"maxDamage":null}`, uint32(registry.ItemKindBread))
	diamond := fmt.Sprintf(`{"slot":36,"name":"diamond","type":%d,"count":3,"displayName":"Diamond","customName":null,"lore":[],"food":null,"damage":null,"maxDamage":null}`, uint32(registry.ItemKindDiamond))
	want := `{"slots":[` + bread + `,` + diamond + `],"size":46,"heldSlot":0,"held":` + diamond +
		`,"cursor":null,"inventoryStart":9,"inventoryEnd":45,"hotbarStart":36}`
	if got := callJSON(t, ctl, "inventory", "null"); got != want {
		t.Fatalf("inventory\n got %s\nwant %s", got, want)
	}

	bot.TakeSent()
	callJSON(t, ctl, "setSelectedHotbarSlot", `{"slot":2}`)
	if _, ok := bot.WaitSent(5*time.Second, func(p game.ServerboundPacket) bool {
		carried, ok := p.(*game.ServerboundSetCarriedItem)
		return ok && carried.Slot == 2
	}); !ok {
		t.Fatal("no SetCarriedItem for slot 2")
	}
	inventory := call(t, ctl, "inventory", nil)
	if got := jsonv.Marshal(jsonv.Get(inventory, "heldSlot")) + " " + jsonv.Marshal(jsonv.Get(inventory, "held")); got != "2 null" {
		t.Fatalf("held after selecting slot 2: %s", got)
	}
	callJSON(t, ctl, "setSelectedHotbarSlot", `{"slot":9}`)
	if got := jsonv.Marshal(jsonv.Get(call(t, ctl, "inventory", nil), "heldSlot")); got != "8" {
		t.Fatalf("slot 9 clamps to the last hotbar slot: %s", got)
	}
	if got := callJSON(t, ctl, "container", "null"); got != "null" {
		t.Fatalf("no container is open: %s", got)
	}
}

const zombieID = 77

func TestEntityOpsSeeAnAddedZombie(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _, ctl := joinedCtl(t, e, "sim_entities", 0, 0)
	zombie := simtest.MakeBasicAddEntity(registry.EntityKindZombie, zombieID, core.Vec3{X: 3.5, Y: 64, Z: 4.5})
	zombie.UUID = simtest.UUID(zombieID)
	if err := bot.Receive(zombie); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(5*time.Second, func() bool { return call(t, ctl, "entity", parse(t, `{"id":77}`)) != nil }) {
		t.Fatal("the entity op never sees the zombie")
	}
	got := call(t, ctl, "entity", parse(t, `{"id":77}`))
	want := "id uuid kind category username customName position velocity onGround yRot xRot height width health item dead isBot distance"
	if keys := strings.Join(keysOf(t, got), " "); keys != want {
		t.Fatalf("entity keys\n got %s\nwant %s", keys, want)
	}
	for key, value := range map[string]string{
		"id":       "77",
		"uuid":     `"` + simtest.UUID(zombieID).String() + `"`,
		"kind":     `"zombie"`,
		"category": `"hostile"`,
		"position": `{"x":3.5,"y":64.0,"z":4.5}`,
		"isBot":    "false",
		"distance": "5.0",
	} {
		if field := jsonv.Marshal(jsonv.Get(got, key)); field != value {
			t.Errorf("%s: got %s, want %s", key, field, value)
		}
	}

	list, _ := jsonv.AsArray(call(t, ctl, "entities", nil))
	found := false
	for _, entry := range list {
		if id, _ := jsonv.AsU64(jsonv.Get(entry, "id")); id == zombieID {
			found = true
		}
	}
	if !found {
		t.Fatalf("entities has no zombie: %s", callJSON(t, ctl, "entities", "null"))
	}
	near, _ := jsonv.AsArray(call(t, ctl, "entities", parse(t, `{"maxDistance":2}`)))
	for _, entry := range near {
		if id, _ := jsonv.AsU64(jsonv.Get(entry, "id")); id == zombieID {
			t.Fatal("the zombie is 5 blocks away, out of range 2")
		}
	}

	world := call(t, ctl, "worldEntities", nil)
	if keys := strings.Join(keysOf(t, world), " "); keys != "tick world entities" {
		t.Fatalf("worldEntities keys %s", keys)
	}
	if got := jsonv.Marshal(jsonv.Get(world, "world")); got != `"minecraft:overworld"` {
		t.Fatalf("world %s", got)
	}
	if !strings.Contains(jsonv.Marshal(jsonv.Get(world, "entities")), `"kind":"zombie"`) {
		t.Fatal("worldEntities lists the zombie")
	}

	if err := bot.Receive(&game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{zombieID}}); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(5*time.Second, func() bool { return call(t, ctl, "entity", parse(t, `{"id":77}`)) == nil }) {
		t.Fatal("the removed zombie is gone")
	}
	if _, err := Call(ctl, "entity", parse(t, `{}`)); err == nil || err.Error() != "entity needs an id" {
		t.Fatalf("entity without an id: %v", err)
	}
}

const stoneJSON = `{"name":"stone","stateId":1,"position":{"x":2,"y":63,"z":-3},"properties":{},"boundingBox":"block",` +
	`"fullCube":true,"hardness":1.5,"diggable":true,"needsTool":true,"liquid":false,"air":false}`

func TestBlockOpsReadTheSimulatedWorld(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _, ctl := joinedCtl(t, e, "sim_blocks", 0, 0)

	if got := callJSON(t, ctl, "blockAt", `{"x":2,"y":63,"z":-3}`); got != stoneJSON {
		t.Fatalf("blockAt\n got %s\nwant %s", got, stoneJSON)
	}
	air := callJSON(t, ctl, "blockAt", `{"x":2,"y":64,"z":-3}`)
	if !strings.HasPrefix(air, `{"name":"air","stateId":0,`) || !strings.HasSuffix(air, `"air":true}`) {
		t.Fatalf("air: %s", air)
	}
	if got := callJSON(t, ctl, "blockAt", `{"x":2000,"y":63,"z":0}`); got != "null" {
		t.Fatalf("an unloaded block is null: %s", got)
	}
	if got := callJSON(t, ctl, "blocksAt", `{"positions":[{"x":2,"y":63,"z":-3},{"x":2000,"y":63,"z":0}]}`); got != "["+stoneJSON+",null]" {
		t.Fatalf("blocksAt %s", got)
	}
	if got := callJSON(t, ctl, "stateIds", `{"x0":0,"y0":62,"z0":0,"x1":1,"y1":64,"z1":0}`); got != "[0,0,1,1,0,0]" {
		t.Fatalf("stateIds %s", got)
	}
	if _, err := Call(ctl, "stateIds", parse(t, `{"x0":0,"y0":0,"z0":0,"x1":100,"y1":100,"z1":100}`)); err == nil ||
		err.Error() != "stateIds box is too large (1030301 blocks)" {
		t.Fatalf("stateIds too large: %v", err)
	}
	if got := callJSON(t, ctl, "world", "null"); got != `{"minY":-64,"height":384}` {
		t.Fatalf("world %s", got)
	}
	if got := callJSON(t, ctl, "stateInfo", `{"id":1}`); !strings.HasPrefix(got, `{"name":"stone","stateId":1,"position":{"x":0,"y":0,"z":0}`) {
		t.Fatalf("stateInfo %s", got)
	}

	found, _ := jsonv.AsArray(call(t, ctl, "findBlocks", parse(t, `{"names":["stone"],"maxDistance":4,"count":3}`)))
	if len(found) != 3 {
		t.Fatalf("findBlocks finds 3 stone blocks: %d", len(found))
	}
	for _, position := range found {
		if y, _ := jsonv.AsF64(jsonv.Get(position, "y")); y != 63 {
			t.Fatalf("the stone is the floor at y=63: %s", jsonv.Marshal(position))
		}
	}
	if found, _ := jsonv.AsArray(call(t, ctl, "findBlocks", parse(t, `{"names":["diamond_ore"],"maxDistance":8}`))); len(found) != 0 {
		t.Fatal("there is no diamond ore")
	}

	hit := callJSON(t, ctl, "raycast", `{"x":0.5,"y":66,"z":0.5,"tx":0.5,"ty":60,"tz":0.5}`)
	if !strings.HasPrefix(hit, `{"name":"stone","stateId":1,"position":{"x":0,"y":63,"z":0}`) ||
		!strings.HasSuffix(hit, `"face":"up","intersect":{"x":0.5,"y":64.0,"z":0.5}}`) {
		t.Fatalf("raycast %s", hit)
	}
	if got := callJSON(t, ctl, "raycast", `{"x":0.5,"y":66,"z":0.5,"tx":0.5,"ty":70,"tz":0.5}`); got != "null" {
		t.Fatalf("a ray up hits nothing: %s", got)
	}
	if got := callJSON(t, ctl, "lineOfSight", `{"x":0.5,"y":65,"z":0.5,"targets":[{"x":4.5,"y":65,"z":0.5},{"x":0.5,"y":60,"z":0.5}]}`); got != "[true,false]" {
		t.Fatalf("lineOfSight %s", got)
	}
	if got := callJSON(t, ctl, "lineOfSight", `{"pairs":[[0.5,65,0.5,4.5,65,0.5],[0.5,65,0.5,0.5,60,0.5]]}`); got != "[true,false]" {
		t.Fatalf("lineOfSight of pairs %s", got)
	}
	for id, y := range map[core.MinecraftEntityID]float64{501: 64, 502: 58} {
		if err := bot.Receive(&game.ClientboundAddEntity{EntityID: id, UUID: simuUUID(uint64(id)), EntityType: registry.EntityKindCow,
			Position: core.Vec3{X: 4.5, Y: y, Z: 0.5}}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "two cows", 5*time.Second, func() bool {
		_, one := bot.Client.EntityByMinecraftID(501)
		_, two := bot.Client.EntityByMinecraftID(502)
		return one && two
	})
	if got := callJSON(t, ctl, "lineOfSight", `{"x":0.5,"y":65,"z":0.5,"ids":[501,502,503]}`); got != `"100"` {
		t.Fatalf("a cow on the ground is in sight, one under it is not, and one that is not there neither: %s", got)
	}
	if _, err := Call(ctl, "lineOfSight", parse(t, `{"pairs":[[0.5,65,0.5]]}`)); err == nil || err.Error() != "missing number `pairs`" {
		t.Fatalf("lineOfSight of half a pair: %v", err)
	}

	columns, _ := jsonv.AsArray(call(t, ctl, "loadedColumns", nil))
	if len(columns) != 9 {
		t.Fatalf("the 3x3 columns are loaded: %d", len(columns))
	}
	if !strings.Contains(callJSON(t, ctl, "loadedColumns", "null"), `{"x":-1,"z":-1}`) {
		t.Fatal("loadedColumns lists (-1, -1)")
	}
}

func TestGotoWalksToABlockGoalInTheSimulatedWorld(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	_, _, ctl := joinedCtl(t, e, "sim_goto", 0, 0)
	if !waitUntil(5*time.Second, func() bool {
		onGround, _ := jsonv.AsBool(jsonv.Get(call(t, ctl, "state", nil), "onGround"))
		return onGround
	}) {
		t.Fatal("never on the ground")
	}
	result, err := Call(ctl, "goto", parse(t, `{"goal":{"type":"block","x":5,"y":64,"z":3}}`))
	if err != nil {
		t.Fatal(err)
	}
	value, err := settle(t, result, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if reached, _ := jsonv.AsBool(jsonv.Get(value, "reached")); !reached {
		t.Fatalf("goto %s", jsonv.Marshal(value))
	}
	x, _ := jsonv.AsF64(jsonv.Get(jsonv.Get(value, "position"), "x"))
	z, _ := jsonv.AsF64(jsonv.Get(jsonv.Get(value, "position"), "z"))
	if int(x) != 5 || int(z) != 3 {
		t.Fatalf("stands on the goal block: %s", jsonv.Marshal(value))
	}
	if got := ctl.Stats.GoalsReached.Load(); got != 1 {
		t.Fatalf("goalsReached %d", got)
	}
	if got := callJSON(t, ctl, "pathState", "null"); got != `{"calculating":false,"hasGoal":false,"partial":false,"path":[]}` {
		t.Fatalf("pathState after the goal %s", got)
	}

	if got := callJSON(t, ctl, "startGoto", `{"goal":{"type":"xz","x":-4,"z":-2}}`); got != "null" {
		t.Fatalf("startGoto %s", got)
	}
	if !waitUntil(20*time.Second, func() bool {
		position := jsonv.Get(call(t, ctl, "state", nil), "position")
		x, _ := jsonv.AsF64(jsonv.Get(position, "x"))
		z, _ := jsonv.AsF64(jsonv.Get(position, "z"))
		return int(x) == -3 && int(z) == -1
	}) {
		t.Fatalf("startGoto walks to the xz goal: %s", callJSON(t, ctl, "state", "null"))
	}
	callJSON(t, ctl, "stopPathfinding", `{"force":true}`)

	if _, err := Call(ctl, "goto", parse(t, `{}`)); err == nil || err.Error() != "goal" {
		t.Fatalf("goto without a goal: %v", err)
	}
}

func TestChatOpsSendChatAndCommands(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, sink, ctl := joinedCtl(t, e, "sim_chat", 0, 0)
	bot.TakeSent()

	callJSON(t, ctl, "chat", `{"text":"hello there"}`)
	if _, ok := bot.WaitSent(5*time.Second, func(p game.ServerboundPacket) bool {
		message, ok := p.(*game.ServerboundChat)
		return ok && message.Message == "hello there"
	}); !ok {
		t.Fatal("no ServerboundChat")
	}
	callJSON(t, ctl, "chat", `{"text":"/give @s stone"}`)
	if _, ok := bot.WaitSent(5*time.Second, func(p game.ServerboundPacket) bool {
		command, ok := p.(*game.ServerboundChatCommand)
		return ok && command.Command == "give @s stone"
	}); !ok {
		t.Fatal("no ServerboundChatCommand")
	}
	if chats, commands := ctl.Stats.Chats.Load(), ctl.Stats.Commands.Load(); chats != 1 || commands != 1 {
		t.Fatalf("chats %d, commands %d", chats, commands)
	}
	if _, err := Call(ctl, "chat", parse(t, `{}`)); err == nil {
		t.Fatal("chat needs text")
	}

	if err := bot.Receive(&game.ClientboundSystemChat{Content: chat.Text("the server says hi")}); err != nil {
		t.Fatal(err)
	}
	event, ok := sink.eventNamed("chat", 5*time.Second)
	if !ok {
		t.Fatal("no chat event")
	}
	want := `{"message":"the server says hi","json":"the server says hi","kind":"system","overlay":false,` +
		`"sender":null,"content":"the server says hi","whisper":false}`
	if got := jsonv.Marshal(event.Data); got != want {
		t.Fatalf("chat event\n got %s\nwant %s", got, want)
	}
}

func TestUnknownOpsAreRefusedWithRustsText(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	_, _, ctl := joinedCtl(t, e, "sim_unknown", 0, 0)
	if _, err := Call(ctl, "fly", nil); err == nil || err.Error() != "unknown op `fly`" {
		t.Fatalf("unknown op: %v", err)
	}
	if got := callJSON(t, ctl, "ticks", "null"); got == "0" {
		time.Sleep(200 * time.Millisecond)
		if callJSON(t, ctl, "ticks", "null") == "0" {
			t.Fatal("the bot ticks")
		}
	}
}
