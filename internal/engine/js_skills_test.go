package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/client/simtest"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

type skillsWorld struct {
	host *js.Host
	bot  *SimulatedBot
}

type skillsClick struct {
	Window int32
	Slot   int16
	Button uint8
	Mode   uint8
}

type skillsItem struct {
	Slot  int
	Kind  registry.ItemKind
	Count int32
}

func skillsPlain(t *testing.T, value jsonv.Value) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(jsonv.Marshal(value)), &out); err != nil {
		t.Fatalf("decode %s: %v", jsonv.Marshal(value), err)
	}
	return out
}

func skillsGet(value any, path ...any) any {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, ok := value.(map[string]any)
			if !ok {
				return nil
			}
			value = object[step]
		case int:
			array, ok := value.([]any)
			if !ok || step < 0 || step >= len(array) {
				return nil
			}
			value = array[step]
		}
	}
	return value
}

func skillsWant(t *testing.T, got any, want string, context ...any) {
	t.Helper()
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatalf("bad expectation %s: %v", want, err)
	}
	if !reflect.DeepEqual(got, expected) {
		encoded, _ := json.Marshal(got)
		t.Errorf("got %s, want %s %s", encoded, want, fmt.Sprint(context...))
	}
}

func skillsEval(t *testing.T, w skillsWorld, code string) any {
	t.Helper()
	return skillsPlain(t, evalJS(t, w.host, code))
}

func skillsWaitJS(t *testing.T, w skillsWorld, code string, timeout time.Duration) any {
	t.Helper()
	return skillsPlain(t, waitJS(t, w.host, code, timeout))
}

func skillsWaitSent(t *testing.T, bot *SimulatedBot, name string) game.ServerboundPacket {
	t.Helper()
	packet, ok := bot.WaitSent(10*time.Second, func(p game.ServerboundPacket) bool { return packetVariant(p) == name })
	if !ok {
		t.Fatalf("the bot did not send %s", name)
	}
	return packet
}

func skillsClickOf(packet game.ServerboundPacket) (skillsClick, bool) {
	click, ok := packet.(*game.ServerboundContainerClick)
	if !ok {
		return skillsClick{}, false
	}
	return skillsClick{click.ContainerID, click.SlotNum, click.ButtonNum, uint8(click.ClickType)}, true
}

// Only the clicks are taken: a packet the bot sent right behind one (it closes a menu in the same tick as its last
// click) stays for the wait that follows.
func skillsClicks(t *testing.T, bot *SimulatedBot, count int) []skillsClick {
	t.Helper()
	var out []skillsClick
	until := time.Now().Add(10 * time.Second)
	for len(out) < count {
		packet, ok := bot.WaitSent(time.Until(until), func(p game.ServerboundPacket) bool {
			_, isClick := skillsClickOf(p)
			return isClick
		})
		if !ok {
			t.Fatalf("only %d of %d clicks: %v", len(out), count, out)
		}
		click, _ := skillsClickOf(packet)
		out = append(out, click)
	}
	return out
}

func skillsWantClicks(t *testing.T, got []skillsClick, want []skillsClick, context string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("clicks %v, want %v (%s)", got, want, context)
	}
}

func skillsReceive(t *testing.T, bot *SimulatedBot, packet game.ClientboundPacket) {
	t.Helper()
	if err := bot.Receive(packet); err != nil {
		t.Fatal(err)
	}
}

func skillsSetBlock(t *testing.T, bot *SimulatedBot, x, y, z int32, kind registry.BlockKind) {
	t.Helper()
	skillsReceive(t, bot, &game.ClientboundBlockUpdate{Pos: core.BlockPos{X: x, Y: y, Z: z}, BlockState: block.Default(kind)})
}

func skillsContent(t *testing.T, w skillsWorld, containerID int32, size int, items []skillsItem) {
	t.Helper()
	slots := make([]item.ItemStack, size)
	for _, entry := range items {
		slots[entry.Slot] = item.NewItemStack(entry.Kind, entry.Count)
	}
	skillsReceive(t, w.bot, &game.ClientboundContainerSetContent{ContainerID: containerID, StateID: 1, Items: slots})
}

func skillsSetSlot(t *testing.T, w skillsWorld, containerID int32, slot uint16, kind registry.ItemKind, count int32) {
	t.Helper()
	var stack item.ItemStack
	if count > 0 {
		stack = item.NewItemStack(kind, count)
	}
	skillsReceive(t, w.bot, &game.ClientboundContainerSetSlot{ContainerID: containerID, StateID: 2, Slot: slot, ItemStack: stack})
}

// The player's inventory is window 0, 46 slots, 36-44 the hotbar.
func skillsInventory(t *testing.T, w skillsWorld, items []skillsItem) {
	t.Helper()
	skillsContent(t, w, 0, 46, items)
	var expected int32
	for _, entry := range items {
		expected += entry.Count
	}
	skillsWaitJS(t, w, fmt.Sprintf("return client.inventory().playerItems().reduce((sum, item) => sum + item.count, 0) === %d;", expected), 5*time.Second)
}

func skillsStartWorld(t *testing.T) skillsWorld {
	t.Helper()
	e := StartSimulated()
	t.Cleanup(e.Close)
	host := startJSHost(t, e, "skills")
	bot := jsSimBot(t, e, host, `
		const { Client } = await import('azaleajs:client');
		const { Player } = await import('azaleajs:player');
		const client = Client.join({ username: 'sim_skills', simulated: true });
		globalThis.client = client;
		globalThis.events = [];
		for (const name of ['updateAdvancements', 'advancement', 'awardStats', 'merchantOffers', 'containerSetData']) {
		  client.on(name, (data) => events.push([name, JSON.parse(JSON.stringify(data))]));
		}
		globalThis.spawned = false;
		client.on('spawn', () => {
		  globalThis.spawned = true;
		});
		const player = new Player({ name: 'sim_skills' });
		player.client = client;
		globalThis.player = player;
		globalThis.skills = await import('azaleajs:skills');
		return client._id;`, 0, 0)
	waitJS(t, host, "return globalThis.spawned;", 10*time.Second)
	waitJS(t, host, "return client.position().y < 64.1 && client.physics().onGround;", 10*time.Second)
	return skillsWorld{host: host, bot: bot}
}

func TestSkillsUnderSimulation(t *testing.T) {
	w := skillsStartWorld(t)
	// The events need no game data.
	t.Run("AdvancementStatsAndTradeEvents", func(t *testing.T) { skillsAdvancementStatsAndTradeEvents(t, w) })
	if !GameDataAvailableOffline() {
		t.Skip("skipped: no cached server jar (scripts/server.sh fetch)")
	}
	t.Run("RegistryReadsTheJar", func(t *testing.T) { skillsRegistryReadsTheJar(t, w) })
	t.Run("Plans", func(t *testing.T) { skillsPlans(t, w) })
	t.Run("CraftInTheInventory", func(t *testing.T) { skillsCraftInTheInventory(t, w) })
	t.Run("CraftOnATable", func(t *testing.T) { skillsCraftOnATable(t, w) })
	t.Run("SmeltInAFurnace", func(t *testing.T) { skillsSmeltInAFurnace(t, w) })
	t.Run("Chests", func(t *testing.T) { skillsChests(t, w) })
	t.Run("MineAndCollect", func(t *testing.T) { skillsMineAndCollect(t, w) })
	t.Run("Sleeping", func(t *testing.T) { skillsSleeping(t, w) })
}

func skillsRegistryReadsTheJar(t *testing.T, w skillsWorld) {
	result := skillsEval(t, w, `
        const { registry } = await import('azaleajs:registry');
        const data = registry();
        const table = data.recipesFor('minecraft:crafting_table');
        const pickaxe = data.recipesFor('iron_pickaxe')[0];
        return {
          table: table.map((recipe) => [recipe.station, recipe.result.count, recipe.needs[0].count, recipe.needs[0].items.includes('birch_planks')]),
          pickaxe: [pickaxe.station, pickaxe.pattern, pickaxe.key['X'], pickaxe.key['#']],
          logs: data.tag('#minecraft:logs').includes('spruce_log'),
          blockTag: data.tag('mineable/axe', 'block').includes('oak_log'),
          inTag: data.inTag('oak_planks', 'planks'),
          advancements: data.advancements().length,
          stoneAge: data.advancement('story/mine_stone').title,
          stone: data.dropsOf('stone', 'wooden_pickaxe'),
          stoneByHand: data.dropsOf('stone'),
          ore: data.dropsOf('iron_ore', 'stone_pickaxe').map((drop) => drop.item),
          sources: data.sourcesOf('raw_iron').blocks.includes('deepslate_iron_ore'),
          mining: data.mining('iron_ore').tools.filter((tool) => tool.correct).map((tool) => tool.item).includes('stone_pickaxe'),
          biomes: data.biomes().includes('plains'),
          noSleep: data.translate('block.minecraft.bed.no_sleep'),
          cached: data.recipesFor('crafting_table') === table,
        };`)
	skillsWant(t, skillsGet(result, "table"), `[["inventory", 1, 4, true]]`, result)
	skillsWant(t, skillsGet(result, "pickaxe", 0), `"crafting_table"`)
	skillsWant(t, skillsGet(result, "pickaxe", 1), `["XXX", " # ", " # "]`)
	skillsWant(t, skillsGet(result, "pickaxe", 2), `["iron_ingot"]`)
	skillsWant(t, skillsGet(result, "pickaxe", 3), `["stick"]`)
	skillsWant(t, skillsGet(result, "logs"), `true`)
	skillsWant(t, skillsGet(result, "blockTag"), `true`)
	skillsWant(t, skillsGet(result, "inTag"), `true`)
	if count, _ := skillsGet(result, "advancements").(float64); count <= 50 {
		t.Errorf("advancements %v: %v", count, result)
	}
	skillsWant(t, skillsGet(result, "stoneAge"), `"Stone Age"`)
	skillsWant(t, skillsGet(result, "stone"), `[{ "item": "cobblestone", "min": 1, "max": 1, "chance": 1 }]`)
	skillsWant(t, skillsGet(result, "stoneByHand"), `[]`)
	skillsWant(t, skillsGet(result, "ore"), `["raw_iron"]`)
	skillsWant(t, skillsGet(result, "sources"), `true`)
	skillsWant(t, skillsGet(result, "mining"), `true`)
	skillsWant(t, skillsGet(result, "biomes"), `true`)
	skillsWant(t, skillsGet(result, "noSleep"), `"You can sleep only at night or during thunderstorms"`)
	skillsWant(t, skillsGet(result, "cached"), `true`, "answers are kept")
}

func skillsPlans(t *testing.T, w skillsWorld) {
	result := skillsEval(t, w, `
        const { registry } = await import('azaleajs:registry');
        const have = (entries) => new Map(Object.entries(entries));
        const table = registry().recipesFor('crafting_table')[0];
        const pickaxe = registry().recipesFor('wooden_pickaxe')[0];
        return {
          table2x2: skills.planCraft(table, have({ oak_planks: 4 }), 1, 2),
          // 3 oak and 1 birch make one table (a cell holds one kind), not two
          mixed: skills.planCraft(table, have({ oak_planks: 5, birch_planks: 3 }), 2, 2),
          mixedOne: skills.planCraft(table, have({ oak_planks: 3, birch_planks: 1 }), 1, 2)?.map((cell) => cell.kind).sort(),
          pickaxeIn2x2: skills.planCraft(pickaxe, have({ oak_planks: 3, stick: 2 }), 1, 2),
          pickaxe3x3: skills.planCraft(pickaxe, have({ oak_planks: 3, stick: 2 }), 1, 3),
          missing: skills.missingFor(pickaxe, have({ oak_planks: 1 }), 1),
          chosen: skills.chooseRecipes('stick', have({ oak_planks: 2 }))[0].id,
          cooking: skills.chooseCooking('iron_ingot', have({ raw_iron: 3 })).recipe.id,
          fuel: skills.fuels().slice(0, 3).map(([kind]) => kind),
          toolsForIron: skills.toolsNeededFor('iron_ore'),
          toolsForDirt: skills.toolsNeededFor('dirt'),
          best: skills.bestToolFor(player, 'stone', have({ wooden_pickaxe: 1, stone_pickaxe: 1, oak_log: 3 })),
          bestForIron: skills.bestToolFor(player, 'iron_ore', have({ wooden_pickaxe: 1 })),
          harvestIron: skills.canHarvest(player, 'iron_ore', have({ wooden_pickaxe: 1 })),
          hand: skills.bestToolFor(player, 'oak_log', have({ stone_pickaxe: 1 })),
        };`)
	skillsWant(t, skillsGet(result, "table2x2"), `[
            { "slot": 1, "kind": "oak_planks" }, { "slot": 2, "kind": "oak_planks" },
            { "slot": 3, "kind": "oak_planks" }, { "slot": 4, "kind": "oak_planks" }
        ]`)
	skillsWant(t, skillsGet(result, "mixed"), `null`, result)
	skillsWant(t, skillsGet(result, "mixedOne"), `["birch_planks", "oak_planks", "oak_planks", "oak_planks"]`)
	skillsWant(t, skillsGet(result, "pickaxeIn2x2"), `null`, "a pickaxe needs the table")
	cells, _ := skillsGet(result, "pickaxe3x3").([]any)
	var slots []any
	for _, cell := range cells {
		slots = append(slots, skillsGet(cell, "slot"))
	}
	skillsWant(t, slots, `[1, 2, 3, 5, 8]`)
	if missing, _ := skillsGet(result, "missing").([]any); len(missing) != 2 {
		t.Errorf("missing %v: %v", missing, result)
	}
	skillsWant(t, skillsGet(result, "chosen"), `"stick"`)
	skillsWant(t, skillsGet(result, "cooking"), `"iron_ingot_from_smelting_raw_iron"`)
	skillsWant(t, skillsGet(result, "fuel"), `["coal_block", "coal", "charcoal"]`)
	skillsWant(t, skillsGet(result, "toolsForIron"), `["stone_pickaxe"]`)
	skillsWant(t, skillsGet(result, "toolsForDirt"), `[]`)
	skillsWant(t, skillsGet(result, "best", "item"), `"stone_pickaxe"`)
	skillsWant(t, skillsGet(result, "best", "correct"), `true`)
	skillsWant(t, skillsGet(result, "bestForIron", "correct"), `false`)
	skillsWant(t, skillsGet(result, "harvestIron"), `false`)
	skillsWant(t, skillsGet(result, "hand"), `null`, "a pickaxe is no faster on a log")
}

func skillsCraftInTheInventory(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsInventory(t, w, []skillsItem{{36, registry.ItemKindOakLog, 3}})
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.crafted = skills.craft(player, 'oak_planks', 4);")
	skillsWantClicks(t, skillsClicks(t, bot, 3), []skillsClick{{0, 36, 0, 0}, {0, 1, 1, 0}, {0, 36, 0, 0}}, "")
	skillsSetSlot(t, w, 0, 0, registry.ItemKindOakPlanks, 4)
	skillsWantClicks(t, skillsClicks(t, bot, 1), []skillsClick{{0, 0, 0, 1}}, "the result shift-clicked out")
	skillsContent(t, w, 0, 46, []skillsItem{{36, registry.ItemKindOakLog, 2}, {37, registry.ItemKindOakPlanks, 4}})
	result := skillsEval(t, w, "return await crafted;")
	skillsWant(t, skillsGet(result, "ok"), `true`, result)
	skillsWant(t, skillsGet(result, "made"), `4`, result)
	skillsWant(t, skillsGet(result, "recipe"), `"oak_planks"`)

	// Short of planks for a chest (8): nothing clicked, and what is missing said.
	bot.TakeSent()
	short := skillsEval(t, w, "return await skills.craft(player, 'chest');")
	skillsWant(t, skillsGet(short, "ok"), `false`)
	skillsWant(t, skillsGet(short, "reason"), `"missing ingredients"`)
	skillsWant(t, skillsGet(short, "missing", 0, "count"), `4`, short)
	items, _ := skillsGet(short, "missing", 0, "items").([]any)
	if !slices.Contains(items, any("oak_planks")) {
		t.Errorf("no oak_planks in %v", short)
	}
	for _, packet := range bot.TakeSent() {
		if click, isClick := skillsClickOf(packet); isClick {
			t.Errorf("clicked %v though short of ingredients", click)
		}
	}
}

func skillsCraftOnATable(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsSetBlock(t, bot, 2, 64, 0, registry.BlockKindCraftingTable)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: 2, y: 64, z: 0 })?.kind === 'crafting_table';", 5*time.Second)
	skillsInventory(t, w, []skillsItem{{36, registry.ItemKindOakPlanks, 3}, {37, registry.ItemKindStick, 2}})
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.crafted = skills.craft(player, 'wooden_pickaxe');")
	used := skillsWaitSent(t, bot, "UseItemOn").(*game.ServerboundUseItemOn)
	if used.BlockHit.BlockPos != (core.BlockPos{X: 2, Y: 64, Z: 0}) {
		t.Errorf("used %v", used.BlockHit.BlockPos)
	}
	skillsReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 7, MenuType: registry.MenuKindCrafting, Title: chat.Text("Crafting")})
	// crafting menu: 0 result, 1-9 grid, 10-36 inventory, 37-45 hotbar
	skillsContent(t, w, 7, 46, []skillsItem{{37, registry.ItemKindOakPlanks, 3}, {38, registry.ItemKindStick, 2}})
	skillsWantClicks(t, skillsClicks(t, bot, 7),
		[]skillsClick{{7, 37, 0, 0}, {7, 1, 1, 0}, {7, 2, 1, 0}, {7, 3, 1, 0}, {7, 38, 0, 0}, {7, 5, 1, 0}, {7, 8, 1, 0}},
		"the whole stack is spread, nothing to put back")
	skillsSetSlot(t, w, 7, 0, registry.ItemKindWoodenPickaxe, 1)
	skillsWantClicks(t, skillsClicks(t, bot, 1), []skillsClick{{7, 0, 0, 1}}, "")
	skillsContent(t, w, 7, 46, []skillsItem{{37, registry.ItemKindWoodenPickaxe, 1}})
	skillsWaitSent(t, bot, "ContainerClose")
	result := skillsEval(t, w, "return await crafted;")
	skillsWant(t, skillsGet(result, "ok"), `true`, result)
	skillsWant(t, skillsGet(result, "made"), `1`, result)
	skillsSetBlock(t, bot, 2, 64, 0, registry.BlockKindAir)
}

func skillsSmeltInAFurnace(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsSetBlock(t, bot, -2, 64, 0, registry.BlockKindFurnace)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: -2, y: 64, z: 0 })?.kind === 'furnace';", 5*time.Second)
	skillsInventory(t, w, []skillsItem{{36, registry.ItemKindRawIron, 2}, {37, registry.ItemKindCoal, 3}})
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.smelted = skills.smelt(player, 'iron_ingot', 2);")
	skillsWaitSent(t, bot, "UseItemOn")
	skillsReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 8, MenuType: registry.MenuKindFurnace, Title: chat.Text("Furnace")})
	// furnace menu: 0 input, 1 fuel, 2 output, 3-29 inventory, 30-38 hotbar
	skillsContent(t, w, 8, 39, []skillsItem{{30, registry.ItemKindRawIron, 2}, {31, registry.ItemKindCoal, 3}})
	skillsWantClicks(t, skillsClicks(t, bot, 4), []skillsClick{{8, 30, 0, 0}, {8, 0, 0, 0}, {8, 31, 0, 0}, {8, 1, 1, 0}}, "")
	skillsWantClicks(t, skillsClicks(t, bot, 1), []skillsClick{{8, 31, 0, 0}}, "the other two coal put back")
	for _, property := range []struct{ id, value uint16 }{{0, 1500}, {1, 1600}, {2, 100}, {3, 200}} {
		skillsReceive(t, bot, &game.ClientboundContainerSetData{ContainerID: 8, Property: property.id, Value: property.value})
	}
	progress := skillsWaitJS(t, w,
		"const p = client.openedContainer()?.properties(); return p && p.cookingTotalTime === 200 ? p : null;", 5*time.Second)
	skillsWant(t, progress, `{ "litTime": 1500, "litDuration": 1600, "cookingProgress": 100, "cookingTotalTime": 200 }`)
	skillsSetSlot(t, w, 8, 0, registry.ItemKindRawIron, 0)
	skillsSetSlot(t, w, 8, 2, registry.ItemKindIronIngot, 2)
	skillsWantClicks(t, skillsClicks(t, bot, 1), []skillsClick{{8, 2, 0, 1}}, "")
	skillsContent(t, w, 8, 39, []skillsItem{{30, registry.ItemKindIronIngot, 2}, {31, registry.ItemKindCoal, 2}})
	skillsWaitSent(t, bot, "ContainerClose")
	result := skillsEval(t, w, "return await smelted;")
	skillsWant(t, skillsGet(result, "ok"), `true`, result)
	skillsWant(t, skillsGet(result, "made"), `2`, result)
	data := skillsEval(t, w, "return events.filter((e) => e[0] === 'containerSetData').map((e) => e[1].property);")
	skillsWant(t, data, `[0, 1, 2, 3]`)
	skillsSetBlock(t, bot, -2, 64, 0, registry.BlockKindAir)
}

func skillsChests(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsSetBlock(t, bot, 0, 64, 2, registry.BlockKindChest)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: 0, y: 64, z: 2 })?.kind === 'chest';", 5*time.Second)
	skillsInventory(t, w, []skillsItem{{36, registry.ItemKindCobblestone, 10}})
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.stored = skills.store(player, { x: 0, y: 64, z: 2 }, { cobblestone: 4 });")
	skillsWaitSent(t, bot, "UseItemOn")
	skillsReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 9, MenuType: registry.MenuKindGeneric9x3, Title: chat.Text("Chest")})
	// a single chest: 0-26 its slots, 27-53 inventory, 54-62 hotbar
	skillsContent(t, w, 9, 63, []skillsItem{{54, registry.ItemKindCobblestone, 10}})
	skillsWantClicks(t, skillsClicks(t, bot, 6),
		[]skillsClick{{9, 54, 0, 0}, {9, 0, 1, 0}, {9, 0, 1, 0}, {9, 0, 1, 0}, {9, 0, 1, 0}, {9, 54, 0, 0}}, "")
	skillsWaitSent(t, bot, "ContainerClose")
	skillsWant(t, skillsEval(t, w, "return await stored;"), `{ "ok": true, "moved": { "cobblestone": 4 } }`)

	bot.TakeSent()
	evalJS(t, w.host, "globalThis.withdrawn = skills.withdraw(player, { x: 0, y: 64, z: 2 }, ['diamond']);")
	skillsWaitSent(t, bot, "UseItemOn")
	skillsReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 10, MenuType: registry.MenuKindGeneric9x3, Title: chat.Text("Chest")})
	skillsContent(t, w, 10, 63, []skillsItem{{5, registry.ItemKindDiamond, 3}, {54, registry.ItemKindCobblestone, 6}})
	skillsWantClicks(t, skillsClicks(t, bot, 1), []skillsClick{{10, 5, 0, 1}}, "")
	skillsWaitSent(t, bot, "ContainerClose")
	skillsWant(t, skillsEval(t, w, "return await withdrawn;"), `{ "ok": true, "moved": { "diamond": 3 } }`)
	skillsSetBlock(t, bot, 0, 64, 2, registry.BlockKindAir)
}

func skillsMineAndCollect(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsInventory(t, w, nil)
	skillsSetBlock(t, bot, 2, 64, -2, registry.BlockKindOakLog)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: 2, y: 64, z: -2 })?.kind === 'oak_log';", 5*time.Second)
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.mined = skills.mineAndCollect(player, '#logs', 1, { timeoutMillis: 20000 });")
	start, ok := bot.WaitSent(10*time.Second, func(p game.ServerboundPacket) bool {
		action, isAction := p.(*game.ServerboundPlayerAction)
		return isAction && action.Action == game.PlayerActionKindStartDestroyBlock
	})
	if !ok {
		t.Fatal("the dig started")
	}
	if pos := start.(*game.ServerboundPlayerAction).Pos; pos != (core.BlockPos{X: 2, Y: 64, Z: -2}) {
		t.Errorf("dug %v", pos)
	}
	skillsSetBlock(t, bot, 2, 64, -2, registry.BlockKindAir)
	skillsReceive(t, bot, &game.ClientboundAddEntity{
		EntityID:   500,
		UUID:       simtest.UUID(500),
		EntityType: registry.EntityKindItem,
		Position:   core.Vec3{X: 2.5, Y: 64, Z: -1.5},
	})
	// The bot walks over to the drop.
	skillsWaitJS(t, w, "return client.position().distanceTo({ x: 2.5, y: 64, z: -1.5 }) < 1.6;", 10*time.Second)
	// picked up: in the inventory, gone from the world
	skillsInventory(t, w, []skillsItem{{36, registry.ItemKindOakLog, 1}})
	skillsReceive(t, bot, &game.ClientboundRemoveEntities{EntityIds: []core.MinecraftEntityID{500}})
	result := skillsEval(t, w, "return await mined;")
	skillsWant(t, result, `{ "ok": true, "gained": 1, "mined": 1 }`)

	// A block that needs a tool it does not have is not dug.
	skillsSetBlock(t, bot, -2, 64, -2, registry.BlockKindIronOre)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: -2, y: 64, z: -2 })?.kind === 'iron_ore';", 5*time.Second)
	refused := skillsEval(t, w, "return await skills.mineAndCollect(player, 'iron_ore', 1, { maxDistance: 8 });")
	skillsWant(t, skillsGet(refused, "reason"), `"needs a tool"`, refused)
	skillsWant(t, skillsGet(refused, "tools"), `["stone_pickaxe"]`)
	skillsSetBlock(t, bot, -2, 64, -2, registry.BlockKindAir)
}

func skillsSleeping(t *testing.T, w skillsWorld) {
	bot := w.bot
	skillsSetBlock(t, bot, -2, 64, 2, registry.BlockKindRedBed)
	skillsWaitJS(t, w, "return client.world().getBlockState({ x: -2, y: 64, z: 2 })?.kind === 'red_bed';", 5*time.Second)
	bot.TakeSent()
	evalJS(t, w.host, "globalThis.slept = skills.sleep(player, { waitMillis: 300 });")
	used := skillsWaitSent(t, bot, "UseItemOn").(*game.ServerboundUseItemOn)
	bed := core.BlockPos{X: -2, Y: 64, Z: 2}
	if used.BlockHit.BlockPos != bed {
		t.Errorf("used %v", used.BlockHit.BlockPos)
	}
	sleepingAt := func(position *core.BlockPos) *game.ClientboundSetEntityData {
		return &game.ClientboundSetEntityData{
			EntityID:    0,
			PackedItems: entity.MetadataItems{{Index: 14, Value: entity.OptionalBlockPosValue{Pos: position}}},
		}
	}
	skillsReceive(t, bot, sleepingAt(&bed))
	skillsWaitJS(t, w, "return client.sleepingPosition()?.x === -2;", 5*time.Second)
	// (the walk to the bed may have sent sprint commands)
	if _, ok := bot.WaitSent(10*time.Second, func(p game.ServerboundPacket) bool {
		command, isCommand := p.(*game.ServerboundPlayerCommand)
		return isCommand && command.Action == game.PlayerCommandActionStopSleeping
	}); !ok {
		t.Fatal("the bot did not leave the bed")
	}
	skillsReceive(t, bot, sleepingAt(nil))
	result := skillsEval(t, w, "const r = await slept; return { ok: r.ok, morning: r.morning, bed: r.bed.toString() };")
	skillsWant(t, result, `{ "ok": true, "morning": false, "bed": "(-2, 64, 2)" }`)

	evalJS(t, w.host, "globalThis.slept = skills.sleep(player, { waitMillis: 300 });")
	skillsWaitSent(t, bot, "UseItemOn")
	skillsReceive(t, bot, &game.ClientboundSystemChat{Content: chat.Text("You can sleep only at night or during thunderstorms"), Overlay: true})
	refused := skillsEval(t, w, "return await slept;")
	skillsWant(t, skillsGet(refused, "ok"), `false`)
	skillsWant(t, skillsGet(refused, "reason"), `"not night"`, refused)
	skillsSetBlock(t, bot, -2, 64, 2, registry.BlockKindAir)
}

func skillsAdvancementStatsAndTradeEvents(t *testing.T, w skillsWorld) {
	bot := w.bot
	progress := func(done *uint64) []buf.Pair[core.Identifier, []buf.Pair[string, game.CriterionProgress]] {
		return []buf.Pair[core.Identifier, []buf.Pair[string, game.CriterionProgress]]{{
			Key:   core.NewIdentifier("minecraft:story/root"),
			Value: []buf.Pair[string, game.CriterionProgress]{{Key: "crafting_table", Value: game.CriterionProgress{Date: done}}},
		}}
	}
	skillsReceive(t, bot, &game.ClientboundUpdateAdvancements{
		ShouldReset: true,
		Added: []game.PositionedAdvancement{{
			Advancement: game.AdvancementHolder{
				ID:    core.NewIdentifier("minecraft:story/root"),
				Value: game.Advancement{Requirements: [][]string{{"crafting_table"}}},
			},
		}},
		Progress: progress(nil),
	})
	skillsWaitJS(t, w, "return client.advancements.get('story/root')?.done === false;", 5*time.Second)
	doneAt := uint64(1_700_000_000_000)
	skillsReceive(t, bot, &game.ClientboundUpdateAdvancements{Progress: progress(&doneAt)})
	done := skillsWaitJS(t, w, "return events.find((e) => e[0] === 'advancement') ?? null;", 5*time.Second)
	skillsWant(t, skillsGet(done, 1, "id"), `"story/root"`)
	skillsWant(t, skillsGet(done, 1, "done"), `true`)
	first := skillsEval(t, w, "return events.find((e) => e[0] === 'updateAdvancements')[1];")
	skillsWant(t, skillsGet(first, "reset"), `true`)
	skillsWant(t, skillsGet(first, "added", 0, "requirements"), `[["crafting_table"]]`)
	skillsWant(t, skillsGet(first, "progress", "story/root", "crafting_table"), `null`)
	skillsWant(t, skillsEval(t, w, "return events.filter((e) => e[0] === 'advancement').length;"), `1`)

	bot.TakeSent()
	evalJS(t, w.host, "globalThis.statsAsked = client.requestStats(5000);")
	asked := skillsWaitSent(t, bot, "ClientCommand").(*game.ServerboundClientCommand)
	if asked.Action != game.ClientCommandActionRequestStats {
		t.Errorf("client command %v", asked.Action)
	}
	skillsReceive(t, bot, &game.ClientboundAwardStats{Stats: []buf.Pair[game.Stat, int32]{
		{Key: game.StatMined{Value: registry.BlockKindStone}, Value: 5},
		{Key: game.StatCustom{Value: registry.CustomStatJump}, Value: 3},
	}})
	answered := skillsEval(t, w, "const s = await statsAsked; return { stone: s.get('mined:stone'), jumps: s.get('custom:jump') };")
	skillsWant(t, answered, `{ "stone": 5, "jumps": 3 }`)

	skillsReceive(t, bot, &game.ClientboundOpenScreen{ContainerID: 11, MenuType: registry.MenuKindMerchant, Title: chat.Text("Farmer")})
	skillsReceive(t, bot, &game.ClientboundMerchantOffers{
		ContainerID: 11,
		Offers: []game.MerchantOffer{{
			BaseCostA:       game.ItemCost{Item: registry.ItemKindWheat, Count: 20},
			Result:          item.NewItemStack(registry.ItemKindEmerald, 1),
			MaxUses:         16,
			XP:              2,
			PriceMultiplier: 0.05,
		}},
		VillagerLevel: 1,
		ShowProgress:  true,
		CanRestock:    true,
	})
	offers := skillsWaitJS(t, w, "return client.openedContainer()?.offers ?? null;", 5*time.Second)
	skillsWant(t, skillsGet(offers, 0, "costA"), `{ "item": "wheat", "count": 20 }`)
	skillsWant(t, skillsGet(offers, 0, "result"), `{ "item": "emerald", "count": 1 }`)
	skillsWant(t, skillsGet(offers, 0, "costB"), `null`)
	event := skillsEval(t, w, "return events.find((e) => e[0] === 'merchantOffers')[1];")
	skillsWant(t, []any{skillsGet(event, "id"), skillsGet(event, "level")}, `[11, 1]`)
	evalJS(t, w.host, "client.closeContainer();")
}
