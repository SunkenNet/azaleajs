//! The overworld-living skills (`azaleajs:skills`: farming, fishing, breeding, trading, enchanting) on a simulated bot:
//! the test plays the server, answering each click and right click as a vanilla server would, and checks what the bot
//! sends. Shares the shape of tests/skills.rs; its sections share one bot, so they run in order.

use std::sync::OnceLock;
use std::time::{Duration, Instant};

use azalea::core::entity_id::MinecraftEntityId;
use azalea::core::position::{BlockPos, Vec3};
use azalea::entity::{EntityDataItem, EntityDataValue, EntityMetadataItems};
use azalea::protocol::packets::game::{
    ClientboundAddEntity, ClientboundBlockUpdate, ClientboundContainerSetContent, ClientboundContainerSetData,
    ClientboundContainerSetSlot, ClientboundMerchantOffers, ClientboundOpenScreen, ClientboundSetEntityData,
    ClientboundSetExperience, ServerboundGamePacket,
};
use azalea::registry::builtin::{BlockKind, EntityKind, ItemKind, MenuKind};
use azalea::registry::item::ItemStack;
use azaleajs_engine::Engine;
use azaleajs_engine::sim::SimulatedBot;
use azaleajs_js::{Host, HostConfig};
use serde_json::{Value, json};

struct World {
    host: Host,
    bot: SimulatedBot,
}

fn world() -> &'static World {
    static WORLD: OnceLock<World> = OnceLock::new();
    WORLD.get_or_init(|| {
        let engine = Engine::start_simulated().expect("engine");
        let host = Host::start(
            engine.clone(),
            HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "living".to_owned() },
        )
        .expect("host");
        let id = eval(
            &host,
            r#"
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
            "#,
        );
        let id = id.as_u64().expect("bot id");
        let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
        bot.join_world(0, 0).expect("join");
        wait_js(&host, "return globalThis.spawned;", Duration::from_secs(10));
        wait_js(&host, "return client.position().y < 64.1 && client.physics().onGround;", Duration::from_secs(10));
        World { host, bot }
    })
}

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(60)).expect("eval")
}

fn wait_js(host: &Host, code: &str, timeout: Duration) -> Value {
    let until = Instant::now() + timeout;
    loop {
        let value = eval(host, code);
        if value != Value::Null && value != Value::Bool(false) {
            return value;
        }
        assert!(Instant::now() < until, "timed out waiting for: {code}");
        std::thread::sleep(Duration::from_millis(50));
    }
}

fn variant(packet: &ServerboundGamePacket) -> String {
    let debug = format!("{packet:?}");
    debug.split(['(', ' ', '{']).next().unwrap_or_default().to_owned()
}

fn wait_sent(bot: &SimulatedBot, name: &str) -> ServerboundGamePacket {
    bot.wait_sent(Duration::from_secs(15), |packet| variant(packet) == name)
        .unwrap_or_else(|| panic!("the bot did not send {name}"))
}

/// The bot's next `count` clicks as (window, slot, button, mode). Only the clicks are taken: a packet the bot sent
/// right behind one (it closes a menu in the same tick as its last click) stays for the wait that follows.
fn clicks(bot: &SimulatedBot, count: usize) -> Vec<(i32, i16, u8, u8)> {
    let mut out = Vec::new();
    let until = Instant::now() + Duration::from_secs(10);
    while out.len() < count {
        let left = until.saturating_duration_since(Instant::now());
        let packet = bot.wait_sent(left, |packet| matches!(packet, ServerboundGamePacket::ContainerClick(_)));
        let Some(ServerboundGamePacket::ContainerClick(click)) = packet else {
            panic!("only {} of {count} clicks: {out:?}", out.len());
        };
        out.push((click.container_id, click.slot_num, click.button_num, click.click_type as u8));
    }
    out
}

fn set_block(bot: &SimulatedBot, x: i32, y: i32, z: i32, state: impl Into<azalea::block::BlockState>) {
    bot.receive(ClientboundBlockUpdate { pos: BlockPos::new(x, y, z), block_state: state.into() }).unwrap();
}

fn content(container_id: i32, size: usize, items: &[(usize, ItemKind, i32)]) {
    let mut slots = vec![ItemStack::Empty; size];
    for &(slot, kind, count) in items {
        slots[slot] = ItemStack::new(kind, count);
    }
    world()
        .bot
        .receive(ClientboundContainerSetContent {
            container_id,
            state_id: 1,
            items: slots,
            carried_item: ItemStack::Empty,
        })
        .unwrap();
}

fn set_slot(container_id: i32, slot: u16, kind: ItemKind, count: i32) {
    let item_stack = if count > 0 { ItemStack::new(kind, count) } else { ItemStack::Empty };
    world().bot.receive(ClientboundContainerSetSlot { container_id, state_id: 2, slot, item_stack }).unwrap();
}

fn inventory(items: &[(usize, ItemKind, i32)]) {
    content(0, 46, items);
    let expected: i32 = items.iter().map(|(_, _, count)| count).sum();
    wait_js(
        &world().host,
        &format!("return client.inventory().playerItems().reduce((sum, item) => sum + item.count, 0) === {expected};"),
        Duration::from_secs(5),
    );
}

fn add_entity(id: i32, kind: EntityKind, x: f64, y: f64, z: f64, data: i32) {
    world()
        .bot
        .receive(ClientboundAddEntity {
            id: MinecraftEntityId(id),
            uuid: uuid::Uuid::from_u128(id as u128),
            entity_type: kind,
            position: Vec3::new(x, y, z),
            movement: Default::default(),
            x_rot: 0,
            y_rot: 0,
            y_head_rot: 0,
            data,
        })
        .unwrap();
}

fn entity_flag(id: i32, index: u8, value: bool) {
    world()
        .bot
        .receive(ClientboundSetEntityData {
            id: MinecraftEntityId(id),
            packed_items: EntityMetadataItems(vec![EntityDataItem { index, value: EntityDataValue::Boolean(value) }]),
        })
        .unwrap();
}

fn have_data() -> bool {
    let available = azaleajs_engine::gamedata::available_offline();
    if !available {
        eprintln!("skipped: no cached server jar (scripts/server.sh fetch)");
    }
    available
}

/// A hoe on grass makes farmland (the bot waits for the server's block), a seed on farmland plants the crop above
/// it; a crop's last age is read from its block states.
fn farming() {
    let World { host, bot } = world();
    set_block(bot, 1, 63, 0, BlockKind::GrassBlock);
    wait_js(
        host,
        "return client.world().getBlockState({ x: 1, y: 63, z: 0 })?.kind === 'grass_block';",
        Duration::from_secs(5),
    );
    inventory(&[(36, ItemKind::WoodenHoe, 1), (37, ItemKind::WheatSeeds, 4)]);
    bot.take_sent();
    eval(host, "globalThis.tilled = skills.till(player, { x: 1, y: 63, z: 0 }, 'wooden_hoe');");
    let ServerboundGamePacket::UseItemOn(used) = wait_sent(bot, "UseItemOn") else { unreachable!() };
    assert_eq!(used.block_hit.block_pos, BlockPos::new(1, 63, 0));
    set_block(bot, 1, 63, 0, BlockKind::Farmland);
    assert_eq!(eval(host, "return (await tilled).ok;"), json!(true));

    eval(host, "globalThis.planted = skills.plant(player, { x: 1, y: 63, z: 0 }, 'wheat_seeds');");
    let ServerboundGamePacket::UseItemOn(used) = wait_sent(bot, "UseItemOn") else { unreachable!() };
    assert_eq!(used.block_hit.block_pos, BlockPos::new(1, 63, 0));
    set_block(bot, 1, 64, 0, BlockKind::Wheat);
    assert_eq!(eval(host, "return (await planted).ok;"), json!(true));
    let ages = eval(
        host,
        "return [skills.maxAge('wheat'), skills.maxAge('beetroots'), skills.mature({ kind: 'wheat', properties: { age: '7' } }), \
         skills.mature(player.blockAt({ x: 1, y: 64, z: 0 })), skills.cropOf('carrot')];",
    );
    assert_eq!(ages, json!([7, 3, true, false, "carrots"]));
    set_block(bot, 1, 64, 0, BlockKind::Air);
    set_block(bot, 1, 63, 0, BlockKind::Stone);
}

/// Fishing: a cast at open water (a use of the rod), the bobber the server adds for the bot, a bite (the bobber's
/// biting flag), a reel in at once, the catch counted.
fn fishing() {
    let World { host, bot } = world();
    for x in 3..=5 {
        for z in -1..=1 {
            set_block(bot, x, 63, z, BlockKind::Water);
        }
    }
    wait_js(
        host,
        "return client.world().getBlockState({ x: 5, y: 63, z: 1 })?.kind === 'water';",
        Duration::from_secs(5),
    );
    let spot = eval(host, "const spot = skills.fishingSpot(player, 16); return spot && spot.water.toString();");
    assert_eq!(spot, json!("(4, 63, 0)"));
    inventory(&[(36, ItemKind::FishingRod, 1)]);
    bot.take_sent();
    eval(host, "globalThis.fished = skills.fish(player, { catches: 1, timeoutMillis: 20000, biteMillis: 15000 });");
    wait_sent(bot, "UseItem");
    // The bobber, owned by the bot (entity id 0), lands on the water.
    add_entity(600, EntityKind::FishingBobber, 4.5, 63.9, 0.5, 0);
    std::thread::sleep(Duration::from_millis(500));
    bot.take_sent();
    // A fish bites (FishingHook's DATA_BITING, index 9): the bot reels in.
    entity_flag(600, 9, true);
    wait_sent(bot, "UseItem");
    inventory(&[(36, ItemKind::FishingRod, 1), (37, ItemKind::Cod, 1)]);
    let result = eval(host, "return await fished;");
    assert_eq!(result["ok"], true, "{result}");
    assert_eq!(result["caught"], json!({ "cod": 1 }));
    for x in 3..=5 {
        for z in -1..=1 {
            set_block(bot, x, 63, z, BlockKind::Stone);
        }
    }
}

/// Breeding: each of two adult cows fed wheat (a right click with it in hand, the server taking one), then the baby
/// that appears beside them is what tells it worked.
fn breeding() {
    let World { host, bot } = world();
    add_entity(800, EntityKind::Cow, 1.5, 64.0, 1.5, 0);
    add_entity(801, EntityKind::Cow, -0.5, 64.0, 1.5, 0);
    wait_js(host, "return client.entities().filter((e) => e.kind === 'cow').length === 2;", Duration::from_secs(5));
    inventory(&[(36, ItemKind::Wheat, 4)]);
    bot.take_sent();
    eval(host, "globalThis.bred = skills.breed(player, 'cow');");
    let ServerboundGamePacket::Interact(first) = wait_sent(bot, "Interact") else { unreachable!() };
    inventory(&[(36, ItemKind::Wheat, 3)]);
    // (a right click on an entity is two packets, at a point on it and on it)
    let other = first.entity_id;
    bot.wait_sent(
        Duration::from_secs(15),
        |packet| matches!(packet, ServerboundGamePacket::Interact(second) if second.entity_id != other),
    )
    .expect("both parents fed");
    inventory(&[(36, ItemKind::Wheat, 2)]);
    add_entity(802, EntityKind::Cow, 0.5, 64.0, 2.0, 0);
    // AgeableMob's DATA_BABY_ID (index 16).
    entity_flag(802, 16, true);
    let result = eval(host, "return await bred;");
    assert_eq!(result, json!({ "ok": true, "baby": 802 }));
}

/// Trading: a right click on the villager opens its offers, the offer is selected (the server fills the slots), the
/// result is picked up from slot 2 and put down in the inventory.
fn trading() {
    use azalea::protocol::packets::game::c_merchant_offers::{DataComponentExactPredicate, ItemCost, MerchantOffer};
    let World { host, bot } = world();
    add_entity(900, EntityKind::Villager, 1.5, 64.0, -1.5, 0);
    wait_js(host, "return client.entity(900) !== null;", Duration::from_secs(5));
    inventory(&[(36, ItemKind::Wheat, 20)]);
    bot.take_sent();
    eval(
        host,
        "globalThis.traded = skills.trade(player, client.entity(900), (offer) => offer.result.item === 'emerald');",
    );
    wait_sent(bot, "Interact");
    bot.receive(ClientboundOpenScreen { container_id: 12, menu_type: MenuKind::Merchant, title: "Farmer".into() })
        .unwrap();
    // merchant menu: 0-1 the cost, 2 the result, 3-29 inventory, 30-38 hotbar
    content(12, 39, &[(30, ItemKind::Wheat, 20)]);
    let cost = |item: ItemKind, count: i32| ItemCost {
        item,
        count,
        components: DataComponentExactPredicate { expected: vec![] },
    };
    bot.receive(ClientboundMerchantOffers {
        container_id: 12,
        offers: vec![MerchantOffer {
            base_cost_a: cost(ItemKind::Wheat, 20),
            result: ItemStack::new(ItemKind::Emerald, 1),
            cost_b: None,
            out_of_stock: false,
            uses: 0,
            max_uses: 16,
            xp: 2,
            special_price_diff: 0,
            price_multiplier: 0.05,
            demand: 0,
        }],
        villager_level: 1,
        villager_xp: 0,
        show_progress: true,
        can_restock: true,
    })
    .unwrap();
    let ServerboundGamePacket::SelectTrade(selected) = wait_sent(bot, "SelectTrade") else { unreachable!() };
    assert_eq!(selected.item, 0);
    set_slot(12, 30, ItemKind::Wheat, 0);
    set_slot(12, 0, ItemKind::Wheat, 20);
    set_slot(12, 2, ItemKind::Emerald, 1);
    let taken = clicks(bot, 2);
    assert_eq!(taken[0], (12, 2, 0, 0), "the result picked up: {taken:?}");
    assert_eq!(taken[1].1, 30, "and put down in the first empty hotbar slot: {taken:?}");
    set_slot(12, 0, ItemKind::Wheat, 0);
    set_slot(12, 2, ItemKind::Emerald, 0);
    set_slot(12, 30, ItemKind::Emerald, 1);
    let result = eval(host, "return await traded;");
    assert_eq!(result["ok"], true, "{result}");
    assert_eq!(result["got"], json!({ "emerald": 1 }));
    wait_sent(bot, "ContainerClose");
}

/// Enchanting: the item and lapis go in, the offers come as menu data, the dearest one its levels pay for is pressed
/// (a button click), and both come back out.
fn enchanting() {
    let World { host, bot } = world();
    set_block(bot, -2, 64, -1, BlockKind::EnchantingTable);
    wait_js(
        host,
        "return client.world().getBlockState({ x: -2, y: 64, z: -1 })?.kind === 'enchanting_table';",
        Duration::from_secs(5),
    );
    bot.receive(ClientboundSetExperience { experience_progress: 0.0, experience_level: 10, total_experience: 160 })
        .unwrap();
    wait_js(host, "return client.experience().level === 10;", Duration::from_secs(5));
    inventory(&[(36, ItemKind::IronPickaxe, 1), (37, ItemKind::LapisLazuli, 3)]);
    bot.take_sent();
    eval(host, "globalThis.enchanted = skills.enchant(player, 'iron_pickaxe');");
    wait_sent(bot, "UseItemOn");
    bot.receive(ClientboundOpenScreen { container_id: 13, menu_type: MenuKind::Enchantment, title: "Enchant".into() })
        .unwrap();
    // enchanting menu: 0 the item, 1 lapis, 2-28 inventory, 29-37 hotbar
    content(13, 38, &[(29, ItemKind::IronPickaxe, 1), (30, ItemKind::LapisLazuli, 3)]);
    let moved = clicks(bot, 4);
    assert_eq!(moved, vec![(13, 29, 0, 0), (13, 0, 0, 0), (13, 30, 0, 0), (13, 1, 0, 0)], "{moved:?}");
    content(13, 38, &[(0, ItemKind::IronPickaxe, 1), (1, ItemKind::LapisLazuli, 3)]);
    for (property, value) in [(0, 3), (1, 8), (2, 12)] {
        bot.receive(ClientboundContainerSetData { container_id: 13, id: property, value }).unwrap();
    }
    // Level 10 pays for the second offer (8), not the third (12).
    let ServerboundGamePacket::ContainerButtonClick(button) = wait_sent(bot, "ContainerButtonClick") else {
        unreachable!()
    };
    assert_eq!((button.container_id, button.button_id), (13, 1));
    bot.receive(ClientboundSetExperience { experience_progress: 0.0, experience_level: 8, total_experience: 100 })
        .unwrap();
    for property in 0..3 {
        bot.receive(ClientboundContainerSetData { container_id: 13, id: property, value: 0 }).unwrap();
    }
    let back = clicks(bot, 2);
    assert_eq!(back, vec![(13, 0, 0, 1), (13, 1, 0, 1)], "both shift-clicked back: {back:?}");
    let result = eval(host, "return await enchanted;");
    assert_eq!(result, json!({ "ok": true, "offer": { "slot": 1, "cost": 8 } }));
    set_block(bot, -2, 64, -1, BlockKind::Air);
}

/// A bucket filled at water: it looks at the source and uses the bucket (the server traces the look to the fluid);
/// the water bucket that comes back is what it made.
fn filling() {
    let World { host, bot } = world();
    set_block(bot, 2, 63, 2, BlockKind::Water);
    wait_js(
        host,
        "return client.world().getBlockState({ x: 2, y: 63, z: 2 })?.kind === 'water';",
        Duration::from_secs(5),
    );
    inventory(&[(36, ItemKind::Bucket, 1)]);
    bot.take_sent();
    eval(host, "globalThis.filled = skills.fillFrom(player, 'water', 'bucket', { maxDistance: 8 });");
    wait_sent(bot, "UseItem");
    inventory(&[(36, ItemKind::WaterBucket, 1)]);
    assert_eq!(eval(host, "return await filled;"), json!({ "ok": true, "made": "water_bucket" }));
    set_block(bot, 2, 63, 2, BlockKind::Stone);
}

#[test]
fn living_skills_under_simulation() {
    if !have_data() {
        return;
    }
    farming();
    fishing();
    breeding();
    trading();
    enchanting();
    filling();
}
