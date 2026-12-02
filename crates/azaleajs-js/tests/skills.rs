//! The skills (`azaleajs:skills`) and the game data behind them (`azaleajs:registry`'s recipes, drops, tags and
//! advancements, read from the 26.3 server jar) on a simulated bot: the test plays the server, answering the bot's
//! clicks with the slots a vanilla server would send, and checks every click and packet the bot sends. Also the new
//! client events: advancement progress, statistics, merchant offers and container data.
//!
//! The game data needs the server jar cached (`scripts/server.sh fetch`, or any earlier run that fetched it); without
//! it the tests say so and pass. The sections share one bot, so they run in order.

use std::sync::OnceLock;
use std::time::{Duration, Instant};

use azalea::core::entity_id::MinecraftEntityId;
use azalea::core::position::{BlockPos, Vec3};
use azalea::protocol::packets::game::{
    ClientboundAddEntity, ClientboundAwardStats, ClientboundBlockUpdate, ClientboundContainerSetContent,
    ClientboundContainerSetData, ClientboundContainerSetSlot, ClientboundMerchantOffers, ClientboundOpenScreen,
    ClientboundSetEntityData, ClientboundSystemChat, ClientboundUpdateAdvancements, ServerboundGamePacket,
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
            HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "skills".to_owned() },
        )
        .expect("host");
        let id = eval(
            &host,
            r#"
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
    bot.wait_sent(Duration::from_secs(10), |packet| variant(packet) == name)
        .unwrap_or_else(|| panic!("the bot did not send {name}"))
}

/// A click as (window, slot, button, mode).
type Click = (i32, i16, u8, u8);

fn click_of(packet: &ServerboundGamePacket) -> Option<Click> {
    match packet {
        // ClickType's discriminants are vanilla's click modes
        ServerboundGamePacket::ContainerClick(click) => {
            Some((click.container_id, click.slot_num, click.button_num, click.click_type as u8))
        }
        _ => None,
    }
}

/// Collects the bot's next `count` clicks (failing after 10 s). Only the clicks are taken: a packet the bot sent right
/// behind one (it closes a menu in the same tick as its last click) stays for the wait that follows.
fn clicks(bot: &SimulatedBot, count: usize) -> Vec<Click> {
    let mut out = Vec::new();
    let until = Instant::now() + Duration::from_secs(10);
    while out.len() < count {
        let left = until.saturating_duration_since(Instant::now());
        let packet = bot.wait_sent(left, |packet| click_of(packet).is_some());
        let Some(click) = packet.as_ref().and_then(click_of) else {
            panic!("only {} of {count} clicks: {out:?}", out.len());
        };
        out.push(click);
    }
    out
}

fn set_block(bot: &SimulatedBot, x: i32, y: i32, z: i32, kind: BlockKind) {
    bot.receive(ClientboundBlockUpdate { pos: BlockPos::new(x, y, z), block_state: kind.into() }).unwrap();
}

/// A menu's contents as the server sends them: `size` slots, the given ones filled.
fn content(container_id: i32, size: usize, items: &[(usize, ItemKind, i32)]) {
    let bot = &world().bot;
    let mut slots = vec![ItemStack::Empty; size];
    for &(slot, kind, count) in items {
        slots[slot] = ItemStack::new(kind, count);
    }
    bot.receive(ClientboundContainerSetContent {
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

/// The player's inventory (window 0, 46 slots: 36-44 the hotbar).
fn inventory(items: &[(usize, ItemKind, i32)]) {
    content(0, 46, items);
    let expected: i32 = items.iter().map(|(_, _, count)| count).sum();
    wait_js(
        &world().host,
        &format!("return client.inventory().playerItems().reduce((sum, item) => sum + item.count, 0) === {expected};"),
        Duration::from_secs(5),
    );
}

fn have_data() -> bool {
    let available = azaleajs_engine::gamedata::available_offline();
    if !available {
        eprintln!("skipped: no cached server jar (scripts/server.sh fetch)");
    }
    available
}

/// `azaleajs:registry`'s game data in JS: recipes, drops, tags, advancements, tool data.
fn registry_reads_the_jar() {
    let host = &world().host;
    let result = eval(
        host,
        r#"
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
        };
        "#,
    );
    assert_eq!(result["table"], json!([["inventory", 1, 4, true]]), "{result}");
    assert_eq!(result["pickaxe"][0], "crafting_table");
    assert_eq!(result["pickaxe"][1], json!(["XXX", " # ", " # "]));
    assert_eq!(result["pickaxe"][2], json!(["iron_ingot"]));
    assert_eq!(result["pickaxe"][3], json!(["stick"]));
    assert_eq!(result["logs"], true);
    assert_eq!(result["blockTag"], true);
    assert_eq!(result["inTag"], true);
    assert!(result["advancements"].as_u64().unwrap() > 50, "{result}");
    assert_eq!(result["stoneAge"], "Stone Age");
    assert_eq!(result["stone"], json!([{ "item": "cobblestone", "min": 1, "max": 1, "chance": 1 }]));
    assert_eq!(result["stoneByHand"], json!([]));
    assert_eq!(result["ore"], json!(["raw_iron"]));
    assert_eq!(result["sources"], true);
    assert_eq!(result["mining"], true);
    assert_eq!(result["biomes"], true);
    assert_eq!(result["noSleep"], "You can sleep only at night or during thunderstorms");
    assert_eq!(result["cached"], true, "answers are kept");
}

/// The planning half of craft, smelt and the tool choice, without clicks.
fn plans() {
    let host = &world().host;
    let result = eval(
        host,
        r#"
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
        };
        "#,
    );
    assert_eq!(
        result["table2x2"],
        json!([
            { "slot": 1, "kind": "oak_planks" }, { "slot": 2, "kind": "oak_planks" },
            { "slot": 3, "kind": "oak_planks" }, { "slot": 4, "kind": "oak_planks" }
        ])
    );
    assert_eq!(result["mixed"], Value::Null, "{result}");
    assert_eq!(result["mixedOne"], json!(["birch_planks", "oak_planks", "oak_planks", "oak_planks"]));
    assert_eq!(result["pickaxeIn2x2"], Value::Null, "a pickaxe needs the table");
    assert_eq!(
        result["pickaxe3x3"].as_array().unwrap().iter().map(|cell| cell["slot"].as_u64().unwrap()).collect::<Vec<_>>(),
        vec![1, 2, 3, 5, 8]
    );
    assert_eq!(result["missing"].as_array().unwrap().len(), 2, "{result}");
    assert_eq!(result["chosen"], "stick");
    assert_eq!(result["cooking"], "iron_ingot_from_smelting_raw_iron");
    assert_eq!(result["fuel"], json!(["coal_block", "coal", "charcoal"]));
    assert_eq!(result["toolsForIron"], json!(["stone_pickaxe"]));
    assert_eq!(result["toolsForDirt"], json!([]));
    assert_eq!(result["best"]["item"], "stone_pickaxe");
    assert_eq!(result["best"]["correct"], true);
    assert_eq!(result["bestForIron"]["correct"], false);
    assert_eq!(result["harvestIron"], false);
    assert_eq!(result["hand"], Value::Null, "a pickaxe is no faster on a log");
}

/// craft in the inventory's 2x2 grid: one log picked up, one right-clicked into the first cell, the rest put back,
/// and once the server shows the planks, shift-clicked out.
fn craft_in_the_inventory() {
    let World { host, bot } = world();
    inventory(&[(36, ItemKind::OakLog, 3)]);
    bot.take_sent();
    eval(host, "globalThis.crafted = skills.craft(player, 'oak_planks', 4);");
    assert_eq!(clicks(bot, 3), vec![(0, 36, 0, 0), (0, 1, 1, 0), (0, 36, 0, 0)]);
    set_slot(0, 0, ItemKind::OakPlanks, 4);
    let take = clicks(bot, 1);
    assert_eq!(take, vec![(0, 0, 0, 1)], "the result shift-clicked out");
    content(0, 46, &[(36, ItemKind::OakLog, 2), (37, ItemKind::OakPlanks, 4)]);
    let result = eval(host, "return await crafted;");
    assert_eq!(result["ok"], true, "{result}");
    assert_eq!(result["made"], 4, "{result}");
    assert_eq!(result["recipe"], "oak_planks");

    // Short of planks for a chest (8): nothing clicked, and what is missing said.
    bot.take_sent();
    let short = eval(host, "return await skills.craft(player, 'chest');");
    assert_eq!(short["ok"], false);
    assert_eq!(short["reason"], "missing ingredients");
    assert_eq!(short["missing"][0]["count"], 4, "{short}");
    assert!(short["missing"][0]["items"].as_array().unwrap().contains(&json!("oak_planks")), "{short}");
    assert!(bot.take_sent().iter().all(|packet| click_of(packet).is_none()));
}

/// craft on a crafting table: the table nearby is right-clicked, the grid filled in the pattern's cells (planks in
/// the top row, sticks down the middle), the pickaxe shift-clicked out and the table closed.
fn craft_on_a_table() {
    let World { host, bot } = world();
    set_block(bot, 2, 64, 0, BlockKind::CraftingTable);
    wait_js(
        host,
        "return client.world().getBlockState({ x: 2, y: 64, z: 0 })?.kind === 'crafting_table';",
        Duration::from_secs(5),
    );
    inventory(&[(36, ItemKind::OakPlanks, 3), (37, ItemKind::Stick, 2)]);
    bot.take_sent();
    eval(host, "globalThis.crafted = skills.craft(player, 'wooden_pickaxe');");
    let ServerboundGamePacket::UseItemOn(used) = wait_sent(bot, "UseItemOn") else { unreachable!() };
    assert_eq!(used.block_hit.block_pos, BlockPos::new(2, 64, 0));
    bot.receive(ClientboundOpenScreen { container_id: 7, menu_type: MenuKind::Crafting, title: "Crafting".into() })
        .unwrap();
    // crafting menu: 0 result, 1-9 grid, 10-36 inventory, 37-45 hotbar
    content(7, 46, &[(37, ItemKind::OakPlanks, 3), (38, ItemKind::Stick, 2)]);
    let filled = clicks(bot, 7);
    assert_eq!(
        filled,
        vec![(7, 37, 0, 0), (7, 1, 1, 0), (7, 2, 1, 0), (7, 3, 1, 0), (7, 38, 0, 0), (7, 5, 1, 0), (7, 8, 1, 0)],
        "the whole stack is spread, nothing to put back"
    );
    set_slot(7, 0, ItemKind::WoodenPickaxe, 1);
    assert_eq!(clicks(bot, 1), vec![(7, 0, 0, 1)]);
    content(7, 46, &[(37, ItemKind::WoodenPickaxe, 1)]);
    wait_sent(bot, "ContainerClose");
    let result = eval(host, "return await crafted;");
    assert_eq!(result["ok"], true, "{result}");
    assert_eq!(result["made"], 1, "{result}");
    set_block(bot, 2, 64, 0, BlockKind::Air);
}

/// smelt: raw iron into the furnace's top slot, coal (one burns 8) below, the ingots shift-clicked out as they come,
/// and the furnace's progress readable from its menu data.
fn smelt_in_a_furnace() {
    let World { host, bot } = world();
    set_block(bot, -2, 64, 0, BlockKind::Furnace);
    wait_js(
        host,
        "return client.world().getBlockState({ x: -2, y: 64, z: 0 })?.kind === 'furnace';",
        Duration::from_secs(5),
    );
    inventory(&[(36, ItemKind::RawIron, 2), (37, ItemKind::Coal, 3)]);
    bot.take_sent();
    eval(host, "globalThis.smelted = skills.smelt(player, 'iron_ingot', 2);");
    wait_sent(bot, "UseItemOn");
    bot.receive(ClientboundOpenScreen { container_id: 8, menu_type: MenuKind::Furnace, title: "Furnace".into() })
        .unwrap();
    // furnace menu: 0 input, 1 fuel, 2 output, 3-29 inventory, 30-38 hotbar
    content(8, 39, &[(30, ItemKind::RawIron, 2), (31, ItemKind::Coal, 3)]);
    let loaded = clicks(bot, 4);
    assert_eq!(loaded, vec![(8, 30, 0, 0), (8, 0, 0, 0), (8, 31, 0, 0), (8, 1, 1, 0)], "{loaded:?}");
    assert_eq!(clicks(bot, 1), vec![(8, 31, 0, 0)], "the other two coal put back");
    for (property, value) in [(0, 1500), (1, 1600), (2, 100), (3, 200)] {
        bot.receive(ClientboundContainerSetData { container_id: 8, id: property, value }).unwrap();
    }
    let progress = wait_js(
        host,
        "const p = client.openedContainer()?.properties(); return p && p.cookingTotalTime === 200 ? p : null;",
        Duration::from_secs(5),
    );
    assert_eq!(
        progress,
        json!({ "litTime": 1500, "litDuration": 1600, "cookingProgress": 100, "cookingTotalTime": 200 })
    );
    set_slot(8, 0, ItemKind::RawIron, 0);
    set_slot(8, 2, ItemKind::IronIngot, 2);
    assert_eq!(clicks(bot, 1), vec![(8, 2, 0, 1)]);
    content(8, 39, &[(30, ItemKind::IronIngot, 2), (31, ItemKind::Coal, 2)]);
    wait_sent(bot, "ContainerClose");
    let result = eval(host, "return await smelted;");
    assert_eq!(result["ok"], true, "{result}");
    assert_eq!(result["made"], 2, "{result}");
    let data = eval(host, "return events.filter((e) => e[0] === 'containerSetData').map((e) => e[1].property);");
    assert_eq!(data, json!([0, 1, 2, 3]));
    set_block(bot, -2, 64, 0, BlockKind::Air);
}

/// store puts part of a stack in with right clicks; withdraw takes a whole stack with a shift-click.
fn chests() {
    let World { host, bot } = world();
    set_block(bot, 0, 64, 2, BlockKind::Chest);
    wait_js(
        host,
        "return client.world().getBlockState({ x: 0, y: 64, z: 2 })?.kind === 'chest';",
        Duration::from_secs(5),
    );
    inventory(&[(36, ItemKind::Cobblestone, 10)]);
    bot.take_sent();
    eval(host, "globalThis.stored = skills.store(player, { x: 0, y: 64, z: 2 }, { cobblestone: 4 });");
    wait_sent(bot, "UseItemOn");
    bot.receive(ClientboundOpenScreen { container_id: 9, menu_type: MenuKind::Generic9x3, title: "Chest".into() })
        .unwrap();
    // a single chest: 0-26 its slots, 27-53 inventory, 54-62 hotbar
    content(9, 63, &[(54, ItemKind::Cobblestone, 10)]);
    let moved = clicks(bot, 6);
    assert_eq!(moved, vec![(9, 54, 0, 0), (9, 0, 1, 0), (9, 0, 1, 0), (9, 0, 1, 0), (9, 0, 1, 0), (9, 54, 0, 0)]);
    wait_sent(bot, "ContainerClose");
    let result = eval(host, "return await stored;");
    assert_eq!(result, json!({ "ok": true, "moved": { "cobblestone": 4 } }));

    bot.take_sent();
    eval(host, "globalThis.withdrawn = skills.withdraw(player, { x: 0, y: 64, z: 2 }, ['diamond']);");
    wait_sent(bot, "UseItemOn");
    bot.receive(ClientboundOpenScreen { container_id: 10, menu_type: MenuKind::Generic9x3, title: "Chest".into() })
        .unwrap();
    content(10, 63, &[(5, ItemKind::Diamond, 3), (54, ItemKind::Cobblestone, 6)]);
    assert_eq!(clicks(bot, 1), vec![(10, 5, 0, 1)]);
    wait_sent(bot, "ContainerClose");
    let result = eval(host, "return await withdrawn;");
    assert_eq!(result, json!({ "ok": true, "moved": { "diamond": 3 } }));
    set_block(bot, 0, 64, 2, BlockKind::Air);
}

/// mineAndCollect: the log in reach is dug (the server breaks it), the bot walks onto the drop, and stops once the
/// log is in its inventory.
fn mine_and_collect() {
    let World { host, bot } = world();
    inventory(&[]);
    set_block(bot, 2, 64, -2, BlockKind::OakLog);
    wait_js(
        host,
        "return client.world().getBlockState({ x: 2, y: 64, z: -2 })?.kind === 'oak_log';",
        Duration::from_secs(5),
    );
    bot.take_sent();
    eval(host, "globalThis.mined = skills.mineAndCollect(player, '#logs', 1, { timeoutMillis: 20000 });");
    let start = bot
        .wait_sent(Duration::from_secs(10), |packet| {
            matches!(packet, ServerboundGamePacket::PlayerAction(action) if action.action == azalea::protocol::packets::game::s_player_action::Action::StartDestroyBlock)
        })
        .expect("the dig started");
    let ServerboundGamePacket::PlayerAction(action) = start else { unreachable!() };
    assert_eq!(action.pos, BlockPos::new(2, 64, -2));
    set_block(bot, 2, 64, -2, BlockKind::Air);
    bot.receive(ClientboundAddEntity {
        id: MinecraftEntityId(500),
        uuid: uuid::Uuid::from_u128(500),
        entity_type: EntityKind::Item,
        position: Vec3::new(2.5, 64.0, -1.5),
        movement: Default::default(),
        x_rot: 0,
        y_rot: 0,
        y_head_rot: 0,
        data: 0,
    })
    .unwrap();
    // The bot walks over to the drop.
    wait_js(host, "return client.position().distanceTo({ x: 2.5, y: 64, z: -1.5 }) < 1.6;", Duration::from_secs(10));
    // picked up: in the inventory, gone from the world
    inventory(&[(36, ItemKind::OakLog, 1)]);
    bot.receive(azalea::protocol::packets::game::ClientboundRemoveEntities {
        entity_ids: vec![MinecraftEntityId(500)],
    })
    .unwrap();
    let result = eval(host, "return await mined;");
    assert_eq!(result, json!({ "ok": true, "gained": 1, "mined": 1 }), "{result}");

    // A block that needs a tool it does not have is not dug.
    set_block(bot, -2, 64, -2, BlockKind::IronOre);
    wait_js(
        host,
        "return client.world().getBlockState({ x: -2, y: 64, z: -2 })?.kind === 'iron_ore';",
        Duration::from_secs(5),
    );
    let refused = eval(host, "return await skills.mineAndCollect(player, 'iron_ore', 1, { maxDistance: 8 });");
    assert_eq!(refused["reason"], "needs a tool", "{refused}");
    assert_eq!(refused["tools"], json!(["stone_pickaxe"]));
    set_block(bot, -2, 64, -2, BlockKind::Air);
}

/// sleep: the bed is right-clicked; the bot lies down (its sleeping position in its entity data), waits, and gets up
/// with the Leave Bed command; a refusal on the action bar is the reason.
fn sleeping() {
    use azalea::entity::{EntityDataItem, EntityDataValue, EntityMetadataItems};
    let World { host, bot } = world();
    set_block(bot, -2, 64, 2, BlockKind::RedBed);
    wait_js(
        host,
        "return client.world().getBlockState({ x: -2, y: 64, z: 2 })?.kind === 'red_bed';",
        Duration::from_secs(5),
    );
    bot.take_sent();
    eval(host, "globalThis.slept = skills.sleep(player, { waitMillis: 300 });");
    let ServerboundGamePacket::UseItemOn(used) = wait_sent(bot, "UseItemOn") else { unreachable!() };
    assert_eq!(used.block_hit.block_pos, BlockPos::new(-2, 64, 2));
    let sleeping_at = |position: Option<BlockPos>| ClientboundSetEntityData {
        id: MinecraftEntityId(0),
        packed_items: EntityMetadataItems(vec![EntityDataItem {
            index: 14,
            value: EntityDataValue::OptionalBlockPos(position),
        }]),
    };
    bot.receive(sleeping_at(Some(BlockPos::new(-2, 64, 2)))).unwrap();
    wait_js(host, "return client.sleepingPosition()?.x === -2;", Duration::from_secs(5));
    // (the walk to the bed may have sent sprint commands)
    bot.wait_sent(Duration::from_secs(10), |packet| {
        matches!(packet, ServerboundGamePacket::PlayerCommand(command) if command.action == azalea::protocol::packets::game::s_player_command::Action::StopSleeping)
    })
    .expect("the bot left the bed");
    bot.receive(sleeping_at(None)).unwrap();
    let result = eval(host, "const r = await slept; return { ok: r.ok, morning: r.morning, bed: r.bed.toString() };");
    assert_eq!(result, json!({ "ok": true, "morning": false, "bed": "(-2, 64, 2)" }));

    eval(host, "globalThis.slept = skills.sleep(player, { waitMillis: 300 });");
    wait_sent(bot, "UseItemOn");
    bot.receive(ClientboundSystemChat {
        content: "You can sleep only at night or during thunderstorms".into(),
        overlay: true,
    })
    .unwrap();
    let refused = eval(host, "return await slept;");
    assert_eq!(refused["ok"], false);
    assert_eq!(refused["reason"], "not night", "{refused}");
    set_block(bot, -2, 64, 2, BlockKind::Air);
}

/// The new events: advancement progress (the tree on joining, then a criterion done), statistics on request, a
/// merchant's offers on its menu.
fn advancement_stats_and_trade_events() {
    use azalea::Identifier;
    use azalea::protocol::packets::game::c_award_stats::Stat;
    use azalea::protocol::packets::game::c_merchant_offers::{DataComponentExactPredicate, ItemCost, MerchantOffer};
    use azalea::protocol::packets::game::c_update_advancements::{
        Advancement, AdvancementHolder, CriterionProgress, PositionedAdvancement,
    };
    let World { host, bot } = world();
    let progress = |done: Option<u64>| {
        let mut criteria = std::collections::HashMap::new();
        criteria.insert("crafting_table".to_owned(), CriterionProgress { date: done });
        let mut map = indexmap::IndexMap::new();
        map.insert(Identifier::new("minecraft:story/root"), criteria);
        map
    };
    bot.receive(ClientboundUpdateAdvancements {
        should_reset: true,
        added: vec![PositionedAdvancement {
            advancement: AdvancementHolder {
                id: Identifier::new("minecraft:story/root"),
                value: Advancement {
                    parent_id: None,
                    display: None,
                    requirements: vec![vec!["crafting_table".to_owned()]],
                    sends_telemetry_event: false,
                },
            },
            x: 0.0,
            y: 0.0,
        }],
        removed: vec![],
        progress: progress(None),
        show_advancements: false,
    })
    .unwrap();
    wait_js(host, "return client.advancements.get('story/root')?.done === false;", Duration::from_secs(5));
    bot.receive(ClientboundUpdateAdvancements {
        should_reset: false,
        added: vec![],
        removed: vec![],
        progress: progress(Some(1_700_000_000_000)),
        show_advancements: false,
    })
    .unwrap();
    let done = wait_js(host, "return events.find((e) => e[0] === 'advancement') ?? null;", Duration::from_secs(5));
    assert_eq!(done[1]["id"], "story/root");
    assert_eq!(done[1]["done"], true);
    let first = eval(host, "return events.find((e) => e[0] === 'updateAdvancements')[1];");
    assert_eq!(first["reset"], true);
    assert_eq!(first["added"][0]["requirements"], json!([["crafting_table"]]));
    assert_eq!(first["progress"]["story/root"]["crafting_table"], Value::Null);
    assert_eq!(eval(host, "return events.filter((e) => e[0] === 'advancement').length;"), json!(1));

    bot.take_sent();
    eval(host, "globalThis.statsAsked = client.requestStats(5000);");
    let ServerboundGamePacket::ClientCommand(asked) = wait_sent(bot, "ClientCommand") else { unreachable!() };
    assert_eq!(asked.action, azalea::protocol::packets::game::s_client_command::Action::RequestStats);
    let mut stats = std::collections::HashMap::new();
    stats.insert(Stat::Mined(BlockKind::Stone), 5);
    stats.insert(Stat::Custom(azalea::registry::builtin::CustomStat::Jump), 3);
    bot.receive(ClientboundAwardStats { stats }).unwrap();
    let answered =
        eval(host, "const s = await statsAsked; return { stone: s.get('mined:stone'), jumps: s.get('custom:jump') };");
    assert_eq!(answered, json!({ "stone": 5, "jumps": 3 }));

    bot.receive(ClientboundOpenScreen { container_id: 11, menu_type: MenuKind::Merchant, title: "Farmer".into() })
        .unwrap();
    let cost = |item: ItemKind, count: i32| ItemCost {
        item,
        count,
        components: DataComponentExactPredicate { expected: vec![] },
    };
    bot.receive(ClientboundMerchantOffers {
        container_id: 11,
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
    let offers = wait_js(host, "return client.openedContainer()?.offers ?? null;", Duration::from_secs(5));
    assert_eq!(offers[0]["costA"], json!({ "item": "wheat", "count": 20 }));
    assert_eq!(offers[0]["result"], json!({ "item": "emerald", "count": 1 }));
    assert_eq!(offers[0]["costB"], Value::Null);
    let event = eval(host, "return events.find((e) => e[0] === 'merchantOffers')[1];");
    assert_eq!((event["id"].as_u64(), event["level"].as_u64()), (Some(11), Some(1)));
    eval(host, "client.closeContainer();");
}

#[test]
fn skills_under_simulation() {
    // The events need no game data.
    advancement_stats_and_trade_events();
    if !have_data() {
        return;
    }
    registry_reads_the_jar();
    plans();
    craft_in_the_inventory();
    craft_on_a_table();
    smelt_in_a_furnace();
    chests();
    mine_and_collect();
    sleeping();
}
