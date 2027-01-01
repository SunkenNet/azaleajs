package bedrock

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func call[T any](t testing.TB, s *session, r request) T {
	t.Helper()
	out, err := s.call(r)
	if err != nil {
		t.Fatalf("%s: %v", r.Cmd, err)
	}
	v, ok := out.(T)
	if !ok && out != nil {
		t.Fatalf("%s gave a %T", r.Cmd, out)
	}
	return v
}

func TestUsingAttackingAndPickingEntities(t *testing.T) {
	s, sent := plainsSession(t, nil, testItems)
	receive(t, s, &packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 0, NewItem: stackItem(5001, 3)},
		&packet.AddActor{EntityUniqueID: 70, EntityRuntimeID: 7, EntityType: "minecraft:pig", Position: vec{.5, 4, 3}, EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyWidth: float32(.9), protocol.EntityDataKeyHeight: float32(.9)}},
		&packet.AddActor{EntityUniqueID: 80, EntityRuntimeID: 8, EntityType: "minecraft:cow", Position: vec{.5, 4, 13}})
	use := func() *protocol.UseItemOnEntityTransactionData {
		return lastSent[*packet.InventoryTransaction](t, sent).TransactionData.(*protocol.UseItemOnEntityTransactionData)
	}
	if !call[bool](t, s, request{Cmd: "entityInteract", Target: 7}) {
		t.Fatal("the pig is in reach")
	}
	if u := use(); u.TargetEntityRuntimeID != 7 || u.ActionType != protocol.UseItemOnEntityActionInteract || u.HeldItem.Stack.NetworkID != 5001 {
		t.Error(u)
	}
	if !call[bool](t, s, request{Cmd: "attack", Target: 7}) || use().ActionType != protocol.UseItemOnEntityActionAttack {
		t.Error("the attack")
	}
	if a := lastSent[*packet.Animate](t, sent); a.ActionType != packet.AnimateActionSwingArm || a.SwingSource != packet.AnimateSwingSourceAttack {
		t.Error("it swings the arm", a)
	}
	if call[bool](t, s, request{Cmd: "attack", Target: 8}) || call[bool](t, s, request{Cmd: "entityInteract", Target: 99}) {
		t.Error("the cow is too far away, and nobody is 99")
	}
	// The mouse: what is under the crosshair.
	s.yaw, s.pitch = aimAt(s.pos, vec{.5, 4.5, 3})
	*sent = nil
	call[any](t, s, request{Cmd: "input", Press: []string{"MouseLeft"}})
	if u := use(); u.TargetEntityRuntimeID != 7 || u.ActionType != protocol.UseItemOnEntityActionAttack {
		t.Error("a left click attacks", u)
	}
	call[any](t, s, request{Cmd: "input", Press: []string{"MouseMiddle"}})
	if p := lastSent[*packet.ActorPickRequest](t, sent); p.EntityUniqueID != 70 {
		t.Error(p)
	}
	*sent = nil
	call[any](t, s, request{Cmd: "swing"})
	if len(*sent) != 1 {
		t.Error("a swing alone", len(*sent))
	}
}

func TestBreakingAndPlacingBlocks(t *testing.T) {
	s, sent := plainsSession(t, nil, testItems)
	put(t, s, 2, 4, 2, "minecraft:stone", nil)
	stone := s.networkID(s.block(2, 4, 2))
	receive(t, s, &packet.InventorySlot{WindowID: protocol.WindowIDInventory, Slot: 2, NewItem: blockItem(t, s, 1, 64, "minecraft:stone")})
	call[any](t, s, request{Cmd: "selectSlot", Slot: 2})
	if e := lastSent[*packet.MobEquipment](t, sent); e.HotBarSlot != 2 || e.NewItem.Stack.NetworkID != 1 {
		t.Error(e)
	}
	placed := call[object](t, s, request{Cmd: "useBlock", X: 2, Y: 4, Z: 2, Face: "up"})
	if placed["beside"] != (protocol.BlockPos{2, 5, 2}) || placed["item"] != "minecraft:stone" {
		t.Error(placed)
	}
	u := lastSent[*packet.InventoryTransaction](t, sent).TransactionData.(*protocol.UseItemTransactionData)
	if u.ActionType != protocol.UseItemActionClickBlock || u.BlockPosition != (protocol.BlockPos{2, 4, 2}) || u.BlockFace != 1 || u.BlockRuntimeID != stone || u.HotBarSlot != 2 || u.ClickedPosition != (vec{.5, 1, .5}) {
		t.Error(u)
	}
	if _, err := s.call(request{Cmd: "useBlock", X: 2, Y: 4, Z: 2, Face: "left"}); err == nil || !strings.Contains(err.Error(), "north") {
		t.Error("an unknown face names those there are", err)
	}
	if _, err := s.call(request{Cmd: "useBlock", X: 15, Y: 3, Z: 2}); err == nil || !strings.Contains(err.Error(), "out of reach") {
		t.Error(err)
	}
	if _, err := s.call(request{Cmd: "useBlock", X: 2, Y: 5, Z: 2}); err == nil || !strings.Contains(err.Error(), "there is no block") {
		t.Error("nobody clicks on air", err)
	}
	// Breaking takes its time, tick by tick.
	half := .5
	started := call[object](t, s, request{Cmd: "dig", X: 2, Y: 4, Z: 2, Seconds: &half})
	if started["ticks"] != uint64(10) || started["block"] != "stone" {
		t.Error(started)
	}
	*sent = nil
	for range 24 {
		s.step()
	}
	var kinds []int32
	broke := 0
	for _, pk := range *sent {
		in, ok := pk.(*packet.PlayerAuthInput)
		if !ok {
			continue
		}
		for _, a := range optional(in.BlockActions) {
			kinds = append(kinds, a.Action)
			if a.BlockPos != (protocol.BlockPos{2, 4, 2}) {
				t.Error(a)
			}
		}
		if i, ok := in.ItemInteractionData.Value(); ok && in.InputData.Load(packet.InputFlagPerformItemInteraction) {
			broke++
			if i.ActionType != protocol.UseItemActionBreakBlock || i.BlockRuntimeID != stone {
				t.Error(i)
			}
		}
	}
	if kinds[0] != protocol.PlayerActionStartBreak || kinds[len(kinds)-1] != protocol.PlayerActionPredictDestroyBlock || len(kinds) != 11 || broke != 1 {
		t.Error("start, go on and break", kinds, broke)
	}
	if got := call[object](t, s, request{Cmd: "digging"}); got["result"] != "broken" || s.block(2, 4, 2) != 0 {
		t.Error(got)
	}
	// A server that does not agree puts the block back.
	put(t, s, 2, 4, 2, "minecraft:stone", nil)
	none := 0.
	call[object](t, s, request{Cmd: "dig", X: 2, Y: 4, Z: 2, Seconds: &none})
	s.step()
	if got := call[object](t, s, request{Cmd: "digging"}); got["result"] != "breaking" || s.block(2, 4, 2) != 0 {
		t.Error("it is gone at once, and the server has a moment", got)
	}
	receive(t, s, &packet.UpdateBlock{Position: protocol.BlockPos{2, 4, 2}, NewBlockRuntimeID: stone})
	s.step()
	if got := call[object](t, s, request{Cmd: "digging"}); got["result"] != "refused" {
		t.Error(got)
	}
	if got := call[object](t, s, request{Cmd: "dig", X: 2, Y: 4, Z: 2}); got["ticks"] != uint64(150) {
		t.Error("stone by hand", got)
	}
	s.step()
	s.step()
	call[any](t, s, request{Cmd: "stopDigging"})
	s.step()
	if got := call[object](t, s, request{Cmd: "digging"}); got["result"] != "stopped" {
		t.Error(got)
	}
	call[any](t, s, request{Cmd: "pickBlock", X: 2, Y: 4, Z: 2, Data: true})
	if p := lastSent[*packet.BlockPickRequest](t, sent); p.Position != (protocol.BlockPos{2, 4, 2}) || !p.AddBlockNBT {
		t.Error(p)
	}
	call[any](t, s, request{Cmd: "useItem"})
	if u := lastSent[*packet.InventoryTransaction](t, sent).TransactionData.(*protocol.UseItemTransactionData); u.ActionType != protocol.UseItemActionClickAir || !s.using {
		t.Error(u)
	}
	call[any](t, s, request{Cmd: "releaseItem"})
	if _, ok := lastSent[*packet.InventoryTransaction](t, sent).TransactionData.(*protocol.ReleaseItemTransactionData); !ok || s.using {
		t.Error("released")
	}
}

func TestMovingItemsBetweenSlots(t *testing.T) {
	s, sent := plainsSession(t, nil, testItems)
	item := func(id int32, n uint16, stack int32) protocol.ItemInstance {
		i := stackItem(id, n)
		i.StackNetworkID = stack
		return i
	}
	receive(t, s, &packet.InventoryContent{WindowID: protocol.WindowIDInventory, Content: []protocol.ItemInstance{item(1, 10, 101), {}, item(5001, 1, 102), item(1, 60, 103)}},
		&packet.ContainerOpen{WindowID: 4, ContainerType: protocol.ContainerTypeContainer, ContainerPosition: protocol.BlockPos{1, 4, 1}, ContainerEntityUniqueID: -1},
		&packet.InventoryContent{WindowID: 4, Content: []protocol.ItemInstance{item(344, 5, 201), {}, {}}})
	last := func() protocol.StackRequestAction {
		r := lastSent[*packet.ItemStackRequest](t, sent).Requests[0]
		return r.Actions[0]
	}
	count := func(container string, slot int) int {
		p, err := s.place(slotName{container, slot})
		if err != nil {
			t.Fatal(err)
		}
		return int(s.itemAt(p).Stack.Count)
	}
	got := call[object](t, s, request{Cmd: "moveItem", Source: slotName{"inventory", 0}, Dest: slotName{"window", 1}, Count: 4})
	place, ok := last().(*protocol.PlaceStackRequestAction)
	if !ok || place.Count != 4 || place.Source.Container.ContainerID != protocol.ContainerHotBar || place.Source.StackNetworkID != 101 || place.Destination.Container.ContainerID != protocol.ContainerLevelEntity || place.Destination.Slot != 1 {
		t.Errorf("%+v", last())
	}
	if count("inventory", 0) != 6 || count("window", 1) != 4 {
		t.Error("the client shows it at once")
	}
	// The server agrees, with the numbers of the new stacks.
	id := got["request"].(int32)
	receive(t, s, &packet.ItemStackResponse{Responses: []protocol.ItemStackResponse{{Status: protocol.ItemStackResponseStatusOK, RequestID: id, ContainerInfo: []protocol.StackResponseContainerInfo{
		{Container: protocol.FullContainerName{ContainerID: protocol.ContainerLevelEntity}, SlotInfo: []protocol.StackResponseSlotInfo{{Slot: 1, HotbarSlot: 1, Count: 4, StackNetworkID: 777}}}}}}})
	if p, _ := s.place(slotName{"window", 1}); s.itemAt(p).StackNetworkID != 777 {
		t.Error("the new number", s.itemAt(p))
	}
	// Another item: both change places.
	call[object](t, s, request{Cmd: "moveItem", Source: slotName{"inventory", 2}, Dest: slotName{"window", 0}})
	if _, ok := last().(*protocol.SwapStackRequestAction); !ok || count("window", 0) != 1 || count("inventory", 2) != 5 {
		t.Errorf("a swap: %T", last())
	}
	// The server refuses, and everything is as before.
	refused := lastSent[*packet.ItemStackRequest](t, sent).Requests[0].RequestID
	receive(t, s, &packet.ItemStackResponse{Responses: []protocol.ItemStackResponse{{Status: 1, RequestID: refused}}})
	if count("window", 0) != 5 || count("inventory", 2) != 1 {
		t.Error("refused", count("window", 0), count("inventory", 2))
	}
	if rows := s.topic(t, "inventory"); at(t, rows, "requests", 1, "ok") != false || at(t, rows, "window", "type") != "container" || at(t, rows, "window", "slots", 0, "identifier") != "minecraft:stick" {
		t.Error(rows)
	}
	// Clicks, as in the game: take half, put one, and shift.
	call[object](t, s, request{Cmd: "clickSlot", Source: slotName{"inventory", 0}, Kind: "right"})
	if _, ok := last().(*protocol.TakeStackRequestAction); !ok || count("cursor", 0) != 3 || count("inventory", 0) != 3 {
		t.Errorf("half the stack: %T %d", last(), count("cursor", 0))
	}
	call[object](t, s, request{Cmd: "clickSlot", Source: slotName{"inventory", 1}, Kind: "right"})
	if count("cursor", 0) != 2 || count("inventory", 1) != 1 {
		t.Error("one item")
	}
	call[object](t, s, request{Cmd: "clickSlot", Source: slotName{"window", 0}, Shift: true})
	if count("window", 0) != 0 || count("inventory", 4) != 5 {
		t.Error("shift moves it to the other side", count("inventory", 4))
	}
	call[object](t, s, request{Cmd: "dropItem", Source: slotName{"inventory", 4}, Count: 2})
	if d, ok := last().(*protocol.DropStackRequestAction); !ok || d.Count != 2 || count("inventory", 4) != 3 {
		t.Errorf("%T", last())
	}
	for _, bad := range []request{{Cmd: "moveItem", Source: slotName{"inventory", 30}, Dest: slotName{"window", 1}}, {Cmd: "moveItem", Source: slotName{"inventory", 0}, Dest: slotName{"window", 3}},
		{Cmd: "moveItem", Source: slotName{"shelf", 0}, Dest: slotName{"window", 1}}, {Cmd: "dropItem", Source: slotName{"armor", -1}}} {
		if _, err := s.call(bad); err == nil {
			t.Error("accepted", bad.Source, bad.Dest)
		}
	}
	im := s.shot(960, 540)
	picture(t, "screen-container", im)
	call[object](t, s, request{Cmd: "closeWindow"})
	if c := lastSent[*packet.ContainerClose](t, sent); c.WindowID != 4 || s.window != nil {
		t.Error(c)
	}
}

func TestRegistriesOfTheServer(t *testing.T) {
	s, _ := joinedSession(t, nil, func(d *minecraft.GameData) {
		d.CustomBlocks = []protocol.BlockEntry{chairBlock()}
		testItems(d)
		d.Dimensions = []protocol.DimensionDefinition{{Name: "minecraft:overworld", MinimumY: -128, HeightRange: 576}}
		d.GameRules = []protocol.GameRule{{Name: "showCoordinates", Value: true}}
	})
	receive(t, s, &packet.BiomeDefinitionList{BiomeDefinitions: []protocol.BiomeDefinition{{NameIndex: 0, BiomeID: 300, Temperature: 2}}, StringList: []string{"test:moon"}},
		&packet.AvailableActorIdentifiers{SerialisedEntityIdentifiers: identifierList(t, "test:mob", "minecraft:pig")},
		&packet.SyncActorProperty{PropertyData: map[string]any{"type": "test:mob", "properties": []any{map[string]any{"name": "test:level", "type": int32(0)}}}})
	list := func(kind, name string) any {
		out, err := s.call(request{Cmd: "registry", Kind: kind, Name: name})
		if err != nil {
			t.Fatal(kind, err)
		}
		return out
	}
	if n := s.topic(t, "registry"); at(t, n, "blocks") != 1. || at(t, n, "custom_items") != 2. || at(t, n, "entities") != 2. {
		t.Error("how many of each", n)
	}
	chair := list("blocks", "test:chair")
	if at(t, chair, "states") != 8. || at(t, chair, "geometry") != "geometry.test.chair" {
		t.Error("the block", chair)
	}
	if w := list("items", "test:wand"); at(t, w, "icon") != "wand" || at(t, w, "custom") != true {
		t.Error("the item", w)
	}
	if b := list("biomes", "test:moon"); at(t, b, "id") != 300. {
		t.Error("the biome", b)
	}
	if e := list("entities", "test:mob"); at(t, e, "properties", 0, "name") != "test:level" {
		t.Error("the entity", e)
	}
	if d := list("dimensions", ""); at(t, d, "0", "min_y") != -128. || at(t, d, "0", "max_y") != 448. || at(t, d, "1", "max_y") != 128. {
		t.Error("the dimension", d)
	}
	for _, kind := range []string{"blocks", "items", "biomes", "dimensions", "entities", "commands"} {
		if got := list(kind, "test:nothing"); got != nil {
			t.Error(kind, "has", got)
		}
	}
	if _, err := s.call(request{Cmd: "registry", Kind: "shelves"}); err == nil || !strings.Contains(err.Error(), "blocks, items") {
		t.Error(err)
	}
	// A world that is deeper and higher than the usual one.
	land(s, 1)
	put(t, s, 0, -120, 0, "minecraft:stone", nil)
	put(t, s, 0, 440, 0, "minecraft:stone", nil)
	if s.names[s.block(0, -120, 0)] != "stone" || s.names[s.block(0, 440, 0)] != "stone" {
		t.Error("blocks beyond the usual heights")
	}
}

func TestBlockNumbersOfCustomBlocks(t *testing.T) {
	entries := []protocol.BlockEntry{chairBlock(), {Name: "test:plain", Properties: map[string]any{"components": map[string]any{}}}, {Name: "another:block", Properties: map[string]any{"components": map[string]any{}}}}
	problems := 0
	p := newBlockPalette(entries, func(string, ...any) { problems++ })
	seen := map[uint32]string{}
	for _, hashed := range []bool{false, true} {
		clear(seen)
		for _, name := range []string{"test:chair", "test:plain", "another:block"} {
			b := p.blocks[name]
			for i := range b.states {
				raw, ok := p.network(name, b.properties(i), hashed)
				if !ok || seen[raw] != "" {
					t.Fatal(name, i, "has the number of", seen[raw])
				}
				seen[raw] = name
				if got, ok := p.state(raw, hashed); !ok || got.name != name || got.index != i {
					t.Fatalf("hashed %t: %s %d is read as %s %d", hashed, name, i, got.name, got.index)
				}
			}
		}
		for _, name := range []string{"minecraft:stone", "minecraft:air", "minecraft:zombie_head", "minecraft:oak_stairs"} {
			raw, ok := p.network(name, full(name, nil), hashed)
			if got, known := p.state(raw, hashed); !ok || !known || got.name != name || seen[raw] != "" {
				t.Fatalf("hashed %t: %s is read as %s", hashed, name, got.name)
			}
		}
	}
	// Known hashes of the game's own states.
	if h, _ := stateHash("minecraft:stone", nil, nil); h != 2150698529 {
		t.Error("stone", h)
	}
	if h, _ := stateHash("minecraft:lever", map[string]any{"lever_direction": "down_east_west", "open_bit": uint8(0)}, nil); h != 3100008208 {
		t.Error("lever", h)
	}
	if problems != 0 {
		t.Error(problems, "problems")
	}
}

func TestDeathDimensionsAndTransfers(t *testing.T) {
	s, sent := plainsSession(t, nil, nil)
	receive(t, s, &packet.NetworkStackLatency{Timestamp: 99, NeedsResponse: true}, &packet.NetworkStackLatency{Timestamp: 98})
	if r := lastSent[*packet.NetworkStackLatency](t, sent); r.Timestamp != 99 || r.NeedsResponse {
		t.Error(r)
	}
	receive(t, s, &packet.DeathInfo{Cause: "death.attack.mob", Messages: []string{"Tester", "Zombie"}}, &packet.SetHealth{Health: 0}, &packet.Respawn{State: packet.RespawnStateSearchingForSpawn})
	state := s.state()
	if at(t, state, "session", "dead") != true || at(t, state, "session", "cause") != "death.attack.mob" || at(t, state, "session", "deaths") != 1. || !slices.Contains(state["screens"].([]string), "Death") {
		t.Error(state["session"], state["screens"])
	}
	picture(t, "screen-death", s.shot(960, 540))
	before := s.pos
	s.call(request{Cmd: "input", Move: &struct{ Forward, Strafe float32 }{1, 0}})
	s.step()
	if d := s.pos.Sub(before); math.Abs(float64(d[0]))+math.Abs(float64(d[2])) > 0 {
		t.Error("the dead do not walk")
	}
	call[any](t, s, request{Cmd: "respawn"})
	if r := lastSent[*packet.Respawn](t, sent); r.State != packet.RespawnStateClientReadyToSpawn || r.EntityRuntimeID != ownID {
		t.Error(r)
	}
	receive(t, s, &packet.Respawn{State: packet.RespawnStateReadyToSpawn, Position: vec{8, 80, 8}}, &packet.SetHealth{Health: 20})
	if a := lastSent[*packet.PlayerAction](t, sent); a.ActionType != protocol.PlayerActionRespawn || s.life.dead || s.pos != (vec{8, 80, 8}) {
		t.Error("respawned", a, s.life.dead, s.pos)
	}
	// With the rule for it, without a button.
	receive(t, s, &packet.GameRulesChanged{GameRules: []protocol.GameRule{{Name: "doimmediaterespawn", Value: true}}}, &packet.SetHealth{Health: 0})
	*sent = nil
	receive(t, s, &packet.Respawn{State: packet.RespawnStateSearchingForSpawn})
	lastSent[*packet.Respawn](t, sent)

	receive(t, s, &packet.ChangeDimension{Dimension: 1, Position: vec{1, 60, 1}, LoadingScreenID: some(uint32(6))})
	if l := lastSent[*packet.ServerBoundLoadingScreen](t, sent); l.Type != packet.LoadingScreenTypeStart || optional(l.LoadingScreenID) != 6 {
		t.Error(l)
	}
	if len(s.columns) != 0 || s.state()["dimension"] != int32(1) || s.state()["screens"].([]string)[0] != "Loading" {
		t.Error("the old world is gone")
	}
	receive(t, s, &packet.PlayerAction{ActionType: protocol.PlayerActionDimensionChangeDone})
	if a := lastSent[*packet.PlayerAction](t, sent); a.ActionType != protocol.PlayerActionDimensionChangeDone {
		t.Error(a)
	}
	land(s, 1)
	put(t, s, 1, 58, 1, "minecraft:netherrack", nil)
	s.step()
	if l := lastSent[*packet.ServerBoundLoadingScreen](t, sent); l.Type != packet.LoadingScreenTypeEnd || s.life.changing != nil {
		t.Error("the loading screen ends", l)
	}
	if err := s.receive(&packet.Transfer{Address: "example.com", Port: 19132}); err == nil || !strings.Contains(err.Error(), "only joins servers on this machine") {
		t.Error(err)
	}
	if got := at(t, s.state(), "session", "transfer", "address"); got != "example.com" {
		t.Error(got)
	}
	if err := s.receive(&packet.Transfer{Address: "127.0.0.1", Port: 19133}); err != errTransfer || s.life.transfer.address() != "127.0.0.1:19133" {
		t.Error(err, s.life.transfer)
	}
}

func identifierList(t testing.TB, names ...string) []byte {
	t.Helper()
	list := []any{}
	for i, n := range names {
		list = append(list, map[string]any{"id": n, "bid": "", "hasspawnegg": uint8(1), "rid": int32(i + 1), "summonable": uint8(1)})
	}
	data, err := nbt.MarshalEncoding(map[string]any{"idlist": list}, nbt.NetworkLittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
