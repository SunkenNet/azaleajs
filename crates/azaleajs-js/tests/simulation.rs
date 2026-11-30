//! The bot API (`azaleajs:client`'s Client) under simulation: a bot with no server (azalea's networkless connection,
//! the packets its simulation harness uses), driven through the whole path a script sees. Clientbound packets go in,
//! azalea's events must come out in JavaScript; JavaScript calls the client's methods, and the bot must send the
//! packets a vanilla client would.
//!
//! One section per group of the API (requirement 6 of docs/GOAL.md): events, state, actions, the path finder, and the
//! data modules (vec3, registry, text, block). They share one bot, so they run in order.

use std::sync::OnceLock;
use std::time::{Duration, Instant};

use azalea::core::entity_id::{MinecraftEntityId, OptionalEntityId};
use azalea::core::position::{BlockPos, Vec3};
use azalea::protocol::packets::game::c_commands::{BrigadierNodeStub, NodeType};
use azalea::protocol::packets::game::{
    ClientboundAddEntity, ClientboundBlockUpdate, ClientboundCommandSuggestions, ClientboundCommands,
    ClientboundContainerClose, ClientboundContainerSetContent, ClientboundDamageEvent, ClientboundOpenScreen,
    ClientboundPlayerCombatKill, ClientboundRemoveEntities, ClientboundResourcePackPush, ClientboundSetHealth,
    ClientboundSetTime, ClientboundSystemChat, ServerboundGamePacket,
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

/// One simulated bot shared by the tests of this file (joining takes a second; the tests read different things).
fn world() -> &'static World {
    static WORLD: OnceLock<World> = OnceLock::new();
    WORLD.get_or_init(|| {
        let engine = Engine::start_simulated().expect("engine");
        let host = Host::start(
            engine.clone(),
            HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "simulation".to_owned() },
        )
        .expect("host");
        let id = eval(
            &host,
            r#"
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
            return client._id;
            "#,
        );
        let id = id.as_u64().expect("bot id");
        let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
        bot.join_world(0, 0).expect("join");
        wait_js(&host, "return events.some((e) => e[0] === 'spawn');", Duration::from_secs(10));
        World { host, bot }
    })
}

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(30)).expect("eval")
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

fn event_seen(host: &Host, name: &str) -> Value {
    wait_js(host, &format!("return events.find((e) => e[0] === '{name}') ?? null;"), Duration::from_secs(5))
}

fn variant(packet: &ServerboundGamePacket) -> String {
    let debug = format!("{packet:?}");
    debug.split(['(', ' ', '{']).next().unwrap_or_default().to_owned()
}

fn wait_sent(bot: &SimulatedBot, name: &str) -> ServerboundGamePacket {
    bot.wait_sent(Duration::from_secs(5), |packet| variant(packet) == name)
        .unwrap_or_else(|| panic!("the bot did not send {name}"))
}

fn events_reach_javascript() {
    let world = world();
    let host = &world.host;
    let bot = &world.bot;
    for name in ["login", "spawn"] {
        event_seen(host, name);
    }
    wait_js(host, "return (globalThis.ticks ?? 0) > 5;", Duration::from_secs(5));

    // azalea's ChatPacket: the whole message, and the sender and content split out of it.
    bot.receive(ClientboundSystemChat { content: "<alex> hello sim_bot".into(), overlay: false }).unwrap();
    let chat = event_seen(host, "chat");
    assert_eq!(chat[1]["message"], "<alex> hello sim_bot");
    assert_eq!(chat[1]["sender"], "alex");
    assert_eq!(chat[1]["content"], "hello sim_bot");
    assert_eq!(chat[1]["kind"], "system");

    bot.receive(ClientboundSetHealth { health: 13.0, food: 17, saturation: 2.0 }).unwrap();
    let health = event_seen(host, "setHealth");
    assert_eq!(health[1]["food"], 17);

    bot.receive(ClientboundAddEntity {
        id: MinecraftEntityId(77),
        uuid: uuid::Uuid::from_u128(77),
        entity_type: EntityKind::Zombie,
        position: Vec3::new(3.5, 64.0, 2.5),
        movement: Default::default(),
        x_rot: 0,
        y_rot: 0,
        y_head_rot: 0,
        data: 0,
    })
    .unwrap();
    let spawned = event_seen(host, "addEntity");
    assert_eq!(spawned[1]["kind"], "zombie");
    assert_eq!(spawned[1]["category"], "hostile");
    // One entity by its id, looked up alone (no copy of the whole world), as of the last tick; never the bot itself.
    let found = wait_js(
        host,
        "const e = client.entity(77); return e ? { kind: e.kind, x: e.position.x } : null;",
        Duration::from_secs(5),
    );
    assert_eq!(found["kind"], "zombie");
    assert_eq!(found["x"], 3.5);
    assert_eq!(eval(host, "return client.entity(client.entityId());"), Value::Null);
    assert_eq!(eval(host, "return client.entity(424242);"), Value::Null);

    // The tab list: a player added, then its latency updated. azalea's TabListResource takes the changed entries
    // (patch 0010) instead of a copy of the whole list per packet.
    {
        use azalea::protocol::packets::game::ClientboundPlayerInfoUpdate;
        use azalea::protocol::packets::game::c_player_info_update::{ActionEnumSet, PlayerInfoEntry};
        let actions = |add_player: bool| ActionEnumSet {
            add_player,
            initialize_chat: false,
            update_game_mode: add_player,
            update_listed: add_player,
            update_latency: true,
            update_display_name: false,
            update_list_order: false,
            update_hat: false,
        };
        let mut entry = PlayerInfoEntry { latency: 12, listed: true, ..Default::default() };
        entry.profile.uuid = uuid::Uuid::from_u128(5);
        entry.profile.name = "alex".to_owned();
        bot.receive(ClientboundPlayerInfoUpdate { actions: actions(true), entries: vec![entry.clone()] }).unwrap();
        let added = event_seen(host, "addPlayer");
        assert_eq!(added[1]["username"], "alex");
        entry.latency = 34;
        bot.receive(ClientboundPlayerInfoUpdate { actions: actions(false), entries: vec![entry] }).unwrap();
        wait_js(host, "return client.tabList().get('alex')?.latency === 34;", Duration::from_secs(5));
        let ecs = bot.client.ecs.read();
        let resource = ecs.resource::<azalea::local_player::TabListResource>();
        assert_eq!(resource.get(&uuid::Uuid::from_u128(5)).map(|info| info.latency), Some(34));
    }

    bot.receive(ClientboundDamageEvent {
        entity_id: MinecraftEntityId(77),
        source_type_id: 0,
        source_cause_id: OptionalEntityId(None),
        source_direct_id: OptionalEntityId(None),
        source_position: None,
    })
    .unwrap();
    let damage = event_seen(host, "damageEvent");
    assert_eq!(damage[1]["id"], 77);

    bot.receive(ClientboundBlockUpdate { pos: BlockPos::new(2, 64, 2), block_state: BlockKind::OakPlanks.into() })
        .unwrap();
    wait_js(
        host,
        "return events.find((e) => e[0] === 'blockUpdate' && e[1].kind === 'oak_planks') ?? null;",
        Duration::from_secs(5),
    );

    bot.receive(ClientboundOpenScreen { container_id: 5, menu_type: MenuKind::Generic9x3, title: "Loot".into() })
        .unwrap();
    let opened = event_seen(host, "openScreen");
    assert_eq!(opened[1]["id"], 5);
    assert_eq!(opened[1]["title"], "Loot");
    let container = event_seen(host, "containerOpen");
    assert_eq!(container[1]["kind"], "generic_9x3");
    bot.receive(ClientboundContainerClose { container_id: 5 }).unwrap();
    event_seen(host, "containerClose");

    bot.receive(ClientboundSetTime { game_time: 1000, clock_updates: Default::default() }).unwrap();
    let time = event_seen(host, "setTime");
    assert_eq!(time[1]["gameTime"], 1000);
    // 26.3 sends the day clock only now and then: between updates the day moves on at the clock's rate, and a
    // SetTime without one does not reset it (`time set night` with the daylight cycle off stays night).
    {
        use azalea::protocol::packets::game::c_set_time::ClockState;
        use azalea::registry::DataRegistry;
        use azalea::registry::data::WorldClock;
        let clock = |total_ticks: u64, rate: f32| {
            let mut updates = indexmap::IndexMap::new();
            updates.insert(WorldClock::new_raw(0), ClockState { total_ticks, partial_tick: 0.0, rate });
            updates
        };
        bot.receive(ClientboundSetTime { game_time: 1100, clock_updates: clock(109_000, 0.0) }).unwrap();
        wait_js(host, "return client.time.dayTime === 109000;", Duration::from_secs(5));
        bot.receive(ClientboundSetTime { game_time: 1120, clock_updates: Default::default() }).unwrap();
        let held = wait_js(host, "return client.time.gameTime === 1120 ? client.time : null;", Duration::from_secs(5));
        assert_eq!(held["dayTime"], 109_000, "a frozen clock holds: {held}");
        bot.receive(ClientboundSetTime { game_time: 1200, clock_updates: clock(2000, 1.0) }).unwrap();
        bot.receive(ClientboundSetTime { game_time: 1240, clock_updates: Default::default() }).unwrap();
        let running =
            wait_js(host, "return client.time.gameTime === 1240 ? client.time : null;", Duration::from_secs(5));
        assert_eq!(running["dayTime"], 2040, "a running clock moves on with the game: {running}");
    }

    bot.receive(ClientboundRemoveEntities { entity_ids: vec![MinecraftEntityId(77)] }).unwrap();
    let removed = event_seen(host, "removeEntities");
    assert_eq!(removed[1]["ids"], json!([77]));

    // The command tree, in azalea's node shape: a root with one executable literal.
    bot.receive(ClientboundCommands {
        entries: vec![
            BrigadierNodeStub {
                is_executable: false,
                children: vec![1],
                redirect_node: None,
                node_type: NodeType::Root,
                is_restricted: false,
            },
            BrigadierNodeStub {
                is_executable: true,
                children: vec![],
                redirect_node: None,
                node_type: NodeType::Literal { name: "spawn".to_owned() },
                is_restricted: false,
            },
        ],
        root_index: 0,
    })
    .unwrap();
    let commands = event_seen(host, "commands");
    assert_eq!(commands[1]["rootIndex"], 0);
    assert_eq!(commands[1]["entries"][1]["name"], "spawn");
    assert_eq!(commands[1]["entries"][1]["isExecutable"], true);

    // A server resource pack is accepted, as a player who clicks "Yes" (azalea's AcceptResourcePacksPlugin).
    bot.take_sent();
    bot.receive(ClientboundResourcePackPush {
        id: uuid::Uuid::from_u128(5),
        url: "https://example.invalid/pack.zip".to_owned(),
        hash: String::new(),
        required: true,
        prompt: None,
    })
    .unwrap();
    wait_sent(bot, "ResourcePack");

    // Death, then the automatic respawn (azalea's AutoRespawnPlugin): the bot asks to respawn by itself.
    // A vanilla death is health 0 and then PlayerCombatKill; azalea raises a death for each, and it is one death.
    bot.receive(ClientboundSetHealth { health: 0.0, food: 17, saturation: 0.0 }).unwrap();
    bot.receive(ClientboundPlayerCombatKill { player_id: MinecraftEntityId(0), message: "sim_bot fell".into() })
        .unwrap();
    event_seen(host, "death");
    std::thread::sleep(Duration::from_millis(300));
    let deaths = eval(host, "return events.filter((e) => e[0] === 'death').length;");
    assert_eq!(deaths, json!(1), "one death, one event");
    wait_sent(bot, "ClientCommand");
}

fn state_reads_the_engine() {
    let world = world();
    let host = &world.host;
    let state = wait_js(
        host,
        r#"
        const p = client.position();
        if (Math.abs(p.x - 0.5) > 0.01 || Math.abs(p.z - 0.5) > 0.01) return null;
        const { registry } = await import('azaleajs:registry');
        return { x: p.x, y: p.y, z: p.z, onGround: client.physics().onGround, mode: client.gameMode(),
          below: client.world().getBlockState(p.offset(0, -1, 0))?.kind, username: client.username(),
          version: registry().version, eyes: client.eyePosition().y - p.y };
        "#,
        Duration::from_secs(5),
    );
    assert_eq!(state["below"], "stone");
    assert_eq!(state["username"], "sim_bot");
    assert_eq!(state["mode"], "survival");
    assert_eq!(state["version"], "26.3");
    assert!((state["eyes"].as_f64().unwrap() - 1.62).abs() < 0.01, "{state}");

    world.bot.receive(ClientboundSetHealth { health: 11.0, food: 9, saturation: 0.0 }).unwrap();
    let vitals = wait_js(
        host,
        "return client.health() === 11 ? { health: client.health(), food: client.hunger().food } : null;",
        Duration::from_secs(5),
    );
    assert_eq!(vitals["food"], 9);

    world
        .bot
        .receive(ClientboundContainerSetContent {
            container_id: 0,
            state_id: 1,
            items: (0..46)
                .map(|slot| {
                    if slot == 36 {
                        ItemStack::new(ItemKind::Bread, 5)
                    } else if slot == 37 {
                        ItemStack::new(ItemKind::IronSword, 1)
                    } else {
                        ItemStack::Empty
                    }
                })
                .collect(),
            carried_item: ItemStack::Empty,
        })
        .unwrap();
    let inventory = wait_js(
        host,
        "const items = client.inventory().playerItems(); return items.length === 2 ? { kinds: items.map((i) => i.kind).sort(), held: client.heldItem()?.kind, count: client.inventory().count('bread'), food: client.heldItem()?.food } : null;",
        Duration::from_secs(5),
    );
    assert_eq!(inventory["kinds"], json!(["bread", "iron_sword"]));
    assert_eq!(inventory["food"], 5);
    assert_eq!(inventory["held"], "bread");
    assert_eq!(inventory["count"], 5);

    world
        .bot
        .receive(ClientboundAddEntity {
            id: MinecraftEntityId(88),
            uuid: uuid::Uuid::from_u128(88),
            entity_type: EntityKind::Cow,
            position: Vec3::new(-4.5, 64.0, 0.5),
            movement: Default::default(),
            x_rot: 0,
            y_rot: 0,
            y_head_rot: 0,
            data: 0,
        })
        .unwrap();
    let nearest = wait_js(
        host,
        "const cow = client.nearestEntity((e) => e.kind === 'cow'); return cow ? { id: cow.id, category: cow.category, x: cow.position.x } : null;",
        Duration::from_secs(5),
    );
    assert_eq!(nearest["id"], 88);
    assert_eq!(nearest["category"], "animal");
    let found = eval(host, "return client.world().findBlocks(['stone'], { maxDistance: 4, count: 3 }).length;");
    assert_eq!(found, json!(3));
}

fn actions_send_vanilla_packets() {
    let world = world();
    let host = &world.host;
    let bot = &world.bot;
    wait_js(host, "const y = client.position().y; return y > 63.9 && y < 64.5;", Duration::from_secs(5));
    bot.take_sent();

    eval(host, "client.chat('hello from the simulation');");
    wait_sent(bot, "Chat");
    eval(host, "client.sendCommand('help');");
    wait_sent(bot, "ChatCommand");

    eval(host, "client.setDirection(90, 20); await client.waitTicks(1);");
    // A turn on its own is MovePlayerRot; on the tick of the position heartbeat vanilla folds it into MovePlayerPosRot.
    bot.wait_sent(Duration::from_secs(5), |packet| {
        matches!(variant(packet).as_str(), "MovePlayerRot" | "MovePlayerPosRot")
    })
    .expect("the bot did not send its new rotation");
    // azalea rounds a rotation to what a mouse can turn by, as vanilla does (20 becomes 19.95).
    let direction = wait_js(
        host,
        "const d = client.direction(); return Math.abs(d.yRot - 90) < 0.1 ? d : null;",
        Duration::from_secs(5),
    );
    assert!((direction["xRot"].as_f64().unwrap() - 20.0).abs() < 0.1, "{direction}");

    eval(host, "client.walk('forward');");
    wait_sent(bot, "PlayerInput");
    wait_sent(bot, "MovePlayerPos");
    eval(host, "client.stopMoving();");

    // azalea swings the arm with the punch packet, as vanilla's swing does.
    eval(host, "client.swingArm();");
    wait_sent(bot, "Punch");

    eval(host, "client.setSelectedHotbarSlot(3);");
    wait_sent(bot, "SetCarriedItem");

    eval(host, "client.startUseItem();");
    wait_sent(bot, "UseItem");

    // useItem() uses the held item even when a block is in front (startUseItem() would click the block).
    eval(host, "client.useItem();");
    wait_sent(bot, "UseItem");

    eval(host, "await client.blockInteract(client.position().offset(1, -1, 0));");
    wait_sent(bot, "UseItemOn");

    eval(host, "client.mine(client.position().offset(1, -1, 0)).catch(() => {});");
    let action = wait_sent(bot, "PlayerAction");
    let ServerboundGamePacket::PlayerAction(action) = action else { unreachable!() };
    assert_eq!(action.action, azalea::protocol::packets::game::s_player_action::Action::StartDestroyBlock);

    eval(host, "client.containerClick(36, 0, 0);");
    wait_sent(bot, "ContainerClick");

    eval(host, "client.respawn();");
    wait_sent(bot, "ClientCommand");

    // A dialog's custom action: custom_click_action with the action's id and the inputs as an NBT payload.
    eval(
        host,
        "const { Dialogs } = await import('azaleajs:dialogs'); const nbt = await import('azaleajs:nbt'); new Dialogs(null).sendCustomClick(client, 'azaleajs:pick', nbt.comp({ choice: nbt.string('north') }));",
    );
    let click = wait_sent(bot, "CustomClickAction");
    let ServerboundGamePacket::CustomClickAction(click) = click else { unreachable!() };
    assert_eq!(click.id.to_string(), "azaleajs:pick");
    assert!(format!("{:?}", click.payload).contains("north"), "{:?}", click.payload);

    eval(host, "globalThis.tab = client.commandSuggestions('/he', 3000);");
    let request = wait_sent(bot, "CommandSuggestion");
    let ServerboundGamePacket::CommandSuggestion(request) = request else { unreachable!() };
    let range = azalea::brigadier::context::StringRange::new(1, 3);
    let suggestions = azalea::brigadier::suggestion::Suggestions::new(
        range,
        vec![azalea::brigadier::suggestion::Suggestion::new(range, "help")],
    );
    bot.receive(ClientboundCommandSuggestions { id: request.id, suggestions }).unwrap();
    let matches = eval(host, "return await tab;");
    assert_eq!(matches, json!(["help"]));

    eval(host, "globalThis.cow = client.nearestEntity((e) => e.kind === 'cow'); if (cow) client.attack(cow);");
    let attacked = eval(host, "return Boolean(cow);");
    if attacked == json!(true) {
        bot.wait_sent(Duration::from_secs(5), |packet| matches!(variant(packet).as_str(), "Attack" | "Interact"))
            .expect("the bot attacked the cow");
    }
}

// Vanilla kicks a player "for spamming" when its chat counter (+20 a line or command, -1 a server tick) passes 200.
// The client keeps to that budget in server ticks: a burst sends what fits and holds the rest until the server's game
// time has moved on.
fn chat_keeps_to_the_spam_budget() {
    let world = world();
    let host = &world.host;
    let bot = &world.bot;
    bot.receive(ClientboundSetTime { game_time: 5000, clock_updates: Default::default() }).unwrap();
    wait_js(host, "return client.time.gameTime === 5000;", Duration::from_secs(5));
    bot.take_sent();
    let pending = eval(host, "for (let i = 0; i < 12; i++) client.chat('burst ' + i); return client.pendingChat();");
    assert_eq!(pending, json!(3));
    std::thread::sleep(Duration::from_millis(300));
    let sent = bot.take_sent().iter().filter(|packet| variant(packet) == "Chat").count();
    assert_eq!(sent, 9, "180 of budget is 9 lines");
    bot.receive(ClientboundSetTime { game_time: 5060, clock_updates: Default::default() }).unwrap();
    wait_js(host, "return client.pendingChat() === 0;", Duration::from_secs(5));
    std::thread::sleep(Duration::from_millis(300));
    let later = bot.take_sent().iter().filter(|packet| variant(packet) == "Chat").count();
    assert_eq!(later, 3, "60 server ticks give back room for 3");
    // A long stretch of server time empties the counter again for the sections after this one.
    bot.receive(ClientboundSetTime { game_time: 6000, clock_updates: Default::default() }).unwrap();
    wait_js(host, "return client.time.gameTime === 6000;", Duration::from_secs(5));
}

/// Runs `code` and waits for the first packet it makes the bot send that `matches` accepts.
fn sends(
    world: &World,
    code: &str,
    what: &str,
    matches: impl Fn(&ServerboundGamePacket) -> bool,
) -> ServerboundGamePacket {
    world.bot.take_sent();
    eval(&world.host, code);
    world
        .bot
        .wait_sent(Duration::from_secs(5), matches)
        .unwrap_or_else(|| panic!("{code}: the bot did not send {what}"))
}

/// azalea ends every client tick with ServerboundClientTickEnd, as vanilla does (the server counts ticks by it): in a
/// window of N ticks the bot sends about N of them.
fn client_tick_end_every_tick() {
    let world = world();
    let host = &world.host;
    world.bot.take_sent();
    let start = eval(host, "return globalThis.ticks;").as_u64().expect("ticks");
    wait_js(host, &format!("return globalThis.ticks >= {};", start + 60), Duration::from_secs(10));
    let end = eval(host, "return globalThis.ticks;").as_u64().expect("ticks");
    let sent = world.bot.take_sent();
    let tick_ends =
        sent.iter().filter(|packet| matches!(packet, ServerboundGamePacket::ClientTickEnd(_))).count() as i64;
    let ticks = (end - start) as i64;
    println!("ClientTickEnd: {tick_ends} packets in {ticks} ticks");
    // The window's edges can each hold one tick whose packet fell on the other side of a take_sent.
    assert!((tick_ends - ticks).abs() <= 2, "{tick_ends} ClientTickEnd packets in {ticks} ticks");
    assert!(ticks >= 60, "{ticks}");
}

fn pathfinder_walks_the_floor() {
    let world = world();
    let host = &world.host;
    let result = eval(
        host,
        r#"
        const { XZRadiusGoal } = await import('azaleajs:client');
        const start = client.position();
        const goal = new XZRadiusGoal(start.x + 6, start.z + 4, 1);
        client.startGoto(goal);
        await client.waitTicks(4);
        const state = client.pathfinderState();
        const result = await client.goto(goal);
        return { moved: start.distanceTo(client.position()), planned: state.hasGoal, reached: result.reached };
        "#,
    );
    assert!(result["moved"].as_f64().unwrap() > 5.0, "{result}");
    assert_eq!(result["planned"], true);
    assert_eq!(result["reached"], true);

    // A brain stops what it did and starts a walk in the same tick (a stop, then a goto, from a bot standing still):
    // the walk must not be lost to the stop (patches/azalea/0006: the bot stood "calculating" until it stalled).
    let again = eval(
        host,
        r#"
        const { XZRadiusGoal } = await import('azaleajs:client');
        const start = client.position();
        client.stopPathfinding(true);
        const walking = client.goto(new XZRadiusGoal(start.x - 5, start.z - 3, 1));
        const result = await Promise.race([walking, new Promise((resolve) => setTimeout(() => resolve({ reached: 'timeout' }), 8000))]);
        const state = client.pathfinderState();
        return { reached: result.reached, moved: start.distanceTo(client.position()), calculating: state.calculating };
        "#,
    );
    assert_eq!(again["reached"], true, "{again}");
    assert!(again["moved"].as_f64().unwrap() > 4.0, "{again}");
    assert_eq!(again["calculating"], false, "{again}");
    world.bot.wait_sent(Duration::from_secs(1), |packet| variant(packet) == "MovePlayerPos");
    // The path counters: route searches (not goals), and the nodes they expanded.
    let stats = &host.shared.engine.stats;
    let searches = stats.get("paths_found") + stats.get("paths_partial") + stats.get("paths_none");
    assert!(stats.get("paths_found") >= 1, "no complete path counted ({searches} searches)");
    assert!(stats.get("path_nodes") >= searches, "path_nodes {} for {searches} searches", stats.get("path_nodes"));
    // The planner time (`plan=` on the progress line) is the route searches' time; no GOAP brain runs here.
    assert!(stats.get("plan_ns") > 0, "plan_ns {} after {searches} route searches", stats.get("plan_ns"));
    // `moves` are body packets sent: at least the position packets of the walk.
    assert!(
        stats.get("moves") >= stats.get("position_packets"),
        "moves {} < position packets {}",
        stats.get("moves"),
        stats.get("position_packets")
    );
    assert!(stats.get("moves") > 0);
}

fn data_modules() {
    let world = world();
    let host = &world.host;
    let result = eval(
        host,
        r#"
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
        };
        "#,
    );
    assert_eq!(result["vec"], "(2, 3, 4)");
    assert_eq!(result["floored"], "(1, -1, 3)");
    assert_eq!(result["bread"], 5);
    assert_eq!(result["zombie"], "hostile");
    assert_eq!(result["text"], "ab");
    assert_eq!(result["stone"], "stone");
    assert_eq!(result["stoneShape"], "block");
    assert_eq!(result["air"], true);
    assert_eq!(result["sword"], 1);
}

/// The Player verbs archetypes use, on azalea's client: waitForWindow / openWindow / windowSlots / closeWindow, hold
/// and the control states, and the `player.bot` subset.
fn player_verbs() {
    let world = world();
    let host = &world.host;
    let bot = &world.bot;
    eval(
        host,
        r#"
        const { Player } = await import('azaleajs:player');
        const player = new Player({ name: 'sim_bot' });
        player.client = client;
        globalThis.testPlayer = player;
        globalThis.pendingWindow = player.waitForWindow(5000);
        "#,
    );
    bot.receive(ClientboundOpenScreen { container_id: 6, menu_type: MenuKind::Generic9x3, title: "Shop".into() })
        .unwrap();
    bot.receive(ClientboundContainerSetContent {
        container_id: 6,
        state_id: 2,
        items: (0..63)
            .map(|slot| if slot == 0 { ItemStack::new(ItemKind::Diamond, 2) } else { ItemStack::Empty })
            .collect(),
        carried_item: ItemStack::Empty,
    })
    .unwrap();
    let opened = eval(
        host,
        "const menu = await pendingWindow; return { id: menu?.id ?? null, open: testPlayer.openWindow?.id ?? null, title: menu?.title ?? null, slots: testPlayer.windowSlots() };",
    );
    assert_eq!(opened["id"], 6, "{opened}");
    assert_eq!(opened["open"], 6, "{opened}");
    assert_eq!(opened["title"], "Shop");
    let slots = opened["slots"].as_array().unwrap();
    assert_eq!(slots.len(), 1, "{opened}");
    assert_eq!(slots[0]["slot"], 0);
    assert_eq!(slots[0]["name"], "diamond");
    assert_eq!(slots[0]["kind"], "diamond");
    assert_eq!(slots[0]["count"], 2);
    assert!(slots[0]["label"].is_string() && slots[0]["lore"].is_array(), "{opened}");
    bot.take_sent();
    eval(host, "testPlayer.closeWindow();");
    wait_sent(bot, "ContainerClose");
    assert_eq!(eval(host, "return testPlayer.openWindow;"), Value::Null);
    // waitForWindow resolves null when nothing opens in time.
    assert_eq!(eval(host, "return await testPlayer.waitForWindow(200);"), Value::Null);

    // hold: a mineflayer control held for a while, then let go.
    bot.take_sent();
    eval(host, "globalThis.held = testPlayer.hold('forward', 400);");
    wait_sent(bot, "PlayerInput");
    let controls = eval(
        host,
        "const during = testPlayer.getControlState('forward'); await held; return [during, testPlayer.getControlState('forward')];",
    );
    assert_eq!(controls, json!([true, false]));
    let refused = eval(
        host,
        "try { testPlayer.setControlState('fly', true); return null; } catch (error) { return error.message; }",
    );
    assert!(refused.as_str().unwrap().contains("no control"), "{refused}");

    // walk(goal, timeoutMillis): the path finder to a goal, 'arrived'; a walk the time runs out on says so.
    // The goals stay on the floor join_world lays: chunk 0, 0 (x and z 0 to 15).
    let walked = eval(
        host,
        r#"
        const { XZRadiusGoal } = await import('azaleajs:client');
        const start = client.position();
        const outcome = await testPlayer.walk(new XZRadiusGoal(8.5, 5.5, 1), 15000);
        const there = client.position();
        const timedOut = await testPlayer.walk(new XZRadiusGoal(start.x + 400, start.z, 1), 300);
        return { outcome, moved: start.distanceTo(there), timedOut };
        "#,
    );
    assert_eq!(walked["outcome"], "arrived", "{walked}");
    assert!(walked["moved"].as_f64().unwrap() > 3.0 && walked["moved"].as_f64().unwrap() < 20.0, "{walked}");
    assert_eq!(walked["timedOut"], "timeout", "{walked}");
    // nudgeWhenStuck: on 'stuck' a jump back (jump and back held 350 ms, sent as the player's input), on anything else
    // nothing.
    bot.take_sent();
    let nudged = eval(
        host,
        r#"
        testPlayer.nudgeWhenStuck('timeout');
        const ignored = [testPlayer.getControlState('jump'), testPlayer.getControlState('back')];
        testPlayer.nudgeWhenStuck('stuck');
        const during = [testPlayer.getControlState('jump'), testPlayer.getControlState('back')];
        await new Promise((resolve) => setTimeout(resolve, 500));
        return { ignored, during, after: [testPlayer.getControlState('jump'), testPlayer.getControlState('back')] };
        "#,
    );
    assert_eq!(nudged, json!({ "ignored": [false, false], "during": [true, true], "after": [false, false] }));
    wait_sent(bot, "PlayerInput");

    // player.bot: mineflayer's angles (yaw PI/2 faces west, azalea's yRot 90) and state.
    bot.take_sent();
    let state = eval(
        host,
        r#"
        const facade = testPlayer.bot;
        await facade.look(Math.PI / 2, 0.3);
        const direction = client.direction();
        return { username: facade.username, same: facade.entity.position.distanceTo(client.position()) < 0.01, yRot: direction.yRot,
          yaw: facade.entity.yaw, health: facade.health === client.health(), items: facade.inventory.items().length,
          window: facade.currentWindow, entities: typeof facade.entities, chat: typeof facade.chat };
        "#,
    );
    bot.wait_sent(Duration::from_secs(5), |packet| {
        matches!(variant(packet).as_str(), "MovePlayerRot" | "MovePlayerPosRot")
    })
    .expect("the bot turned");
    assert_eq!(state["username"], "sim_bot");
    assert_eq!(state["same"], true);
    assert!((state["yRot"].as_f64().unwrap() - 90.0).abs() < 0.1, "{state}");
    assert!((state["yaw"].as_f64().unwrap() - std::f64::consts::FRAC_PI_2).abs() < 0.01, "{state}");
    assert_eq!(state["health"], true);
    assert_eq!(state["window"], Value::Null);
    assert_eq!(state["chat"], "function");
}

/// The mineflayer-shaped `player.bot` facade (`this.bot` in an archetype): registry, canDigBlock, equip, consume, toss,
/// clickWindow, tabComplete, findBlock, time, events, and `_client.write` with packets by their mineflayer names, each
/// sent as the 26.3 packet a vanilla client sends.
fn mineflayer_bot_members() {
    use azalea::protocol::packets::game::s_player_action::Action;
    let world = world();
    let host = &world.host;
    let bot = &world.bot;
    bot.receive(ClientboundContainerSetContent {
        container_id: 0,
        state_id: 3,
        items: (0..46)
            .map(|slot| {
                if slot == 36 {
                    ItemStack::new(ItemKind::Bread, 5)
                } else if slot == 37 {
                    ItemStack::new(ItemKind::IronSword, 1)
                } else {
                    ItemStack::Empty
                }
            })
            .collect(),
        carried_item: ItemStack::Empty,
    })
    .unwrap();
    wait_js(host, "return client.inventory().playerItems().length === 2;", Duration::from_secs(5));
    let read = eval(
        host,
        r#"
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
        };
        "#,
    );
    assert_eq!(read["same"], true, "{read}");
    assert_eq!(read["stone"], "stone");
    assert_eq!(read["stoneById"], "stone");
    assert_eq!(read["breadFood"], 5);
    assert_eq!(read["breadItem"], true, "{read}");
    assert_eq!(read["below"], "stone");
    assert_eq!(read["belowType"], true);
    assert_eq!(read["canDig"], true, "{read}");
    assert_eq!(read["cannotDigAir"], false, "{read}");
    assert_eq!(read["found"], "stone");
    assert_eq!(read["foundByFunction"], "stone");
    assert_eq!(read["time"], json!(["age", "day", "isDay", "time", "timeOfDay"]));
    assert_eq!(read["mode"], "survival");
    assert_eq!(read["entityId"], true);
    assert!(read["ticksWhileListening"].as_u64().unwrap() >= 2, "{read}");
    assert_eq!(read["ticksAfterOff"], 0, "off() stops the listener: {read}");
    assert!(read["unknown"].as_str().unwrap().contains("no packet flying"), "{read}");

    // block_dig status 6 swaps the hands; status 0 starts digging where it says (the chaos archetype).
    let packet = sends(
        world,
        "facade._client.write('block_dig', { status: 6, location: { x: 0, y: 0, z: 0 }, face: 0, sequence: 0 });",
        "PlayerAction",
        |p| matches!(p, ServerboundGamePacket::PlayerAction(_)),
    );
    let ServerboundGamePacket::PlayerAction(packet) = packet else { unreachable!() };
    assert_eq!(packet.action, Action::SwapItemWithOffhand);
    let packet = sends(
        world,
        "facade._client.write('block_dig', { status: 0, location: { x: 3, y: 63, z: 4 }, face: 1 });",
        "PlayerAction",
        |p| matches!(p, ServerboundGamePacket::PlayerAction(_)),
    );
    let ServerboundGamePacket::PlayerAction(packet) = packet else { unreachable!() };
    assert_eq!((packet.action, packet.pos), (Action::StartDestroyBlock, BlockPos::new(3, 63, 4)));
    let packet = sends(world, "facade._client.write('block_dig', { status: 4 });", "PlayerAction", |p| {
        matches!(p, ServerboundGamePacket::PlayerAction(_))
    });
    let ServerboundGamePacket::PlayerAction(packet) = packet else { unreachable!() };
    assert_eq!(packet.action, Action::DropItem);
    sends(world, "facade._client.write('arm_animation', { hand: 0 });", "Punch", |p| variant(p) == "Punch");
    let packet = sends(world, "facade._client.write('held_item_slot', { slotId: 4 });", "SetCarriedItem", |p| {
        matches!(p, ServerboundGamePacket::SetCarriedItem(_))
    });
    let ServerboundGamePacket::SetCarriedItem(packet) = packet else { unreachable!() };
    assert_eq!(packet.slot, 4);
    let packet = sends(world, "facade._client.write('use_entity', { target: 4244, mouse: 1 });", "Attack", |p| {
        matches!(p, ServerboundGamePacket::Attack(_))
    });
    let ServerboundGamePacket::Attack(packet) = packet else { unreachable!() };
    assert_eq!(packet.entity_id, MinecraftEntityId(4244));
    let packet = sends(world, "facade._client.write('chat_command', { command: 'spawn' });", "ChatCommand", |p| {
        matches!(p, ServerboundGamePacket::ChatCommand(_))
    });
    let ServerboundGamePacket::ChatCommand(packet) = packet else { unreachable!() };
    assert_eq!(packet.command, "spawn");
    sends(world, "facade._client.write('use_item', { hand: 0 });", "UseItem", |p| variant(p) == "UseItem");

    // equip(item, 'hand') puts the stack in the hand (eat, builder); consume() eats it (UseItem).
    sends(
        world,
        "globalThis.equipped = facade.equip(facade.inventory.items().find((item) => item.name === 'iron_sword'), 'hand');",
        "SetCarriedItem",
        |p| matches!(p, ServerboundGamePacket::SetCarriedItem(packet) if packet.slot == 1),
    );
    assert_eq!(eval(host, "await equipped; return facade.heldItem?.name;"), "iron_sword");
    let refused = eval(
        host,
        "try { await facade.equip('diamond_hoe', 'hand'); return null; } catch (error) { return error.message; }",
    );
    assert!(refused.as_str().unwrap().contains("Can't find diamond_hoe"), "{refused}");
    sends(world, "facade.consume().catch(() => {});", "UseItem", |p| variant(p) == "UseItem");
    // toss(type, null, 1): one of the stack thrown, a throw click on its slot (chaos).
    sends(world, "facade.toss(facade.registry.itemsByName.bread.id, null, 1);", "ContainerClick", |p| {
        variant(p) == "ContainerClick"
    });
    // clickWindow on a slot outside the window is refused, as mineflayer refuses it (chaos counts that).
    let bad = eval(
        host,
        "try { await facade.clickWindow(facade.inventory.slots.length + 10, 0, 0); return null; } catch (error) { return error.message; }",
    );
    assert!(bad.as_str().unwrap().contains("outside the menu"), "{bad}");

    // tabComplete answers in mineflayer 4's shape, { match } (the fuzzer).
    eval(host, "globalThis.completed = facade.tabComplete('/he', true, false, 3000);");
    let request = wait_sent(bot, "CommandSuggestion");
    let ServerboundGamePacket::CommandSuggestion(request) = request else { unreachable!() };
    let range = azalea::brigadier::context::StringRange::new(1, 3);
    let suggestions = azalea::brigadier::suggestion::Suggestions::new(
        range,
        vec![azalea::brigadier::suggestion::Suggestion::new(range, "help")],
    );
    bot.receive(ClientboundCommandSuggestions { id: request.id, suggestions }).unwrap();
    assert_eq!(eval(host, "return (await completed).map((s) => s.match);"), json!(["help"]));
}

/// The sections share one simulated bot, so they run in order.
#[test]
fn bot_api_under_simulation() {
    events_reach_javascript();
    state_reads_the_engine();
    actions_send_vanilla_packets();
    chat_keeps_to_the_spam_budget();
    client_tick_end_every_tick();
    pathfinder_walks_the_floor();
    data_modules();
    player_verbs();
    mineflayer_bot_members();
}
