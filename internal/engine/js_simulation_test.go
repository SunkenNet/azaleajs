package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

type simuWorld struct {
	engine *Engine
	host   *js.Host
	bot    *SimulatedBot
}

const simuSetup = `
	const { Client } = await import('azaleajs:client');
	globalThis.events = [];
	const client = Client.join({ username: 'sim_bot', simulated: true });
	globalThis.client = client;
	const names = ['init', 'login', 'spawn', 'chat', 'setHealth', 'death', 'disconnect', 'ended', 'error',
	  'addEntity', 'removeEntities', 'damageEvent', 'addPlayer', 'removePlayer', 'blockUpdate', 'openScreen',
	  'containerOpen', 'containerClose', 'setTime', 'commands'];
	for (const name of names) {
	  client.on(name, (value) => {
	    let shown = value ?? null;
	    if (value && value.state && value.position) shown = { kind: value.state?.kind, position: { x: value.position.x, y: value.position.y, z: value.position.z } };
	    else if (value && value.kind !== undefined && value.position) shown = { kind: value.kind, id: value.id, category: value.category };
	    else if (value && typeof value === 'object') shown = JSON.parse(JSON.stringify(value, (key, v) => (v instanceof Map || v instanceof Set ? undefined : v)));
	    events.push([name, shown]);
	  });
	}
	let ticks = 0;
	client.on('tick', () => { ticks++; globalThis.ticks = ticks; });
	return client._id;`

func simuUUID(n uint64) core.UUID {
	var id core.UUID
	for index := range 8 {
		id[15-index] = byte(n >> (8 * index))
	}
	return id
}

// simuCanon is a value as plain JSON with sorted keys, so values compare as serde_json's do regardless of key order
// or how a number was written.
func simuCanon(value jsonv.Value) string {
	var plain func(jsonv.Value) any
	plain = func(value jsonv.Value) any {
		switch typed := value.(type) {
		case jsonv.Number:
			return typed.Float64()
		case *jsonv.Object:
			out := map[string]any{}
			for _, key := range typed.Keys() {
				field, _ := typed.Get(key)
				out[key] = plain(field)
			}
			return out
		case []jsonv.Value:
			out := make([]any, len(typed))
			for index, element := range typed {
				out[index] = plain(element)
			}
			return out
		default:
			return typed
		}
	}
	text, err := json.Marshal(plain(value))
	if err != nil {
		return fmt.Sprintf("<%v>", err)
	}
	return string(text)
}

func simuEqual(t *testing.T, got jsonv.Value, want string, context jsonv.Value) {
	t.Helper()
	expected, err := jsonv.Parse(want)
	if err != nil {
		t.Fatal(err)
	}
	if simuCanon(got) != simuCanon(expected) {
		t.Fatalf("got %s, want %s (in %s)", jsonv.Marshal(got), want, jsonv.Marshal(context))
	}
}

func simuNumber(t *testing.T, value jsonv.Value, context jsonv.Value) float64 {
	t.Helper()
	number, ok := jsonv.AsF64(value)
	if !ok {
		t.Fatalf("not a number: %s (in %s)", jsonv.Marshal(value), jsonv.Marshal(context))
	}
	return number
}

func simuString(t *testing.T, value jsonv.Value, context jsonv.Value) string {
	t.Helper()
	text, ok := jsonv.AsString(value)
	if !ok {
		t.Fatalf("not a string: %s (in %s)", jsonv.Marshal(value), jsonv.Marshal(context))
	}
	return text
}

func simuEventSeen(t *testing.T, host *js.Host, name string) jsonv.Value {
	t.Helper()
	return waitJS(t, host, "return events.find((e) => e[0] === '"+name+"') ?? null;", 5*time.Second)
}

func simuIsVariant(names ...string) func(game.ServerboundPacket) bool {
	return func(packet game.ServerboundPacket) bool {
		variant := packetVariant(packet)
		for _, name := range names {
			if variant == name {
				return true
			}
		}
		return false
	}
}

func simuCountVariant(packets []game.ServerboundPacket, name string) int {
	count := 0
	for _, packet := range packets {
		if packetVariant(packet) == name {
			count++
		}
	}
	return count
}

// simuSends runs code and waits for the first packet it makes the bot send that matches accepts.
func simuSends(t *testing.T, w simuWorld, code, what string, matches func(game.ServerboundPacket) bool) game.ServerboundPacket {
	t.Helper()
	w.bot.TakeSent()
	evalJS(t, w.host, code)
	packet, ok := w.bot.WaitSent(5*time.Second, matches)
	if !ok {
		t.Fatalf("%s: the bot did not send %s", code, what)
	}
	return packet
}

func simuClock(totalTicks uint64, rate float32) []buf.Pair[data.WorldClock, game.ClockState] {
	return []buf.Pair[data.WorldClock, game.ClockState]{{Key: 0, Value: game.ClockState{TotalTicks: totalTicks, Rate: rate}}}
}

func simuReceive(t *testing.T, bot *SimulatedBot, packet common.Packet) {
	t.Helper()
	if err := bot.Receive(packet); err != nil {
		t.Fatal(err)
	}
}

func simuInventory(stateID uint32) *game.ClientboundContainerSetContent {
	items := make([]item.ItemStack, 46)
	items[36] = item.NewItemStack(registry.ItemKindBread, 5)
	items[37] = item.NewItemStack(registry.ItemKindIronSword, 1)
	return &game.ClientboundContainerSetContent{ContainerID: 0, StateID: stateID, Items: items}
}

func simuSuggestHelp(t *testing.T, bot *SimulatedBot) {
	t.Helper()
	request := waitSentVariant(t, bot, "CommandSuggestion").(*game.ServerboundCommandSuggestion)
	simuReceive(t, bot, &game.ClientboundCommandSuggestions{
		RequestID:   request.RequestID,
		Suggestions: game.Suggestions{Start: 1, Length: 2, Suggestions: []game.Suggestion{{Text: "help"}}},
	})
}

func simuEventsReachJavaScript(t *testing.T, w simuWorld) {
	host, bot := w.host, w.bot
	for _, name := range []string{"login", "spawn"} {
		simuEventSeen(t, host, name)
	}
	waitJS(t, host, "return (globalThis.ticks ?? 0) > 5;", 5*time.Second)

	// azalea's ChatPacket: the whole message, and the sender and content split out of it.
	simuReceive(t, bot, &game.ClientboundSystemChat{Content: chat.Text("<alex> hello sim_bot")})
	chatEvent := jsonv.At(simuEventSeen(t, host, "chat"), 1)
	simuEqual(t, jsonv.Get(chatEvent, "message"), `"<alex> hello sim_bot"`, chatEvent)
	simuEqual(t, jsonv.Get(chatEvent, "sender"), `"alex"`, chatEvent)
	simuEqual(t, jsonv.Get(chatEvent, "content"), `"hello sim_bot"`, chatEvent)
	simuEqual(t, jsonv.Get(chatEvent, "kind"), `"system"`, chatEvent)

	simuReceive(t, bot, &game.ClientboundSetHealth{Health: 13, Food: 17, Saturation: 2})
	health := jsonv.At(simuEventSeen(t, host, "setHealth"), 1)
	simuEqual(t, jsonv.Get(health, "food"), `17`, health)

	simuReceive(t, bot, &game.ClientboundAddEntity{EntityID: 77, UUID: simuUUID(77), EntityType: registry.EntityKindZombie,
		Position: core.Vec3{X: 3.5, Y: 64, Z: 2.5}})
	spawned := jsonv.At(simuEventSeen(t, host, "addEntity"), 1)
	simuEqual(t, jsonv.Get(spawned, "kind"), `"zombie"`, spawned)
	simuEqual(t, jsonv.Get(spawned, "category"), `"hostile"`, spawned)
	found := waitJS(t, host, "const e = client.entity(77); return e ? { kind: e.kind, x: e.position.x } : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(found, "kind"), `"zombie"`, found)
	simuEqual(t, jsonv.Get(found, "x"), `3.5`, found)
	simuEqual(t, evalJS(t, host, "return client.entity(client.entityId());"), `null`, nil)
	simuEqual(t, evalJS(t, host, "return client.entity(424242);"), `null`, nil)

	// The tab list: a player added, then its latency updated.
	actions := func(addPlayer bool) game.ActionEnumSet {
		return game.ActionEnumSet{AddPlayer: addPlayer, UpdateGameMode: addPlayer, UpdateListed: addPlayer, UpdateLatency: true}
	}
	entry := game.PlayerInfoEntry{Profile: auth.GameProfile{UUID: simuUUID(5), Name: "alex"}, Latency: 12, Listed: true}
	simuReceive(t, bot, &game.ClientboundPlayerInfoUpdate{Actions: actions(true), Entries: []game.PlayerInfoEntry{entry}})
	added := jsonv.At(simuEventSeen(t, host, "addPlayer"), 1)
	simuEqual(t, jsonv.Get(added, "username"), `"alex"`, added)
	entry.Latency = 34
	simuReceive(t, bot, &game.ClientboundPlayerInfoUpdate{Actions: actions(false), Entries: []game.PlayerInfoEntry{entry}})
	waitJS(t, host, "return client.tabList().get('alex')?.latency === 34;", 5*time.Second)
	if info, ok := bot.Client.TabList()[simuUUID(5)]; !ok || info.Latency != 34 {
		t.Fatalf("the tab list resource has %+v (present %v), want latency 34", info, ok)
	}

	simuReceive(t, bot, &game.ClientboundDamageEvent{EntityID: 77})
	damage := jsonv.At(simuEventSeen(t, host, "damageEvent"), 1)
	simuEqual(t, jsonv.Get(damage, "id"), `77`, damage)

	simuReceive(t, bot, &game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 2, Y: 64, Z: 2}, BlockState: block.Default(registry.BlockKindOakPlanks)})
	waitJS(t, host, "return events.find((e) => e[0] === 'blockUpdate' && e[1].kind === 'oak_planks') ?? null;", 5*time.Second)

	// Lava that comes up beside the bot wakes the lava reaction, by the event as the client gives it.
	evalJS(t, host, `
		const { Reflexes } = await import('azaleajs:reactions');
		globalThis.reflexes = new Reflexes({ player: { client }, options: {}, traits: { skill: 1 }, stopping: false, random: Math.random,
		  perception: { position: { x: 0.5, y: 64, z: 0.5 }, inLava: false, hazards: 0 }, count() {}, problem(level, text) { throw new Error(text); } }, ['lava']);
		await reflexes.setup();`)
	simuReceive(t, bot, &game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 2, Y: 64, Z: 1}, BlockState: block.Default(registry.BlockKindLava)})
	pending := waitJS(t, host, "const { pending } = reflexes; return pending && { reaction: pending.reaction.id, urgency: pending.urgency };", 5*time.Second)
	simuEqual(t, pending, `{"reaction":"lava","urgency":0.9}`, pending)
	evalJS(t, host, "reflexes.detach();")
	simuReceive(t, bot, &game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 2, Y: 64, Z: 1}, BlockState: block.Default(registry.BlockKindAir)})

	simuReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 5, MenuType: registry.MenuKindGeneric9x3, Title: chat.Text("Loot")})
	opened := jsonv.At(simuEventSeen(t, host, "openScreen"), 1)
	simuEqual(t, jsonv.Get(opened, "id"), `5`, opened)
	simuEqual(t, jsonv.Get(opened, "title"), `"Loot"`, opened)
	container := jsonv.At(simuEventSeen(t, host, "containerOpen"), 1)
	simuEqual(t, jsonv.Get(container, "kind"), `"generic_9x3"`, container)
	simuReceive(t, bot, &game.ClientboundContainerClose{ContainerID: 5})
	simuEventSeen(t, host, "containerClose")

	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1000})
	setTime := jsonv.At(simuEventSeen(t, host, "setTime"), 1)
	simuEqual(t, jsonv.Get(setTime, "gameTime"), `1000`, setTime)
	// 26.3 sends the day clock only now and then: between updates the day moves on at the clock's rate, and a
	// SetTime without one does not reset it.
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1100, ClockUpdates: simuClock(109_000, 0)})
	waitJS(t, host, "return client.time.dayTime === 109000;", 5*time.Second)
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1120})
	held := waitJS(t, host, "return client.time.gameTime === 1120 ? client.time : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(held, "dayTime"), `109000`, held)
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1200, ClockUpdates: simuClock(2000, 1)})
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1240})
	running := waitJS(t, host, "return client.time.gameTime === 1240 ? client.time : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(running, "dayTime"), `2040`, running)
	// The End's clock says nothing about the day, neither before the overworld's in a packet nor alone in one.
	end := buf.Pair[data.WorldClock, game.ClockState]{Key: 1, Value: game.ClockState{TotalTicks: 18_000, Rate: 1}}
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1300, ClockUpdates: slices.Insert(simuClock(4000, 1), 0, end)})
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 1320, ClockUpdates: []buf.Pair[data.WorldClock, game.ClockState]{end}})
	running = waitJS(t, host, "return client.time.gameTime === 1320 ? client.time : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(running, "dayTime"), `4020`, running)

	simuReceive(t, bot, &game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{77}})
	removed := jsonv.At(simuEventSeen(t, host, "removeEntities"), 1)
	simuEqual(t, jsonv.Get(removed, "ids"), `[77]`, removed)

	// The command tree, in azalea's node shape: a root with one executable literal.
	simuReceive(t, bot, &game.ClientboundCommands{
		Entries: []game.BrigadierNodeStub{
			{Children: []uint32{1}, NodeType: game.NodeTypeRoot{}},
			{IsExecutable: true, Children: []uint32{}, NodeType: game.NodeTypeLiteral{Name: "spawn"}},
		},
		RootIndex: 0,
	})
	commands := jsonv.At(simuEventSeen(t, host, "commands"), 1)
	simuEqual(t, jsonv.Get(commands, "rootIndex"), `0`, commands)
	simuEqual(t, jsonv.Get(jsonv.At(jsonv.Get(commands, "entries"), 1), "name"), `"spawn"`, commands)
	simuEqual(t, jsonv.Get(jsonv.At(jsonv.Get(commands, "entries"), 1), "isExecutable"), `true`, commands)

	// A server resource pack is accepted, as a player who clicks "Yes".
	bot.TakeSent()
	simuReceive(t, bot, &game.ClientboundResourcePackPush{UUID: simuUUID(5), URL: "https://example.invalid/pack.zip", Required: true})
	waitSentVariant(t, bot, "ResourcePack")

	// A vanilla death is health 0 and then PlayerCombatKill; one death, one event, then the automatic respawn.
	simuReceive(t, bot, &game.ClientboundSetHealth{Health: 0, Food: 17})
	simuReceive(t, bot, &game.ClientboundPlayerCombatKill{PlayerID: 0, Message: chat.Text("sim_bot fell")})
	simuEventSeen(t, host, "death")
	time.Sleep(300 * time.Millisecond)
	deaths := evalJS(t, host, "return events.filter((e) => e[0] === 'death').length;")
	simuEqual(t, deaths, `1`, deaths)
	waitSentVariant(t, bot, "ClientCommand")
}

func simuStateReadsTheEngine(t *testing.T, w simuWorld) {
	host := w.host
	state := waitJS(t, host, `
		const p = client.position();
		if (Math.abs(p.x - 0.5) > 0.01 || Math.abs(p.z - 0.5) > 0.01) return null;
		const { registry } = await import('azaleajs:registry');
		return { x: p.x, y: p.y, z: p.z, onGround: client.physics().onGround, mode: client.gameMode(),
		  below: client.world().getBlockState(p.offset(0, -1, 0))?.kind, username: client.username(),
		  version: registry().version, eyes: client.eyePosition().y - p.y };`, 5*time.Second)
	simuEqual(t, jsonv.Get(state, "below"), `"stone"`, state)
	simuEqual(t, jsonv.Get(state, "username"), `"sim_bot"`, state)
	simuEqual(t, jsonv.Get(state, "mode"), `"survival"`, state)
	simuEqual(t, jsonv.Get(state, "version"), `"26.4.1"`, state)
	if eyes := simuNumber(t, jsonv.Get(state, "eyes"), state); math.Abs(eyes-1.62) >= 0.01 {
		t.Fatalf("eyes %v: %s", eyes, jsonv.Marshal(state))
	}

	simuReceive(t, w.bot, &game.ClientboundSetHealth{Health: 11, Food: 9})
	vitals := waitJS(t, host, "return client.health() === 11 ? { health: client.health(), food: client.hunger().food } : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(vitals, "food"), `9`, vitals)

	simuReceive(t, w.bot, simuInventory(1))
	inventory := waitJS(t, host, "const items = client.inventory().playerItems(); return items.length === 2 ? { kinds: items.map((i) => i.kind).sort(), held: client.heldItem()?.kind, count: client.inventory().count('bread'), food: client.heldItem()?.food } : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(inventory, "kinds"), `["bread","iron_sword"]`, inventory)
	simuEqual(t, jsonv.Get(inventory, "food"), `5`, inventory)
	simuEqual(t, jsonv.Get(inventory, "held"), `"bread"`, inventory)
	simuEqual(t, jsonv.Get(inventory, "count"), `5`, inventory)

	simuReceive(t, w.bot, &game.ClientboundAddEntity{EntityID: 88, UUID: simuUUID(88), EntityType: registry.EntityKindCow,
		Position: core.Vec3{X: -4.5, Y: 64, Z: 0.5}})
	nearest := waitJS(t, host, "const cow = client.nearestEntity((e) => e.kind === 'cow'); return cow ? { id: cow.id, category: cow.category, x: cow.position.x } : null;", 5*time.Second)
	simuEqual(t, jsonv.Get(nearest, "id"), `88`, nearest)
	simuEqual(t, jsonv.Get(nearest, "category"), `"animal"`, nearest)
	found := evalJS(t, host, "return client.world().findBlocks(['stone'], { maxDistance: 4, count: 3 }).length;")
	simuEqual(t, found, `3`, found)
	sight := evalJS(t, host, `
		const { Vec3 } = await import('azaleajs:vec3');
		const eyes = new Vec3(0.5, 65, 0.5);
		return client.world().lineOfSight([[eyes, new Vec3(4.5, 65, 0.5)], [eyes, new Vec3(0.5, 60, 0.5)]]);`)
	simuEqual(t, sight, `[true,false]`, sight)
	chunks := evalJS(t, host, "const chunks = client.world().loadedChunks(); return [chunks.length, chunks.some(([x, z]) => x === -1 && z === 1)];")
	simuEqual(t, chunks, `[9,true]`, chunks)
}

func simuActionsSendVanillaPackets(t *testing.T, w simuWorld) {
	host, bot := w.host, w.bot
	waitJS(t, host, "const y = client.position().y; return y > 63.9 && y < 64.5;", 5*time.Second)
	bot.TakeSent()

	evalJS(t, host, "client.chat('hello from the simulation');")
	waitSentVariant(t, bot, "Chat")
	evalJS(t, host, "client.sendCommand('help');")
	waitSentVariant(t, bot, "ChatCommand")

	evalJS(t, host, "client.setDirection(90, 20); await client.waitTicks(1);")
	// A turn on its own is MovePlayerRot; on the tick of the position heartbeat vanilla folds it into MovePlayerPosRot.
	if _, ok := bot.WaitSent(5*time.Second, simuIsVariant("MovePlayerRot", "MovePlayerPosRot")); !ok {
		t.Fatal("the bot did not send its new rotation")
	}
	// azalea rounds a rotation to what a mouse can turn by, as vanilla does (20 becomes 19.95).
	direction := waitJS(t, host, "const d = client.direction(); return Math.abs(d.yRot - 90) < 0.1 ? d : null;", 5*time.Second)
	if xRot := simuNumber(t, jsonv.Get(direction, "xRot"), direction); math.Abs(xRot-20) >= 0.1 {
		t.Fatalf("direction %s", jsonv.Marshal(direction))
	}

	evalJS(t, host, "client.walk('forward');")
	waitSentVariant(t, bot, "PlayerInput")
	waitSentVariant(t, bot, "MovePlayerPos")
	evalJS(t, host, "client.stopMoving();")

	evalJS(t, host, "client.swingArm();")
	waitSentVariant(t, bot, "Punch")

	evalJS(t, host, "client.setSelectedHotbarSlot(3);")
	waitSentVariant(t, bot, "SetCarriedItem")

	evalJS(t, host, "client.startUseItem();")
	waitSentVariant(t, bot, "UseItem")

	// useItem() uses the held item even when a block is in front (startUseItem() would click the block).
	evalJS(t, host, "client.useItem();")
	waitSentVariant(t, bot, "UseItem")

	evalJS(t, host, "await client.blockInteract(client.position().offset(1, -1, 0));")
	waitSentVariant(t, bot, "UseItemOn")

	evalJS(t, host, "client.mine(client.position().offset(1, -1, 0)).catch(() => {});")
	action := waitSentVariant(t, bot, "PlayerAction").(*game.ServerboundPlayerAction)
	if action.Action != game.PlayerActionKindStartDestroyBlock {
		t.Fatalf("action %v, want StartDestroyBlock", action.Action)
	}

	evalJS(t, host, "client.containerClick(36, 0, 0);")
	waitSentVariant(t, bot, "ContainerClick")

	evalJS(t, host, "client.respawn();")
	waitSentVariant(t, bot, "ClientCommand")

	// A dialog's custom action: custom_click_action with the action's id and the inputs as an NBT payload.
	evalJS(t, host, "const { Dialogs } = await import('azaleajs:dialogs'); const nbt = await import('azaleajs:nbt'); new Dialogs(null).sendCustomClick(client, 'azaleajs:pick', nbt.comp({ choice: nbt.string('north') }));")
	click := waitSentVariant(t, bot, "CustomClickAction").(*game.ServerboundCustomClickAction)
	if click.ActionID.String() != "azaleajs:pick" {
		t.Fatalf("custom click id %s", click.ActionID)
	}
	if payload := fmt.Sprintf("%#v", click.Payload); !strings.Contains(payload, "north") {
		t.Fatalf("custom click payload %s", payload)
	}

	evalJS(t, host, "globalThis.tab = client.commandSuggestions('/he', 3000);")
	simuSuggestHelp(t, bot)
	matches := evalJS(t, host, "return await tab;")
	simuEqual(t, matches, `["help"]`, matches)

	evalJS(t, host, "globalThis.cow = client.nearestEntity((e) => e.kind === 'cow'); if (cow) client.attack(cow);")
	if attacked := evalJS(t, host, "return Boolean(cow);"); attacked == true {
		if _, ok := bot.WaitSent(5*time.Second, simuIsVariant("Attack", "Interact")); !ok {
			t.Fatal("the bot attacked the cow")
		}
	}
}

// Vanilla kicks a player "for spamming" when its chat counter (+20 a line or command, -1 a server tick) passes 200.
// The client keeps to that budget in server ticks: a burst sends what fits and holds the rest until the server's game
// time has moved on.
func simuChatKeepsToTheSpamBudget(t *testing.T, w simuWorld) {
	host, bot := w.host, w.bot
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 5000})
	waitJS(t, host, "return client.time.gameTime === 5000;", 5*time.Second)
	bot.TakeSent()
	pending := evalJS(t, host, "for (let i = 0; i < 12; i++) client.chat('burst ' + i); return client.pendingChat();")
	simuEqual(t, pending, `3`, pending)
	time.Sleep(300 * time.Millisecond)
	if sent := simuCountVariant(bot.TakeSent(), "Chat"); sent != 9 {
		t.Fatalf("%d chat lines sent; 180 of budget is 9 lines", sent)
	}
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 5060})
	waitJS(t, host, "return client.pendingChat() === 0;", 5*time.Second)
	time.Sleep(300 * time.Millisecond)
	if later := simuCountVariant(bot.TakeSent(), "Chat"); later != 3 {
		t.Fatalf("%d chat lines sent later; 60 server ticks give back room for 3", later)
	}
	// A long stretch of server time empties the counter again for the sections after this one.
	simuReceive(t, bot, &game.ClientboundSetTime{GameTime: 6000})
	waitJS(t, host, "return client.time.gameTime === 6000;", 5*time.Second)
}

// azalea ends every client tick with ServerboundClientTickEnd, as vanilla does: in a window of N ticks the bot sends
// about N of them.
func simuClientTickEndEveryTick(t *testing.T, w simuWorld) {
	host := w.host
	w.bot.TakeSent()
	start, ok := jsonv.AsU64(evalJS(t, host, "return globalThis.ticks;"))
	if !ok {
		t.Fatal("ticks")
	}
	waitJS(t, host, fmt.Sprintf("return globalThis.ticks >= %d;", start+60), 10*time.Second)
	end, ok := jsonv.AsU64(evalJS(t, host, "return globalThis.ticks;"))
	if !ok {
		t.Fatal("ticks")
	}
	tickEnds := int64(countTickEnds(w.bot))
	ticks := int64(end - start)
	t.Logf("ClientTickEnd: %d packets in %d ticks", tickEnds, ticks)
	// The window's edges can each hold one tick whose packet fell on the other side of a TakeSent.
	if diff := tickEnds - ticks; diff < -2 || diff > 2 {
		t.Fatalf("%d ClientTickEnd packets in %d ticks", tickEnds, ticks)
	}
	if ticks < 60 {
		t.Fatalf("%d ticks", ticks)
	}
}

func simuPathfinderWalksTheFloor(t *testing.T, w simuWorld) {
	host := w.host
	result := evalJS(t, host, `
		const { XZRadiusGoal } = await import('azaleajs:client');
		const start = client.position();
		const goal = new XZRadiusGoal(start.x + 6, start.z + 4, 1);
		client.startGoto(goal);
		await client.waitTicks(4);
		const state = client.pathfinderState();
		const result = await client.goto(goal);
		return { moved: start.distanceTo(client.position()), planned: state.hasGoal, reached: result.reached };`)
	if moved := simuNumber(t, jsonv.Get(result, "moved"), result); moved <= 5 {
		t.Fatalf("moved %v: %s", moved, jsonv.Marshal(result))
	}
	simuEqual(t, jsonv.Get(result, "planned"), `true`, result)
	simuEqual(t, jsonv.Get(result, "reached"), `true`, result)

	// A brain stops what it did and starts a walk in the same tick: the walk must not be lost to the stop.
	again := evalJS(t, host, `
		const { XZRadiusGoal } = await import('azaleajs:client');
		const start = client.position();
		client.stopPathfinding(true);
		const walking = client.goto(new XZRadiusGoal(start.x - 5, start.z - 3, 1));
		const result = await Promise.race([walking, new Promise((resolve) => setTimeout(() => resolve({ reached: 'timeout' }), 8000))]);
		const state = client.pathfinderState();
		return { reached: result.reached, moved: start.distanceTo(client.position()), calculating: state.calculating };`)
	simuEqual(t, jsonv.Get(again, "reached"), `true`, again)
	if moved := simuNumber(t, jsonv.Get(again, "moved"), again); moved <= 4 {
		t.Fatalf("moved %v: %s", moved, jsonv.Marshal(again))
	}
	simuEqual(t, jsonv.Get(again, "calculating"), `false`, again)
	w.bot.WaitSent(time.Second, simuIsVariant("MovePlayerPos"))
	// The path counters: route searches (not goals), and the nodes they expanded.
	stats := w.engine.EngineStats()
	searches := stats.Get("paths_found") + stats.Get("paths_partial") + stats.Get("paths_none")
	if stats.Get("paths_found") < 1 {
		t.Fatalf("no complete path counted (%d searches)", searches)
	}
	if stats.Get("path_nodes") < searches {
		t.Fatalf("path_nodes %d for %d searches", stats.Get("path_nodes"), searches)
	}
	// The planner time is the route searches' time; no GOAP brain runs here. Windows' monotonic clock advances in
	// coarse ticks, so there a few fast searches can add up to 0.
	if stats.Get("plan_ns") == 0 && runtime.GOOS != "windows" {
		t.Fatalf("plan_ns %d after %d route searches", stats.Get("plan_ns"), searches)
	}
	// `moves` are body packets sent: at least the position packets of the walk.
	if stats.Get("moves") < stats.Get("position_packets") {
		t.Fatalf("moves %d < position packets %d", stats.Get("moves"), stats.Get("position_packets"))
	}
	if stats.Get("moves") == 0 {
		t.Fatal("no moves counted")
	}
}

func simuDataModules(t *testing.T, w simuWorld) {
	result := evalJS(t, w.host, `
		const v = (await import('azaleajs:vec3')).default;
		const { registry } = await import('azaleajs:registry');
		const { FormattedText } = await import('azaleajs:text');
		const { BlockState } = await import('azaleajs:block');
		const { ItemStack } = await import('azaleajs:item');
		const data = registry();
		const message = new FormattedText({ text: 'a', extra: [{ text: 'b' }] });
		const stone = BlockState.fromId(data.block('stone').defaultState);
		return {
		  vec: v(1, 2, 3).plus(v(1, 1, 1)).toString(), floored: v(1.7, -0.2, 3).floored().toString(),
		  bread: data.food('bread').foodPoints, zombie: data.entity('zombie').category,
		  text: message.toString(), stone: stone.kind, stoneShape: stone.shape, air: BlockState.fromId(0).isAir(),
		  sword: new ItemStack('iron_sword').maxStackSize,
		};`)
	simuEqual(t, jsonv.Get(result, "vec"), `"(2, 3, 4)"`, result)
	simuEqual(t, jsonv.Get(result, "floored"), `"(1, -1, 3)"`, result)
	simuEqual(t, jsonv.Get(result, "bread"), `5`, result)
	simuEqual(t, jsonv.Get(result, "zombie"), `"hostile"`, result)
	simuEqual(t, jsonv.Get(result, "text"), `"ab"`, result)
	simuEqual(t, jsonv.Get(result, "stone"), `"stone"`, result)
	simuEqual(t, jsonv.Get(result, "stoneShape"), `"block"`, result)
	simuEqual(t, jsonv.Get(result, "air"), `true`, result)
	simuEqual(t, jsonv.Get(result, "sword"), `1`, result)
}

// The Player verbs archetypes use, on the client: waitForWindow / openWindow / windowSlots / closeWindow, hold and
// the control states, and the `player.bot` subset.
func simuPlayerVerbs(t *testing.T, w simuWorld) {
	host, bot := w.host, w.bot
	evalJS(t, host, `
		const { Player } = await import('azaleajs:player');
		const player = new Player({ name: 'sim_bot' });
		player.client = client;
		globalThis.testPlayer = player;
		globalThis.pendingWindow = player.waitForWindow(5000);`)
	simuReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 6, MenuType: registry.MenuKindGeneric9x3, Title: chat.Text("Shop")})
	items := make([]item.ItemStack, 63)
	items[0] = item.NewItemStack(registry.ItemKindDiamond, 2)
	simuReceive(t, bot, &game.ClientboundContainerSetContent{ContainerID: 6, StateID: 2, Items: items})
	opened := evalJS(t, host, "const menu = await pendingWindow; return { id: menu?.id ?? null, open: testPlayer.openWindow?.id ?? null, title: menu?.title ?? null, slots: testPlayer.windowSlots() };")
	simuEqual(t, jsonv.Get(opened, "id"), `6`, opened)
	simuEqual(t, jsonv.Get(opened, "open"), `6`, opened)
	simuEqual(t, jsonv.Get(opened, "title"), `"Shop"`, opened)
	slots, ok := jsonv.AsArray(jsonv.Get(opened, "slots"))
	if !ok || len(slots) != 1 {
		t.Fatalf("slots: %s", jsonv.Marshal(opened))
	}
	first := slots[0]
	simuEqual(t, jsonv.Get(first, "slot"), `0`, opened)
	simuEqual(t, jsonv.Get(first, "name"), `"diamond"`, opened)
	simuEqual(t, jsonv.Get(first, "kind"), `"diamond"`, opened)
	simuEqual(t, jsonv.Get(first, "count"), `2`, opened)
	_, labelIsString := jsonv.AsString(jsonv.Get(first, "label"))
	_, loreIsArray := jsonv.AsArray(jsonv.Get(first, "lore"))
	if !labelIsString || !loreIsArray {
		t.Fatalf("label and lore: %s", jsonv.Marshal(opened))
	}
	bot.TakeSent()
	evalJS(t, host, "testPlayer.closeWindow();")
	waitSentVariant(t, bot, "ContainerClose")
	simuEqual(t, evalJS(t, host, "return testPlayer.openWindow;"), `null`, nil)
	// waitForWindow resolves null when nothing opens in time.
	simuEqual(t, evalJS(t, host, "return await testPlayer.waitForWindow(200);"), `null`, nil)

	// hold: a mineflayer control held for a while, then let go.
	bot.TakeSent()
	evalJS(t, host, "globalThis.held = testPlayer.hold('forward', 400);")
	waitSentVariant(t, bot, "PlayerInput")
	controls := evalJS(t, host, "const during = testPlayer.getControlState('forward'); await held; return [during, testPlayer.getControlState('forward')];")
	simuEqual(t, controls, `[true,false]`, controls)
	refused := evalJS(t, host, "try { testPlayer.setControlState('fly', true); return null; } catch (error) { return error.message; }")
	if !strings.Contains(simuString(t, refused, refused), "no control") {
		t.Fatalf("refused: %s", jsonv.Marshal(refused))
	}

	// walk(goal, timeoutMillis): the path finder to a goal, 'arrived'; a walk the time runs out on says so.
	// The goals stay on the floor JoinWorld lays: chunk 0, 0 (x and z 0 to 15).
	walked := evalJS(t, host, `
		const { XZRadiusGoal } = await import('azaleajs:client');
		const start = client.position();
		const outcome = await testPlayer.walk(new XZRadiusGoal(8.5, 5.5, 1), 15000);
		const there = client.position();
		const timedOut = await testPlayer.walk(new XZRadiusGoal(start.x + 400, start.z, 1), 300);
		return { outcome, moved: start.distanceTo(there), timedOut };`)
	simuEqual(t, jsonv.Get(walked, "outcome"), `"arrived"`, walked)
	if moved := simuNumber(t, jsonv.Get(walked, "moved"), walked); moved <= 3 || moved >= 20 {
		t.Fatalf("moved %v: %s", moved, jsonv.Marshal(walked))
	}
	simuEqual(t, jsonv.Get(walked, "timedOut"), `"timeout"`, walked)
	// nudgeWhenStuck: on 'stuck' a jump back (jump and back held 350 ms, sent as the player's input), on anything
	// else nothing.
	bot.TakeSent()
	nudged := evalJS(t, host, `
		testPlayer.nudgeWhenStuck('timeout');
		const ignored = [testPlayer.getControlState('jump'), testPlayer.getControlState('back')];
		testPlayer.nudgeWhenStuck('stuck');
		const during = [testPlayer.getControlState('jump'), testPlayer.getControlState('back')];
		await new Promise((resolve) => setTimeout(resolve, 500));
		return { ignored, during, after: [testPlayer.getControlState('jump'), testPlayer.getControlState('back')] };`)
	simuEqual(t, nudged, `{"ignored":[false,false],"during":[true,true],"after":[false,false]}`, nudged)
	waitSentVariant(t, bot, "PlayerInput")

	// player.bot: mineflayer's angles (yaw PI/2 faces west, azalea's yRot 90) and state.
	bot.TakeSent()
	state := evalJS(t, host, `
		const facade = testPlayer.bot;
		await facade.look(Math.PI / 2, 0.3);
		const direction = client.direction();
		return { username: facade.username, same: facade.entity.position.distanceTo(client.position()) < 0.01, yRot: direction.yRot,
		  yaw: facade.entity.yaw, health: facade.health === client.health(), items: facade.inventory.items().length,
		  window: facade.currentWindow, entities: typeof facade.entities, chat: typeof facade.chat };`)
	if _, ok := bot.WaitSent(5*time.Second, simuIsVariant("MovePlayerRot", "MovePlayerPosRot")); !ok {
		t.Fatal("the bot turned")
	}
	simuEqual(t, jsonv.Get(state, "username"), `"sim_bot"`, state)
	simuEqual(t, jsonv.Get(state, "same"), `true`, state)
	if yRot := simuNumber(t, jsonv.Get(state, "yRot"), state); math.Abs(yRot-90) >= 0.1 {
		t.Fatalf("yRot %v: %s", yRot, jsonv.Marshal(state))
	}
	if yaw := simuNumber(t, jsonv.Get(state, "yaw"), state); math.Abs(yaw-math.Pi/2) >= 0.01 {
		t.Fatalf("yaw %v: %s", yaw, jsonv.Marshal(state))
	}
	simuEqual(t, jsonv.Get(state, "health"), `true`, state)
	simuEqual(t, jsonv.Get(state, "window"), `null`, state)
	simuEqual(t, jsonv.Get(state, "chat"), `"function"`, state)
}

// The mineflayer-shaped `player.bot` facade (`this.bot` in an archetype): registry, canDigBlock, equip, consume,
// toss, clickWindow, tabComplete, findBlock, time, events, and `_client.write` with packets by their mineflayer names,
// each sent as the 26.3 packet a vanilla client sends.
func simuMineflayerBotMembers(t *testing.T, w simuWorld) {
	host, bot := w.host, w.bot
	simuReceive(t, bot, simuInventory(3))
	waitJS(t, host, "return client.inventory().playerItems().length === 2;", 5*time.Second)
	read := evalJS(t, host, `
		const { Archetype } = await import('azaleajs:archetype');
		const archetype = new Archetype(testPlayer, { options: {}, report: {}, botNames: [] });
		globalThis.facade = archetype.bot;
		const below = facade.blockAt(client.position().offset(0, -1, 0));
		const bread = facade.inventory.items().find((item) => item.name === 'bread');
		const ticks = [];
		const onTick = () => ticks.push(1);
		facade.on('physicsTick', onTick);
		await client.waitTicks(3);
		facade.off('physicsTick', onTick);
		const counted = ticks.length;
		await client.waitTicks(3);
		let unknown = null;
		try { facade._client.write('flying', {}); } catch (error) { unknown = error.message; }
		return {
		  same: archetype.bot === testPlayer.bot,
		  stone: facade.registry.blocksByName.stone?.name, stoneById: facade.registry.blocks[facade.registry.blocksByName.stone.id]?.name,
		  breadFood: facade.registry.foodsByName.bread?.foodPoints, breadItem: facade.registry.itemsByName.bread?.id === bread?.type,
		  below: below?.name, belowType: below?.type === facade.registry.blocksByName.stone.id,
		  canDig: facade.canDigBlock(below), cannotDigAir: facade.canDigBlock(facade.blockAt(client.position().offset(0, 5, 0))),
		  found: facade.findBlock({ matching: facade.registry.blocksByName.stone.id, maxDistance: 4 })?.name ?? null,
		  foundByFunction: facade.findBlock({ matching: (block) => block.name === 'stone', maxDistance: 3 })?.name ?? null,
		  time: Object.keys(facade.time).sort(), oxygen: facade.oxygenLevel, mode: facade.game.gameMode,
		  entityId: facade.entity.id === client.entityId(),
		  ticksWhileListening: counted, ticksAfterOff: ticks.length - counted, unknown,
		};`)
	simuEqual(t, jsonv.Get(read, "same"), `true`, read)
	simuEqual(t, jsonv.Get(read, "stone"), `"stone"`, read)
	simuEqual(t, jsonv.Get(read, "stoneById"), `"stone"`, read)
	simuEqual(t, jsonv.Get(read, "breadFood"), `5`, read)
	simuEqual(t, jsonv.Get(read, "breadItem"), `true`, read)
	simuEqual(t, jsonv.Get(read, "below"), `"stone"`, read)
	simuEqual(t, jsonv.Get(read, "belowType"), `true`, read)
	simuEqual(t, jsonv.Get(read, "canDig"), `true`, read)
	simuEqual(t, jsonv.Get(read, "cannotDigAir"), `false`, read)
	simuEqual(t, jsonv.Get(read, "found"), `"stone"`, read)
	simuEqual(t, jsonv.Get(read, "foundByFunction"), `"stone"`, read)
	simuEqual(t, jsonv.Get(read, "time"), `["age","day","isDay","time","timeOfDay"]`, read)
	simuEqual(t, jsonv.Get(read, "mode"), `"survival"`, read)
	simuEqual(t, jsonv.Get(read, "entityId"), `true`, read)
	if listening := simuNumber(t, jsonv.Get(read, "ticksWhileListening"), read); listening < 2 {
		t.Fatalf("ticksWhileListening %v: %s", listening, jsonv.Marshal(read))
	}
	simuEqual(t, jsonv.Get(read, "ticksAfterOff"), `0`, read)
	if !strings.Contains(simuString(t, jsonv.Get(read, "unknown"), read), "no packet flying") {
		t.Fatalf("unknown: %s", jsonv.Marshal(read))
	}

	isPlayerAction := func(packet game.ServerboundPacket) bool {
		_, ok := packet.(*game.ServerboundPlayerAction)
		return ok
	}
	// block_dig status 6 swaps the hands; status 0 starts digging where it says (the chaos archetype).
	swap := simuSends(t, w, "facade._client.write('block_dig', { status: 6, location: { x: 0, y: 0, z: 0 }, face: 0, sequence: 0 });",
		"PlayerAction", isPlayerAction).(*game.ServerboundPlayerAction)
	if swap.Action != game.PlayerActionKindSwapItemWithOffhand {
		t.Fatalf("action %v, want SwapItemWithOffhand", swap.Action)
	}
	dig := simuSends(t, w, "facade._client.write('block_dig', { status: 0, location: { x: 3, y: 63, z: 4 }, face: 1 });",
		"PlayerAction", isPlayerAction).(*game.ServerboundPlayerAction)
	if dig.Action != game.PlayerActionKindStartDestroyBlock || dig.Pos != (core.BlockPos{X: 3, Y: 63, Z: 4}) {
		t.Fatalf("action %v at %v, want StartDestroyBlock at 3 63 4", dig.Action, dig.Pos)
	}
	drop := simuSends(t, w, "facade._client.write('block_dig', { status: 4 });", "PlayerAction", isPlayerAction).(*game.ServerboundPlayerAction)
	if drop.Action != game.PlayerActionKindDropItem {
		t.Fatalf("action %v, want DropItem", drop.Action)
	}
	simuSends(t, w, "facade._client.write('arm_animation', { hand: 0 });", "Punch", simuIsVariant("Punch"))
	carried := simuSends(t, w, "facade._client.write('held_item_slot', { slotId: 4 });", "SetCarriedItem",
		simuIsVariant("SetCarriedItem")).(*game.ServerboundSetCarriedItem)
	if carried.Slot != 4 {
		t.Fatalf("slot %d, want 4", carried.Slot)
	}
	attack := simuSends(t, w, "facade._client.write('use_entity', { target: 4244, mouse: 1 });", "Attack",
		simuIsVariant("Attack")).(*game.ServerboundAttack)
	if attack.EntityID != 4244 {
		t.Fatalf("attacked %v, want 4244", attack.EntityID)
	}
	command := simuSends(t, w, "facade._client.write('chat_command', { command: 'spawn' });", "ChatCommand",
		simuIsVariant("ChatCommand")).(*game.ServerboundChatCommand)
	if command.Command != "spawn" {
		t.Fatalf("command %q, want spawn", command.Command)
	}
	simuSends(t, w, "facade._client.write('use_item', { hand: 0 });", "UseItem", simuIsVariant("UseItem"))

	// equip(item, 'hand') puts the stack in the hand (eat, builder); consume() eats it (UseItem).
	simuSends(t, w, "globalThis.equipped = facade.equip(facade.inventory.items().find((item) => item.name === 'iron_sword'), 'hand');",
		"SetCarriedItem", func(packet game.ServerboundPacket) bool {
			carried, ok := packet.(*game.ServerboundSetCarriedItem)
			return ok && carried.Slot == 1
		})
	simuEqual(t, evalJS(t, host, "await equipped; return facade.heldItem?.name;"), `"iron_sword"`, nil)
	refused := evalJS(t, host, "try { await facade.equip('diamond_hoe', 'hand'); return null; } catch (error) { return error.message; }")
	if !strings.Contains(simuString(t, refused, refused), "Can't find diamond_hoe") {
		t.Fatalf("refused: %s", jsonv.Marshal(refused))
	}
	simuSends(t, w, "facade.consume().catch(() => {});", "UseItem", simuIsVariant("UseItem"))
	// toss(type, null, 1): one of the stack thrown, a throw click on its slot (chaos).
	simuSends(t, w, "facade.toss(facade.registry.itemsByName.bread.id, null, 1);", "ContainerClick", simuIsVariant("ContainerClick"))
	// clickWindow on a slot outside the window is refused, as mineflayer refuses it (chaos counts that).
	bad := evalJS(t, host, "try { await facade.clickWindow(facade.inventory.slots.length + 10, 0, 0); return null; } catch (error) { return error.message; }")
	if !strings.Contains(simuString(t, bad, bad), "outside the menu") {
		t.Fatalf("bad: %s", jsonv.Marshal(bad))
	}

	// tabComplete answers in mineflayer 4's shape, { match } (the fuzzer).
	evalJS(t, host, "globalThis.completed = facade.tabComplete('/he', true, false, 3000);")
	simuSuggestHelp(t, bot)
	simuEqual(t, evalJS(t, host, "return (await completed).map((s) => s.match);"), `["help"]`, nil)
}

// The sections share one simulated bot, so they run in order.
func TestSimulationBotAPIUnderSimulation(t *testing.T) {
	e := StartSimulated()
	t.Cleanup(e.Close)
	host := startJSHost(t, e, "simulation")
	bot := jsSimBot(t, e, host, simuSetup, 0, 0)
	waitJS(t, host, "return events.some((e) => e[0] === 'spawn');", 10*time.Second)
	w := simuWorld{engine: e, host: host, bot: bot}
	sections := []struct {
		name string
		run  func(*testing.T, simuWorld)
	}{
		{"EventsReachJavaScript", simuEventsReachJavaScript},
		{"StateReadsTheEngine", simuStateReadsTheEngine},
		{"ActionsSendVanillaPackets", simuActionsSendVanillaPackets},
		{"ChatKeepsToTheSpamBudget", simuChatKeepsToTheSpamBudget},
		{"ClientTickEndEveryTick", simuClientTickEndEveryTick},
		{"PathfinderWalksTheFloor", simuPathfinderWalksTheFloor},
		{"DataModules", simuDataModules},
		{"PlayerVerbs", simuPlayerVerbs},
		{"MineflayerBotMembers", simuMineflayerBotMembers},
	}
	for _, section := range sections {
		if !t.Run(section.name, func(t *testing.T) { section.run(t, w) }) {
			return
		}
	}
}
