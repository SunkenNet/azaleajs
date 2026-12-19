package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/entity"
	"azaleajs/internal/item"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

type livingWorld struct {
	t    *testing.T
	host *js.Host
	bot  *SimulatedBot
}

type livingClick struct {
	window int32
	slot   int16
	button uint8
	mode   uint8
}

type livingSlot struct {
	slot  int
	kind  registry.ItemKind
	count int32
}

func livingStart(t *testing.T) *livingWorld {
	t.Helper()
	e := StartSimulated()
	t.Cleanup(e.Close)
	host := startJSHost(t, e, "living")
	bot := jsSimBot(t, e, host, `
		const { Client } = await import('azaleajs:client');
		const { Player } = await import('azaleajs:player');
		const client = Client.join({ username: 'sim_living', simulated: true });
		globalThis.client = client;
		globalThis.spawned = false;
		client.on('spawn', () => {
		  globalThis.spawned = true;
		});
		const player = new Player({ name: 'sim_living' });
		player.client = client;
		globalThis.player = player;
		globalThis.skills = await import('azaleajs:skills');
		return client._id;
	`, 0, 0)
	waitJS(t, host, "return globalThis.spawned;", 10*time.Second)
	waitJS(t, host, "return client.position().y < 64.1 && client.physics().onGround;", 10*time.Second)
	return &livingWorld{t: t, host: host, bot: bot}
}

func livingJSONEqual(t *testing.T, got jsonv.Value, want string) bool {
	t.Helper()
	var left, right any
	if err := json.Unmarshal([]byte(jsonv.Marshal(got)), &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(left, right)
}

func (w *livingWorld) expectJSON(what string, got jsonv.Value, want string) {
	w.t.Helper()
	if !livingJSONEqual(w.t, got, want) {
		w.t.Fatalf("%s: got %s, want %s", what, jsonv.Marshal(got), want)
	}
}

func (w *livingWorld) eval(code string) jsonv.Value {
	w.t.Helper()
	return evalJS(w.t, w.host, code)
}

func (w *livingWorld) waitJS(code string) {
	w.t.Helper()
	waitJS(w.t, w.host, code, 5*time.Second)
}

func (w *livingWorld) receive(packet common.Packet) {
	w.t.Helper()
	if err := w.bot.Receive(packet); err != nil {
		w.t.Fatal(err)
	}
}

func (w *livingWorld) waitSent(name string) game.ServerboundPacket {
	w.t.Helper()
	packet, ok := w.bot.WaitSent(15*time.Second, func(p game.ServerboundPacket) bool { return packetVariant(p) == name })
	if !ok {
		w.t.Fatalf("the bot did not send %s", name)
	}
	return packet
}

// The bot's next count clicks. Only the clicks are taken: a packet the bot sent right behind one (it closes a menu in
// the same tick as its last click) stays for the wait that follows.
func (w *livingWorld) clicks(count int) []livingClick {
	w.t.Helper()
	var out []livingClick
	until := time.Now().Add(10 * time.Second)
	for len(out) < count {
		packet, ok := w.bot.WaitSent(time.Until(until), func(p game.ServerboundPacket) bool {
			_, click := p.(*game.ServerboundContainerClick)
			return click
		})
		if !ok {
			w.t.Fatalf("only %d of %d clicks: %v", len(out), count, out)
		}
		click := packet.(*game.ServerboundContainerClick)
		out = append(out, livingClick{click.ContainerID, click.SlotNum, click.ButtonNum, uint8(click.ClickType)})
	}
	return out
}

func (w *livingWorld) setBlock(x, y, z int32, kind registry.BlockKind) {
	w.t.Helper()
	w.receive(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: x, Y: y, Z: z}, BlockState: block.Default(kind)})
}

func (w *livingWorld) content(containerID int32, size int, items []livingSlot) {
	w.t.Helper()
	slots := make([]item.ItemStack, size)
	for _, slot := range items {
		slots[slot.slot] = item.NewItemStack(slot.kind, slot.count)
	}
	w.receive(&game.ClientboundContainerSetContent{ContainerID: containerID, StateID: 1, Items: slots})
}

func (w *livingWorld) setSlot(containerID int32, slot uint16, kind registry.ItemKind, count int32) {
	w.t.Helper()
	var stack item.ItemStack
	if count > 0 {
		stack = item.NewItemStack(kind, count)
	}
	w.receive(&game.ClientboundContainerSetSlot{ContainerID: containerID, StateID: 2, Slot: slot, ItemStack: stack})
}

func (w *livingWorld) inventory(items []livingSlot) {
	w.t.Helper()
	w.content(0, 46, items)
	var expected int32
	for _, slot := range items {
		expected += slot.count
	}
	w.waitJS(fmt.Sprintf("return client.inventory().playerItems().reduce((sum, item) => sum + item.count, 0) === %d;", expected))
}

func (w *livingWorld) addEntity(id int32, kind registry.EntityKind, x, y, z float64, data int32) {
	w.t.Helper()
	var uuid core.UUID
	for index := range 4 {
		uuid[15-index] = byte(uint32(id) >> (8 * index))
	}
	w.receive(&game.ClientboundAddEntity{EntityID: core.MinecraftEntityID(id), UUID: uuid, EntityType: kind,
		Position: core.Vec3{X: x, Y: y, Z: z}, Data: data})
}

func (w *livingWorld) entityFlag(id int32, index uint8, value bool) {
	w.t.Helper()
	w.receive(&game.ClientboundSetEntityData{EntityID: core.MinecraftEntityID(id),
		PackedItems: entity.MetadataItems{{Index: index, Value: entity.BooleanValue(value)}}})
}

func (w *livingWorld) farming() {
	w.t.Helper()
	w.setBlock(1, 63, 0, registry.BlockKindGrassBlock)
	w.waitJS("return client.world().getBlockState({ x: 1, y: 63, z: 0 })?.kind === 'grass_block';")
	w.inventory([]livingSlot{{36, registry.ItemKindWoodenHoe, 1}, {37, registry.ItemKindWheatSeeds, 4}})
	w.bot.TakeSent()
	w.eval("globalThis.tilled = skills.till(player, { x: 1, y: 63, z: 0 }, 'wooden_hoe');")
	used := w.waitSent("UseItemOn").(*game.ServerboundUseItemOn)
	if used.BlockHit.BlockPos != (core.BlockPos{X: 1, Y: 63, Z: 0}) {
		w.t.Fatalf("till at %v", used.BlockHit.BlockPos)
	}
	w.setBlock(1, 63, 0, registry.BlockKindFarmland)
	w.expectJSON("tilled", w.eval("return (await tilled).ok;"), "true")

	w.eval("globalThis.planted = skills.plant(player, { x: 1, y: 63, z: 0 }, 'wheat_seeds');")
	used = w.waitSent("UseItemOn").(*game.ServerboundUseItemOn)
	if used.BlockHit.BlockPos != (core.BlockPos{X: 1, Y: 63, Z: 0}) {
		w.t.Fatalf("plant at %v", used.BlockHit.BlockPos)
	}
	w.setBlock(1, 64, 0, registry.BlockKindWheat)
	w.expectJSON("planted", w.eval("return (await planted).ok;"), "true")
	ages := w.eval("return [skills.maxAge('wheat'), skills.maxAge('beetroots'), skills.mature({ kind: 'wheat', properties: { age: '7' } }), " +
		"skills.mature(player.blockAt({ x: 1, y: 64, z: 0 })), skills.cropOf('carrot')];")
	w.expectJSON("ages", ages, `[7, 3, true, false, "carrots"]`)
	w.setBlock(1, 64, 0, registry.BlockKindAir)
	w.setBlock(1, 63, 0, registry.BlockKindStone)
}

func (w *livingWorld) fishing() {
	w.t.Helper()
	for x := int32(3); x <= 5; x++ {
		for z := int32(-1); z <= 1; z++ {
			w.setBlock(x, 63, z, registry.BlockKindWater)
		}
	}
	w.waitJS("return client.world().getBlockState({ x: 5, y: 63, z: 1 })?.kind === 'water';")
	spot := w.eval("const spot = skills.fishingSpot(player, 16); return spot && spot.water.toString();")
	w.expectJSON("fishing spot", spot, `"(4, 63, 0)"`)
	w.inventory([]livingSlot{{36, registry.ItemKindFishingRod, 1}})
	w.bot.TakeSent()
	w.eval("globalThis.fished = skills.fish(player, { catches: 1, timeoutMillis: 20000, biteMillis: 15000 });")
	w.waitSent("UseItem")
	w.addEntity(600, registry.EntityKindFishingBobber, 4.5, 63.9, 0.5, 0)
	time.Sleep(500 * time.Millisecond)
	w.bot.TakeSent()
	// FishingHook's DATA_BITING is index 9.
	w.entityFlag(600, 9, true)
	w.waitSent("UseItem")
	w.inventory([]livingSlot{{36, registry.ItemKindFishingRod, 1}, {37, registry.ItemKindCod, 1}})
	result := w.eval("return await fished;")
	w.expectJSON("fished ok", jsonv.Get(result, "ok"), "true")
	w.expectJSON("caught", jsonv.Get(result, "caught"), `{"cod": 1}`)
	for x := int32(3); x <= 5; x++ {
		for z := int32(-1); z <= 1; z++ {
			w.setBlock(x, 63, z, registry.BlockKindStone)
		}
	}
}

func (w *livingWorld) breeding() {
	w.t.Helper()
	w.addEntity(800, registry.EntityKindCow, 1.5, 64.0, 1.5, 0)
	w.addEntity(801, registry.EntityKindCow, -0.5, 64.0, 1.5, 0)
	w.waitJS("return client.entities().filter((e) => e.kind === 'cow').length === 2;")
	w.inventory([]livingSlot{{36, registry.ItemKindWheat, 4}})
	w.bot.TakeSent()
	w.eval("globalThis.bred = skills.breed(player, 'cow');")
	first := w.waitSent("Interact").(*game.ServerboundInteract)
	w.inventory([]livingSlot{{36, registry.ItemKindWheat, 3}})
	other := first.EntityID
	if _, ok := w.bot.WaitSent(15*time.Second, func(p game.ServerboundPacket) bool {
		second, interact := p.(*game.ServerboundInteract)
		return interact && second.EntityID != other
	}); !ok {
		w.t.Fatal("both parents fed")
	}
	w.inventory([]livingSlot{{36, registry.ItemKindWheat, 2}})
	w.addEntity(802, registry.EntityKindCow, 0.5, 64.0, 2.0, 0)
	// AgeableMob's DATA_BABY_ID is index 16.
	w.entityFlag(802, 16, true)
	w.expectJSON("bred", w.eval("return await bred;"), `{"ok": true, "baby": 802}`)
}

func (w *livingWorld) trading() {
	w.t.Helper()
	w.addEntity(900, registry.EntityKindVillager, 1.5, 64.0, -1.5, 0)
	w.waitJS("return client.entity(900) !== null;")
	w.inventory([]livingSlot{{36, registry.ItemKindWheat, 20}})
	w.bot.TakeSent()
	w.eval("globalThis.traded = skills.trade(player, client.entity(900), (offer) => offer.result.item === 'emerald');")
	w.waitSent("Interact")
	w.receive(&game.ClientboundOpenScreen{ContainerID: 12, MenuType: registry.MenuKindMerchant, Title: chat.Text("Farmer")})
	// merchant menu: 0-1 the cost, 2 the result, 3-29 inventory, 30-38 hotbar
	w.content(12, 39, []livingSlot{{30, registry.ItemKindWheat, 20}})
	w.receive(&game.ClientboundMerchantOffers{
		ContainerID: 12,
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
	selected := w.waitSent("SelectTrade").(*game.ServerboundSelectTrade)
	if selected.Item != 0 {
		w.t.Fatalf("selected trade %d", selected.Item)
	}
	w.setSlot(12, 30, registry.ItemKindWheat, 0)
	w.setSlot(12, 0, registry.ItemKindWheat, 20)
	w.setSlot(12, 2, registry.ItemKindEmerald, 1)
	taken := w.clicks(2)
	if taken[0] != (livingClick{12, 2, 0, 0}) {
		w.t.Fatalf("the result picked up: %v", taken)
	}
	if taken[1].slot != 30 {
		w.t.Fatalf("and put down in the first empty hotbar slot: %v", taken)
	}
	w.setSlot(12, 0, registry.ItemKindWheat, 0)
	w.setSlot(12, 2, registry.ItemKindEmerald, 0)
	w.setSlot(12, 30, registry.ItemKindEmerald, 1)
	result := w.eval("return await traded;")
	w.expectJSON("traded ok", jsonv.Get(result, "ok"), "true")
	w.expectJSON("got", jsonv.Get(result, "got"), `{"emerald": 1}`)
	w.waitSent("ContainerClose")
}

func (w *livingWorld) enchanting() {
	w.t.Helper()
	w.setBlock(-2, 64, -1, registry.BlockKindEnchantingTable)
	w.waitJS("return client.world().getBlockState({ x: -2, y: 64, z: -1 })?.kind === 'enchanting_table';")
	w.receive(&game.ClientboundSetExperience{ExperienceLevel: 10, TotalExperience: 160})
	w.waitJS("return client.experience().level === 10;")
	w.inventory([]livingSlot{{36, registry.ItemKindIronPickaxe, 1}, {37, registry.ItemKindLapisLazuli, 3}})
	w.bot.TakeSent()
	w.eval("globalThis.enchanted = skills.enchant(player, 'iron_pickaxe');")
	w.waitSent("UseItemOn")
	w.receive(&game.ClientboundOpenScreen{ContainerID: 13, MenuType: registry.MenuKindEnchantment, Title: chat.Text("Enchant")})
	// enchanting menu: 0 the item, 1 lapis, 2-28 inventory, 29-37 hotbar
	w.content(13, 38, []livingSlot{{29, registry.ItemKindIronPickaxe, 1}, {30, registry.ItemKindLapisLazuli, 3}})
	moved := w.clicks(4)
	if !reflect.DeepEqual(moved, []livingClick{{13, 29, 0, 0}, {13, 0, 0, 0}, {13, 30, 0, 0}, {13, 1, 0, 0}}) {
		w.t.Fatalf("moved in: %v", moved)
	}
	w.content(13, 38, []livingSlot{{0, registry.ItemKindIronPickaxe, 1}, {1, registry.ItemKindLapisLazuli, 3}})
	for _, data := range [][2]uint16{{0, 3}, {1, 8}, {2, 12}} {
		w.receive(&game.ClientboundContainerSetData{ContainerID: 13, Property: data[0], Value: data[1]})
	}
	// Level 10 pays for the second offer (8), not the third (12).
	button := w.waitSent("ContainerButtonClick").(*game.ServerboundContainerButtonClick)
	if button.ContainerID != 13 || button.ButtonID != 1 {
		w.t.Fatalf("pressed (%d, %d)", button.ContainerID, button.ButtonID)
	}
	w.receive(&game.ClientboundSetExperience{ExperienceLevel: 8, TotalExperience: 100})
	for property := range uint16(3) {
		w.receive(&game.ClientboundContainerSetData{ContainerID: 13, Property: property, Value: 0})
	}
	back := w.clicks(2)
	if !reflect.DeepEqual(back, []livingClick{{13, 0, 0, 1}, {13, 1, 0, 1}}) {
		w.t.Fatalf("both shift-clicked back: %v", back)
	}
	w.expectJSON("enchanted", w.eval("return await enchanted;"), `{"ok": true, "offer": {"slot": 1, "cost": 8}}`)
	w.setBlock(-2, 64, -1, registry.BlockKindAir)
}

func (w *livingWorld) filling() {
	w.t.Helper()
	w.setBlock(2, 63, 2, registry.BlockKindWater)
	w.waitJS("return client.world().getBlockState({ x: 2, y: 63, z: 2 })?.kind === 'water';")
	w.inventory([]livingSlot{{36, registry.ItemKindBucket, 1}})
	w.bot.TakeSent()
	w.eval("globalThis.filled = skills.fillFrom(player, 'water', 'bucket', { maxDistance: 8 });")
	w.waitSent("UseItem")
	w.inventory([]livingSlot{{36, registry.ItemKindWaterBucket, 1}})
	w.expectJSON("filled", w.eval("return await filled;"), `{"ok": true, "made": "water_bucket"}`)
	w.setBlock(2, 63, 2, registry.BlockKindStone)
}

// The sections share one bot, so they run in order as one test.
func TestLivingSkillsUnderSimulation(t *testing.T) {
	if !GameDataAvailableOffline() {
		t.Skip("no cached server jar (scripts/server.sh fetch)")
	}
	w := livingStart(t)
	w.farming()
	w.fishing()
	w.breeding()
	w.trading()
	w.enchanting()
	w.filling()
}
