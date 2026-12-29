package engine

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/client"
	"azaleajs/internal/core"
	"azaleajs/internal/item"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/nbt"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
	"azaleajs/internal/registry/data"
)

const testBot js.BotID = 1

func newTestConverter() *Converter {
	return NewConverter(testBot, "bot", nil, NewStats(), time.Now())
}

func tickCounters(messages []js.BotMsg) []*atomic.Uint32 {
	var out []*atomic.Uint32
	for _, message := range messages {
		if tick, ok := message.(js.Tick); ok {
			out = append(out, tick.Ticks)
		}
	}
	return out
}

func TestTicksNotYetTakenFoldIntoTheQueuedOne(t *testing.T) {
	converter := newTestConverter()
	first := tickCounters(converter.Convert(client.TickEvent{}))
	if len(first) != 1 {
		t.Fatalf("first tick: %d Tick messages", len(first))
	}
	if taken := first[0].Swap(0); taken != 1 {
		t.Fatalf("first tick counted %d", taken)
	}
	second := tickCounters(converter.Convert(client.TickEvent{}))
	if len(second) != 1 {
		t.Fatalf("taken, so the next tick is a message again: got %d", len(second))
	}
	if len(tickCounters(converter.Convert(client.TickEvent{}))) != 0 {
		t.Fatal("a queued tick got a second message")
	}
	if len(tickCounters(converter.Convert(client.TickEvent{}))) != 0 {
		t.Fatal("a queued tick got a third message")
	}
	if taken := second[0].Swap(0); taken != 3 {
		t.Fatalf("folded ticks: %d", taken)
	}
	if ticks := converter.stats.Ticks.Load(); ticks != 4 {
		t.Fatalf("every tick is still counted: %d", ticks)
	}
}

func describeMessages(messages []js.BotMsg) string {
	lines := make([]string, len(messages))
	for index, message := range messages {
		switch typed := message.(type) {
		case js.Event:
			lines[index] = typed.Name + " " + jsonv.Marshal(typed.Data)
		case js.PositionedSound:
			lines[index] = "sound " + jsonv.Marshal(jsonv.Obj(
				"name", typed.Name, "position", vec3JSON(float64(typed.X)/8, float64(typed.Y)/8, float64(typed.Z)/8),
				"volume", f32JSON(typed.Volume), "pitch", f32JSON(typed.Pitch)))
		case js.BlockUpdates:
			lines[index] = "blocks " + fmt.Sprint(typed.Blocks)
		case js.Tick:
			lines[index] = "tick"
		case js.Ended:
			lines[index] = "ended " + typed.Reason
		default:
			lines[index] = "?"
		}
	}
	return strings.Join(lines, "\n")
}

func packetEvent(p game.ClientboundPacket) client.PacketEvent {
	return client.PacketEvent{Packet: p}
}

func mustRegistry[T any](value T, ok bool) T {
	if !ok {
		panic("unknown registry name")
	}
	return value
}

var testUUID = core.UUID{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}

const testUUIDText = "00010203-0405-0607-0809-0a0b0c0d0e0f"

func pointerTo[T any](value T) *T {
	return &value
}

type convertCase struct {
	name  string
	event client.Event
	want  string
}

func runCases(t *testing.T, cases []convertCase) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := describeMessages(newTestConverter().Convert(test.event))
			if got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestConvertEntityAndWorldPackets(t *testing.T) {
	hurt := mustRegistry(registry.SoundEventByName("entity.player.hurt"))
	runCases(t, []convertCase{
		{"set health", packetEvent(&game.ClientboundSetHealth{Health: 20, Food: 18, Saturation: 0.1}),
			`setHealth {"health":20.0,"food":18,"saturation":0.10000000149011612}`},
		{"add entity", packetEvent(&game.ClientboundAddEntity{
			EntityID: 42, UUID: testUUID, EntityType: mustRegistry(registry.EntityKindByName("zombie")),
			Position: core.Vec3{X: 1.5, Y: 64, Z: -2.25}, Data: 7,
		}), `addEntity {"id":42,"uuid":"` + testUUIDText + `","kind":"zombie","category":"hostile","position":{"x":1.5,"y":64.0,"z":-2.25},"data":7}`},
		{"remove entities", packetEvent(&game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{1, -2}}),
			`removeEntities {"ids":[1,-2]}`},
		{"remove no entities", packetEvent(&game.ClientboundRemoveEntities{}), `removeEntities {"ids":[]}`},
		{"hurt animation", packetEvent(&game.ClientboundHurtAnimation{EntityID: 5, Yaw: 3}), `hurtAnimation {"id":5,"sourceId":null}`},
		{"damage event", packetEvent(&game.ClientboundDamageEvent{
			EntityID: 5, SourceTypeID: 3, SourceCauseID: core.SomeEntityID(9), SourcePosition: &core.Vec3{X: 1, Y: 2, Z: 3},
		}), `damageEvent {"id":5,"sourceId":9,"sourcePosition":{"x":1.0,"y":2.0,"z":3.0},"typeId":3}`},
		{"damage event without source", packetEvent(&game.ClientboundDamageEvent{EntityID: 5}),
			`damageEvent {"id":5,"sourceId":null,"sourcePosition":null,"typeId":0}`},
		{"swing", packetEvent(&game.ClientboundAnimate{EntityID: 3, Action: game.AnimationActionSwingOffHand}),
			`animate {"id":3,"action":"SwingOffHand"}`},
		{"other animations are dropped", packetEvent(&game.ClientboundAnimate{EntityID: 3, Action: game.AnimationActionCriticalHit}), ``},
		{"sound", packetEvent(&game.ClientboundSound{
			Sound: registry.ReferenceHolder[registry.SoundEvent, core.CustomSound](hurt), X: 12, Y: -8, Z: 4, Volume: 1, Pitch: 0.5,
		}), `sound {"name":"entity.player.hurt","position":{"x":1.5,"y":-1.0,"z":0.5},"volume":1.0,"pitch":0.5}`},
		{"custom sound", packetEvent(&game.ClientboundSound{
			Sound:  registry.DirectHolder[registry.SoundEvent](core.CustomSound{SoundID: core.NewIdentifier("custom:boom"), Range: pointerTo(float32(16))}),
			Volume: 2, Pitch: 1,
		}), `sound {"name":"CustomSound { sound_id: custom:boom, range: Some(16.0) }","position":{"x":0.0,"y":0.0,"z":0.0},"volume":2.0,"pitch":1.0}`},
		{"entity sound", packetEvent(&game.ClientboundSoundEntity{
			Sound:    registry.DirectHolder[registry.SoundEvent](core.CustomSound{SoundID: core.NewIdentifier("boom")}),
			EntityID: 4, Volume: 1, Pitch: 1,
		}), `sound {"name":"CustomSound { sound_id: minecraft:boom, range: None }","entityId":4,"position":null,"volume":1.0,"pitch":1.0}`},
		{"block update", packetEvent(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: 1, Y: -2, Z: 3}, BlockState: block.State(1)}),
			`blocks [1 -2 3 1]`},
		{"section blocks update", packetEvent(&game.ClientboundSectionBlocksUpdate{
			SectionPos: core.ChunkSectionPos{X: -1, Y: 4, Z: 2},
			States: []game.BlockStateWithPosition{
				{Pos: core.ChunkSectionBlockPos{X: 1, Y: 2, Z: 3}, State: block.State(10)},
				{Pos: core.ChunkSectionBlockPos{X: 15}, State: block.State(0)},
			},
		}), `blocks [-15 66 35 10 -1 64 32 0]`},
		{"open sign editor", packetEvent(&game.ClientboundOpenSignEditor{Pos: core.BlockPos{X: 1, Y: -2, Z: 3}, IsFrontText: true}),
			`openSignEditor {"position":{"x":1,"y":-2,"z":3},"front":true}`},
		{"set time without clocks", packetEvent(&game.ClientboundSetTime{GameTime: 100}),
			`setTime {"gameTime":100,"dayTime":null,"dayRate":null}`},
		{"set time takes the first clock when none is known as the overworld's", packetEvent(&game.ClientboundSetTime{GameTime: 100, ClockUpdates: []buf.Pair[data.WorldClock, game.ClockState]{
			{Key: 1, Value: game.ClockState{TotalTicks: 6000, Rate: 1}},
			{Key: 0, Value: game.ClockState{TotalTicks: 99, Rate: 2}},
		}}), `setTime {"gameTime":100,"dayTime":6000,"dayRate":1.0}`},
		{"game event", packetEvent(&game.ClientboundGameEvent{Event: game.EventTypeChangeGameMode, Param: 1}),
			`gameEvent {"event":"ChangeGameMode","param":1.0}`},
		{"set experience", packetEvent(&game.ClientboundSetExperience{ExperienceProgress: 0.5, ExperienceLevel: 3, TotalExperience: 40}),
			`setExperience {"progress":0.5,"level":3,"points":40}`},
		{"take item entity", packetEvent(&game.ClientboundTakeItemEntity{ItemID: 10, PlayerID: 2, Amount: 1}),
			`takeItemEntity {"collectorId":2,"collectedId":10,"amount":1}`},
		{"respawn", packetEvent(&game.ClientboundRespawn{}), `respawn null`},
		{"resource pack push", packetEvent(&game.ClientboundResourcePackPush{}), `resourcePackPush null`},
		{"pong is only measured", packetEvent(&game.ClientboundPongResponse{Time: 1}), ``},
		{"undecoded packet", client.PacketEvent{ID: 3}, ``},
	})
}

func TestConvertInventoryPackets(t *testing.T) {
	emerald := mustRegistry(registry.ItemKindByName("emerald"))
	bread := mustRegistry(registry.ItemKindByName("bread"))
	runCases(t, []convertCase{
		{"open screen", packetEvent(&game.ClientboundOpenScreen{ContainerID: 2, MenuType: mustRegistry(registry.MenuKindByName("generic_9x3")), Title: chat.Text("Chest")}),
			`openScreen {"id":2,"type":"generic_9x3","title":"Chest","titleJson":"Chest"}`},
		{"container close", packetEvent(&game.ClientboundContainerClose{ContainerID: 2}), `containerClose {"id":2}`},
		{"container set content", packetEvent(&game.ClientboundContainerSetContent{ContainerID: 1, Items: make([]item.ItemStack, 3)}),
			`containerSetContent {"id":1,"count":3}`},
		{"container set slot", packetEvent(&game.ClientboundContainerSetSlot{ContainerID: -1, Slot: 5}), `containerSetSlot {"id":-1,"slot":5}`},
		{"set cursor item", packetEvent(&game.ClientboundSetCursorItem{}), `setCursorItem null`},
		{"set player inventory", packetEvent(&game.ClientboundSetPlayerInventory{Slot: 4}), `setPlayerInventory {"slot":4}`},
		{"block changed ack", packetEvent(&game.ClientboundBlockChangedAck{Seq: 9}), `blockChangedAck {"seq":9}`},
		{"set held slot", packetEvent(&game.ClientboundSetHeldSlot{Slot: 3}), `setHeldSlot {"slot":3}`},
		{"container set data is a short", packetEvent(&game.ClientboundContainerSetData{ContainerID: 1, Property: 2, Value: 65535}),
			`containerSetData {"id":1,"property":2,"value":-1}`},
		{"merchant offers", packetEvent(&game.ClientboundMerchantOffers{
			ContainerID: 3,
			Offers: []game.MerchantOffer{
				{BaseCostA: game.ItemCost{Item: emerald, Count: 2}, Result: item.ItemStack{Kind: bread, Count: 6},
					Uses: 1, MaxUses: 12, XP: 2, SpecialPriceDiff: -1, PriceMultiplier: 0.05},
				{BaseCostA: game.ItemCost{Item: bread, Count: 1}, CostB: &game.ItemCost{Item: emerald, Count: 3}, OutOfStock: true,
					PriceMultiplier: 0.2, Demand: 4},
			},
			VillagerLevel: 2, VillagerXP: 10, ShowProgress: true,
		}), `merchantOffers {"id":3,"offers":[` +
			`{"costA":{"item":"emerald","count":2},"costB":null,"result":{"item":"bread","count":6},"outOfStock":false,"uses":1,"maxUses":12,"xp":2,"specialPriceDiff":-1,"priceMultiplier":0.05000000074505806,"demand":0},` +
			`{"costA":{"item":"bread","count":1},"costB":{"item":"emerald","count":3},"result":null,"outOfStock":true,"uses":0,"maxUses":0,"xp":0,"specialPriceDiff":0,"priceMultiplier":0.20000000298023224,"demand":4}` +
			`],"level":2,"xp":10,"showProgress":true,"canRestock":false}`},
	})
}

func TestConvertTextPackets(t *testing.T) {
	zero := "00000000-0000-0000-0000-000000000000"
	runCases(t, []convertCase{
		{"title", packetEvent(&game.ClientboundSetTitleText{Text: chat.Text("Hi")}), `setTitleText {"text":"Hi","json":"Hi"}`},
		{"subtitle", packetEvent(&game.ClientboundSetSubtitleText{Text: chat.Text("Sub")}), `setSubtitleText {"text":"Sub","json":"Sub"}`},
		{"action bar", packetEvent(&game.ClientboundSetActionBarText{Text: chat.Text("Bar")}), `setActionBarText {"text":"Bar","json":"Bar"}`},
		{"clear titles", packetEvent(&game.ClientboundClearTitles{}), `clearTitles null`},
		{"tab list", packetEvent(&game.ClientboundTabList{Header: chat.Text("H"), Footer: chat.Text("F")}), `tabList {"header":"H","footer":"F"}`},
		{"boss add", packetEvent(&game.ClientboundBossEvent{Operation: game.BossEventOperationAdd{Value: game.BossEventAdd{
			Name: chat.Text("Boss"), Progress: 0.5, Style: game.BossBarStyle{Color: game.BossBarColorPurple},
		}}}), `bossEvent {"op":"add","id":"` + zero + `","title":"Boss","progress":0.5,"color":"purple"}`},
		{"boss remove", packetEvent(&game.ClientboundBossEvent{UUID: testUUID, Operation: game.BossEventOperationRemove{}}),
			`bossEvent {"op":"remove","id":"` + testUUIDText + `"}`},
		{"boss progress", packetEvent(&game.ClientboundBossEvent{Operation: game.BossEventOperationUpdateProgress{Value: 0.25}}),
			`bossEvent {"op":"progress","id":"` + zero + `","progress":0.25}`},
		{"boss name", packetEvent(&game.ClientboundBossEvent{Operation: game.BossEventOperationUpdateName{Value: chat.Text("X")}}),
			`bossEvent {"op":"name","id":"` + zero + `","title":"X"}`},
		{"boss style", packetEvent(&game.ClientboundBossEvent{Operation: game.BossEventOperationUpdateStyle{Value: game.BossBarStyle{Color: game.BossBarColorPink}}}),
			`bossEvent {"op":"style","id":"` + zero + `","color":"pink"}`},
		{"boss properties", packetEvent(&game.ClientboundBossEvent{Operation: game.BossEventOperationUpdateProperties{}}),
			`bossEvent {"op":"properties","id":"` + zero + `"}`},
		{"objective add", packetEvent(&game.ClientboundSetObjective{ObjectiveName: "kills", Method: game.ObjectiveMethodAdd{DisplayName: chat.Text("Kills")}}),
			`setObjective {"op":"set","name":"kills","title":"Kills","numberFormat":null}`},
		{"objective change", packetEvent(&game.ClientboundSetObjective{ObjectiveName: "kills", Method: game.ObjectiveMethodChange{
			DisplayName: chat.Text("K"), NumberFormat: common.NumberFormatFixed{Value: chat.Text("x")},
		}}), `setObjective {"op":"set","name":"kills","title":"K","numberFormat":{"type":"fixed","text":"x"}}`},
		{"objective blank", packetEvent(&game.ClientboundSetObjective{ObjectiveName: "o", Method: game.ObjectiveMethodAdd{
			DisplayName: chat.Text("O"), NumberFormat: common.NumberFormatBlank{},
		}}), `setObjective {"op":"set","name":"o","title":"O","numberFormat":{"type":"blank"}}`},
		{"objective styled", packetEvent(&game.ClientboundSetObjective{ObjectiveName: "o", Method: game.ObjectiveMethodAdd{
			DisplayName: chat.Text("O"), NumberFormat: common.NumberFormatStyled{},
		}}), `setObjective {"op":"set","name":"o","title":"O","numberFormat":{"type":"styled"}}`},
		{"objective remove", packetEvent(&game.ClientboundSetObjective{ObjectiveName: "kills", Method: game.ObjectiveMethodRemove{}}),
			`setObjective {"op":"remove","name":"kills"}`},
		{"display objective", packetEvent(&game.ClientboundSetDisplayObjective{Slot: game.DisplaySlotTeamDarkBlue, ObjectiveName: "kills"}),
			`setDisplayObjective {"slot":"teamdarkblue","name":"kills"}`},
		{"score as i32", packetEvent(&game.ClientboundSetScore{Owner: "Bob", ObjectiveName: "kills", Score: 0xFFFFFFFF}),
			`setScore {"owner":"Bob","objective":"kills","value":-1,"display":null,"numberFormat":null}`},
		{"score with display", packetEvent(&game.ClientboundSetScore{Owner: "Bob", ObjectiveName: "kills", Score: 3, Display: chat.Text("three")}),
			`setScore {"owner":"Bob","objective":"kills","value":3,"display":"three","numberFormat":null}`},
		{"reset score", packetEvent(&game.ClientboundResetScore{Owner: "Bob"}), `resetScore {"owner":"Bob","objective":null}`},
		{"reset one score", packetEvent(&game.ClientboundResetScore{Owner: "Bob", ObjectiveName: pointerTo("kills")}), `resetScore {"owner":"Bob","objective":"kills"}`},
		{"team add", packetEvent(&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodAdd{
			Parameters: game.TeamParameters{DisplayName: chat.Text("Red Team"), PlayerPrefix: chat.Text("[R] "), PlayerSuffix: chat.Text(""), Color: pointerTo(chat.DarkRed)},
			Players:    []string{"a", "b"},
		}}), `setPlayerTeam {"op":"add","team":"red","params":{"displayName":"Red Team","prefix":"[R] ","suffix":"","color":"darkred"},"players":["a","b"]}`},
		{"team change", packetEvent(&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodChange{
			Value: game.TeamParameters{DisplayName: chat.Text("R"), PlayerPrefix: chat.Text(""), PlayerSuffix: chat.Text("!")},
		}}), `setPlayerTeam {"op":"change","team":"red","params":{"displayName":"R","prefix":"","suffix":"!","color":null}}`},
		{"team remove", packetEvent(&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodRemove{}}), `setPlayerTeam {"op":"remove","team":"red"}`},
		{"team join", packetEvent(&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodJoin{Value: []string{"c"}}}),
			`setPlayerTeam {"op":"join","team":"red","players":["c"]}`},
		{"team leave", packetEvent(&game.ClientboundSetPlayerTeam{Name: "red", Method: game.TeamMethodLeave{}}),
			`setPlayerTeam {"op":"leave","team":"red","players":[]}`},
		{"command suggestions are sorted", packetEvent(&game.ClientboundCommandSuggestions{RequestID: 7, Suggestions: game.Suggestions{
			Suggestions: []game.Suggestion{{Text: "zeta"}, {Text: "beta"}, {Text: "Alpha"}},
		}}), `commandSuggestions {"id":7,"matches":["Alpha","beta","zeta"]}`},
	})
}

func TestConvertDialogs(t *testing.T) {
	notice := &nbt.Compound{
		{Name: "type", Value: nbt.String("minecraft:notice")},
		{Name: "n", Value: nbt.Int(5)},
		{Name: "f", Value: nbt.Float(0.5)},
		{Name: "bytes", Value: nbt.ByteArray{0, 255}},
		{Name: "list", Value: nbt.List{ElementID: nbt.LongID, Elements: []nbt.Tag{nbt.Long(-1)}}},
		{Name: "n", Value: nbt.Short(6)},
	}
	runCases(t, []convertCase{
		{"reference", packetEvent(&game.ClientboundShowDialog{Dialog: common.DataHolder[data.Dialog, *nbt.Compound]{Reference: 3}}),
			`showDialog {"registry":"Dialog { id: 3 }"}`},
		{"direct", packetEvent(&game.ClientboundShowDialog{Dialog: common.DataHolder[data.Dialog, *nbt.Compound]{Direct: &notice}}),
			`showDialog {"data":{"type":"minecraft:notice","n":6,"f":0.5,"bytes":[0,255],"list":[-1]}}`},
		{"direct without root", packetEvent(&game.ClientboundShowDialog{Dialog: common.DataHolder[data.Dialog, *nbt.Compound]{Direct: pointerTo[*nbt.Compound](nil)}}),
			`showDialog {"data":null}`},
		{"clear", packetEvent(&game.ClientboundClearDialog{}), `clearDialog null`},
	})
}

func TestConvertCommands(t *testing.T) {
	askServer := core.NewIdentifier("minecraft:ask_server")
	commands := &game.ClientboundCommands{
		Entries: []game.BrigadierNodeStub{
			{Children: []uint32{1, 2}, NodeType: game.NodeTypeRoot{}},
			{IsExecutable: true, Children: []uint32{3}, NodeType: game.NodeTypeLiteral{Name: "tp"}},
			{RedirectNode: pointerTo(uint32(1)), NodeType: game.NodeTypeLiteral{Name: "teleport"}},
			{IsExecutable: true, NodeType: game.NodeTypeArgument{Name: "count", Parser: game.BrigadierParserInteger{Value: game.BrigadierNumber[int32]{Min: pointerTo(int32(1))}}}},
			{NodeType: game.NodeTypeArgument{Name: "pos", Parser: game.BrigadierParserBlockPos{}, SuggestionsType: &askServer}},
		},
	}
	want := `commands {"entries":[` +
		`{"nodeType":"root","isExecutable":false,"children":[1,2],"redirectNode":null},` +
		`{"nodeType":"literal","name":"tp","isExecutable":true,"children":[3],"redirectNode":null},` +
		`{"nodeType":"literal","name":"teleport","isExecutable":false,"children":[],"redirectNode":1},` +
		`{"parser":"brigadier:integer","min":1,"max":null,"nodeType":"argument","name":"count","suggestionsType":null,"isExecutable":true,"children":[],"redirectNode":null},` +
		`{"parser":"minecraft:block_pos","nodeType":"argument","name":"pos","suggestionsType":"minecraft:ask_server","isExecutable":false,"children":[],"redirectNode":null}` +
		`],"rootIndex":0}`
	runCases(t, []convertCase{{"tree", packetEvent(commands), want}})

	parsers := []struct {
		parser game.BrigadierParser
		want   string
	}{
		{game.BrigadierParserBool{}, `{"parser":"brigadier:bool"}`},
		{game.BrigadierParserFloat{Value: game.BrigadierNumber[float32]{Min: pointerTo(float32(0.1))}}, `{"parser":"brigadier:float","min":0.10000000149011612,"max":null}`},
		{game.BrigadierParserDouble{Value: game.BrigadierNumber[float64]{Max: pointerTo(2.5)}}, `{"parser":"brigadier:double","min":null,"max":2.5}`},
		{game.BrigadierParserLong{Value: game.BrigadierNumber[int64]{Min: pointerTo(int64(-5)), Max: pointerTo(int64(1) << 40)}}, `{"parser":"brigadier:long","min":-5,"max":1099511627776}`},
		{game.BrigadierParserString{Value: game.BrigadierStringSingleWord}, `{"parser":"brigadier:string","stringKind":"single_word"}`},
		{game.BrigadierParserString{Value: game.BrigadierStringQuotablePhrase}, `{"parser":"brigadier:string","stringKind":"quotable_phrase"}`},
		{game.BrigadierParserString{Value: game.BrigadierStringGreedyPhrase}, `{"parser":"brigadier:string","stringKind":"greedy_phrase"}`},
		{game.BrigadierParserEntity{Value: game.EntityParser{Single: true}}, `{"parser":"minecraft:entity"}`},
		{game.BrigadierParserGameProfile{}, `{"parser":"minecraft:game_profile"}`},
		{game.BrigadierParserVec3{}, `{"parser":"minecraft:vec3"}`},
		{game.BrigadierParserNbtCompoundTag{}, `{"parser":"minecraft:nbt_compound_tag"}`},
		{game.BrigadierParserScoreHolder{AllowsMultiple: true}, `{"parser":"minecraft:score_holder"}`},
		{game.BrigadierParserTime{Value: game.BrigadierNumber[int32]{Min: pointerTo(int32(1))}}, `{"parser":"minecraft:time"}`},
		{game.BrigadierParserResourceOrTag{RegistryKey: core.NewIdentifier("item")}, `{"parser":"minecraft:resource_or_tag"}`},
		{game.BrigadierParserUUID{}, `{"parser":"minecraft:uuid"}`},
	}
	for _, test := range parsers {
		if got := jsonv.Marshal(parserJSON(test.parser)); got != test.want {
			t.Errorf("%T: got %s want %s", test.parser, got, test.want)
		}
	}
}

func TestConvertProgressPackets(t *testing.T) {
	advancements := &game.ClientboundUpdateAdvancements{
		ShouldReset: true,
		Added: []game.PositionedAdvancement{
			{Advancement: game.AdvancementHolder{ID: core.NewIdentifier("story/mine_stone"), Value: game.Advancement{
				ParentID: pointerTo(core.NewIdentifier("minecraft:story/root")),
				Display: &game.DisplayInfo{
					Title: chat.Text("Stone Age"), Description: chat.Text("Mine stone"),
					Icon:  item.ItemStackTemplate{Kind: mustRegistry(registry.ItemKindByName("wooden_pickaxe")), Count: 1},
					Frame: game.FrameTypeChallenge, Hidden: true,
				},
				Requirements: [][]string{{"a"}, {"b", "c"}},
			}}},
			{Advancement: game.AdvancementHolder{ID: core.NewIdentifier("custom:x")}},
		},
		Removed: []core.Identifier{core.NewIdentifier("old")},
		Progress: []buf.Pair[core.Identifier, []buf.Pair[string, game.CriterionProgress]]{
			{Key: core.NewIdentifier("story/mine_stone"), Value: []buf.Pair[string, game.CriterionProgress]{
				{Key: "z", Value: game.CriterionProgress{Date: pointerTo(uint64(5))}},
				{Key: "a", Value: game.CriterionProgress{}},
			}},
			{Key: core.NewIdentifier("custom:x")},
		},
	}
	stone := mustRegistry(registry.BlockKindByName("stone"))
	dirt := mustRegistry(registry.BlockKindByName("dirt"))
	stats := &game.ClientboundAwardStats{Stats: []buf.Pair[game.Stat, int32]{
		{Key: game.StatCustom{Value: mustRegistry(registry.CustomStatByName("jump"))}, Value: 5},
		{Key: game.StatMined{Value: stone}, Value: 2},
		{Key: game.StatKilled{Value: mustRegistry(registry.EntityKindByName("zombie"))}, Value: 1},
		{Key: game.StatMined{Value: dirt}, Value: 3},
		{Key: game.StatMined{Value: stone}, Value: 4},
	}}
	runCases(t, []convertCase{
		{"advancements", packetEvent(advancements), `updateAdvancements {"reset":true,"added":[` +
			`{"id":"story/mine_stone","parent":"story/root","title":"Stone Age","description":"Mine stone","icon":"wooden_pickaxe","frame":"challenge","hidden":true,"requirements":[["a"],["b","c"]]},` +
			`{"id":"custom:x","parent":null,"title":null,"description":null,"icon":null,"frame":null,"hidden":false,"requirements":[]}` +
			`],"removed":["old"],"progress":{"story/mine_stone":{"a":null,"z":5},"custom:x":{}}}`},
		{"stats", packetEvent(stats), `awardStats {"stats":[` +
			`{"type":"custom","key":"jump","value":5},{"type":"killed","key":"zombie","value":1},` +
			`{"type":"mined","key":"dirt","value":3},{"type":"mined","key":"stone","value":4}]}`},
	})
}

func TestConvertChat(t *testing.T) {
	disguised := &game.ClientboundDisguisedChat{Message: chat.Text("hi"), ChatType: game.ChatTypeBound{Name: chat.Text("Bob")}}
	runCases(t, []convertCase{
		{"system", client.ChatEvent{Packet: client.ChatPacket{System: &game.ClientboundSystemChat{Content: chat.Text("<Bob> hello")}}},
			`chat {"message":"<Bob> hello","json":"<Bob> hello","kind":"system","overlay":false,"sender":"Bob","content":"hello","whisper":false}`},
		{"overlay", client.ChatEvent{Packet: client.ChatPacket{System: &game.ClientboundSystemChat{Content: chat.Text("<Bob> x"), Overlay: true}}},
			`chat {"message":"<Bob> x","json":"<Bob> x","kind":"system","overlay":true,"sender":null,"content":"<Bob> x","whisper":false}`},
		{"whisper", client.ChatEvent{Packet: client.ChatPacket{System: &game.ClientboundSystemChat{Content: chat.Text("Bob whispers: psst")}}},
			`chat {"message":"Bob whispers: psst","json":"Bob whispers: psst","kind":"system","overlay":false,"sender":"Bob","content":"psst","whisper":true}`},
		{"disguised", client.ChatEvent{Packet: client.ChatPacket{Disguised: disguised}},
			`chat {"message":"<Bob> hi","json":{"translate":"chat.type.text","with":["Bob","hi"]},"kind":"disguised","overlay":false,"sender":"Bob","content":"hi","whisper":false}`},
	})
}

func TestConvertPlayers(t *testing.T) {
	info := client.PlayerInfo{Profile: auth.GameProfile{Name: "Bob"}, UUID: testUUID, GameMode: core.Creative, Latency: 42}
	named := info
	named.GameMode = core.Spectator
	named.DisplayName = chat.Text("Bobby")
	runCases(t, []convertCase{
		{"add", client.AddPlayerEvent{Info: info},
			`addPlayer {"uuid":"` + testUUIDText + `","username":"Bob","gamemode":"creative","ping":42,"displayName":null}`},
		{"update", client.UpdatePlayerEvent{Info: named},
			`updatePlayer {"uuid":"` + testUUIDText + `","username":"Bob","gamemode":"spectator","ping":42,"displayName":"Bobby"}`},
		{"remove", client.RemovePlayerEvent{Info: info},
			`removePlayer {"uuid":"` + testUUIDText + `","username":"Bob","gamemode":"creative","ping":42,"displayName":null}`},
		{"chunk", client.ReceiveChunkEvent{Pos: core.ChunkPos{X: -3, Z: 4}}, `receiveChunk {"x":-3,"z":4}`},
		{"keep alive", client.KeepAliveEvent{ID: 1}, ``},
	})
}

func TestLifecycle(t *testing.T) {
	converter := newTestConverter()
	stats := converter.stats
	stats.Configuring.Insert(uint64(testBot))
	if got := describeMessages(converter.Convert(client.InitEvent{})); got != "" {
		t.Fatalf("init: %q", got)
	}
	if stats.Configuring.Contains(uint64(testBot)) {
		t.Fatal("init leaves the configuring set")
	}
	if got := describeMessages(converter.Convert(client.LoginEvent{})); got != "login null" {
		t.Fatalf("login: %q", got)
	}
	for range 2 {
		if got := describeMessages(converter.Convert(client.SpawnEvent{})); got != "spawn null" {
			t.Fatalf("spawn: %q", got)
		}
	}
	if stats.Logins.Load() != 1 || stats.Sessions.Load() != 1 || stats.Online.Load() != 1 {
		t.Fatalf("logins %d sessions %d online %d", stats.Logins.Load(), stats.Sessions.Load(), stats.Online.Load())
	}

	steps := []struct {
		event client.Event
		want  string
	}{
		{client.DeathEvent{}, `death {"message":""}`},
		{client.DeathEvent{Packet: &game.ClientboundPlayerCombatKill{Message: chat.Text("again")}}, ``},
		{packetEvent(&game.ClientboundSetHealth{Health: 0}), `setHealth {"health":0.0,"food":0,"saturation":0.0}`},
		{client.DeathEvent{}, ``},
		{packetEvent(&game.ClientboundSetHealth{Health: 20}), `setHealth {"health":20.0,"food":0,"saturation":0.0}`},
		{client.DeathEvent{Packet: &game.ClientboundPlayerCombatKill{Message: chat.Text("slain")}}, `death {"message":"slain"}`},
		{packetEvent(&game.ClientboundRespawn{}), `respawn null`},
		{client.DeathEvent{}, `death {"message":""}`},
	}
	for index, step := range steps {
		if got := describeMessages(converter.Convert(step.event)); got != step.want {
			t.Fatalf("step %d: got %q want %q", index, got, step.want)
		}
	}
	if stats.Deaths.Load() != 3 {
		t.Fatalf("deaths %d", stats.Deaths.Load())
	}
	if stats.Packets.Load() != 3 {
		t.Fatalf("packets %d", stats.Packets.Load())
	}

	stats.Quitting.Insert(uint64(testBot))
	got := describeMessages(converter.Convert(client.DisconnectEvent{Reason: chat.Text("Server closed")}))
	want := `disconnect {"reason":"Server closed","json":"Server closed","kicked":true}` + "\nended kicked: Server closed"
	if got != want {
		t.Fatalf("kick: got\n%s\nwant\n%s", got, want)
	}
	if stats.Kicks.Load() != 1 || stats.Disconnects.Load() != 1 || stats.Lost.Load() != 0 {
		t.Fatalf("kicks %d disconnects %d lost %d", stats.Kicks.Load(), stats.Disconnects.Load(), stats.Lost.Load())
	}
	if stats.Quitting.Contains(uint64(testBot)) {
		t.Fatal("a disconnect takes the bot out of quitting")
	}
	converter.Finish()
	converter.Finish()
	if stats.Online.Load() != 0 {
		t.Fatalf("online after finish: %d", stats.Online.Load())
	}
}

func TestDisconnectWithoutReasonIsLost(t *testing.T) {
	converter := newTestConverter()
	got := describeMessages(converter.Convert(client.DisconnectEvent{}))
	want := `disconnect {"reason":"disconnected","json":null,"kicked":false}` + "\nended disconnected"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if converter.stats.Lost.Load() != 1 || converter.stats.Kicks.Load() != 0 {
		t.Fatalf("lost %d kicks %d", converter.stats.Lost.Load(), converter.stats.Kicks.Load())
	}
}

func TestConnectionFailed(t *testing.T) {
	converter := newTestConverter()
	got := describeMessages(converter.Convert(client.ConnectionFailedEvent{Err: errors.New("boom")}))
	want := `error {"message":"connection failed: boom"}` + "\nended connection failed: boom"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if converter.stats.Errors.Load() != 1 {
		t.Fatalf("errors %d", converter.stats.Errors.Load())
	}
}

func TestSetTimeMeasuresGameTicks(t *testing.T) {
	converter := newTestConverter()
	converter.stats.Sprinting.Store(true)
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 100}))
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 120}))
	converter.Convert(packetEvent(&game.ClientboundSetTime{GameTime: 110}))
	if ticks := converter.stats.GameTicks.Load(); ticks != 20 {
		t.Fatalf("game ticks %d", ticks)
	}
	if first, last := converter.stats.GameTimeFirst.Load(), converter.stats.GameTimeLast.Load(); first != 100 || last != 120 {
		t.Fatalf("first %d last %d", first, last)
	}
}

// A data pack's clocks can come before the overworld's in the registry, and a packet lists the ones that changed in any
// order.
func TestSetTimeReadsTheOverworldsClock(t *testing.T) {
	e := StartSimulated()
	defer e.Close()
	bot, _ := joinSim(t, e, "sim_clock", 0, 0)
	registries := bot.Client.World().Registries().Clone()
	registries.WorldClock = data.RegistryType[struct{}]{}
	for _, clock := range []string{"custom:moon", "minecraft:overworld", "minecraft:the_end"} {
		registries.WorldClock.Insert(core.NewIdentifier(clock), struct{}{})
	}
	bot.Client.World().SetRegistries(registries)

	type update = buf.Pair[data.WorldClock, game.ClockState]
	moon := update{Key: 0, Value: game.ClockState{TotalTicks: 500, Rate: 1}}
	overworld := update{Key: 1, Value: game.ClockState{TotalTicks: 6000, Rate: 2}}
	end := update{Key: 2, Value: game.ClockState{TotalTicks: 18000, Rate: 1}}
	converter := NewConverter(testBot, "bot", bot.Client, NewStats(), time.Now())
	for _, test := range []struct {
		clocks []update
		want   string
	}{
		{[]update{end, moon, overworld}, `{"gameTime":100,"dayTime":6000,"dayRate":2.0}`},
		{[]update{overworld, end}, `{"gameTime":100,"dayTime":6000,"dayRate":2.0}`},
		{[]update{end, moon}, `{"gameTime":100,"dayTime":null,"dayRate":null}`},
	} {
		if got := jsonv.Marshal(converter.setTime(&game.ClientboundSetTime{GameTime: 100, ClockUpdates: test.clocks})); got != test.want {
			t.Errorf("clocks %v: got %s, want %s", test.clocks, got, test.want)
		}
	}
}

func TestHelpers(t *testing.T) {
	if TextOf(nil) != "" || ComponentJSON(nil) != nil || NBTJSON(nil) != nil {
		t.Fatal("nil text, component or root is not empty")
	}
	if got := jsonv.Marshal(Vec3JSON(core.Vec3{X: 1, Y: 0.5, Z: -1e20})); got != `{"x":1.0,"y":0.5,"z":-1e20}` {
		t.Fatalf("vec3 %s", got)
	}
	root := JSONToNBT(jsonv.Obj("a", jsonv.Int(1), "b", "x", "c", jsonv.Float(1.5)))
	want := nbt.Compound{{Name: "a", Value: nbt.Int(1)}, {Name: "b", Value: nbt.String("x")}, {Name: "c", Value: nbt.Float(1.5)}}
	if !reflect.DeepEqual(root, want) {
		t.Fatalf("json to nbt: %#v", root)
	}
	if JSONToNBT([]jsonv.Value{jsonv.Int(1)}) != nil || JSONToNBT(nil) != nil {
		t.Fatal("only an object is a root")
	}
	floats := map[float32]string{16: "16.0", 0.1: "0.1", 1e-5: "1e-5", 1.5e20: "1.5e20", -2: "-2.0", 1e16: "1e16"}
	for value, want := range floats {
		if got := rustFloatDebug(float64(value), 32); got != want {
			t.Errorf("debug of %v: got %s want %s", value, got, want)
		}
	}
}
