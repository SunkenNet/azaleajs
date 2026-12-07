//! An entity in a world two bots share (patches/azalea/0013-entity-updates-in-shared-worlds.diff): the bot that loaded
//! it second takes over its updates once the first one stops getting them, instead of the entity freezing where it
//! was (a pig the bots chased and hit where it no longer stood).

use std::time::{Duration, Instant};

use azalea::core::entity_id::MinecraftEntityId;
use azalea::core::position::Vec3;
use azalea::entity::{LookDirection, Position};
use azalea::protocol::packets::game::c_entity_position_sync::PositionPath;
use azalea::protocol::packets::game::{ClientboundAddEntity, ClientboundEntityPositionSync, ClientboundRemoveEntities};
use azalea::registry::builtin::EntityKind;
use azaleajs_engine::sim::SimulatedBot;
use azaleajs_engine::{Auth, BotMsg, BotSpec, Engine};

const PIG: i32 = 900;

fn wait_until(timeout: Duration, condition: impl Fn() -> bool) -> bool {
    let until = Instant::now() + timeout;
    while Instant::now() < until {
        if condition() {
            return true;
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    false
}

fn join(engine: &Engine, name: &str) -> (SimulatedBot, crossbeam_channel::Receiver<BotMsg>) {
    let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    let spec = BotSpec {
        username: name.to_owned(),
        address: String::new(),
        auth: Auth::Offline,
        view_distance: 4,
        simulated: true,
        handshake_host: None,
    };
    engine.spawn(id, spec, sink);
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    bot.join_world(0, 0).expect("join");
    assert!(wait_until(Duration::from_secs(10), || bot.client.ecs.read().get::<Position>(bot.entity).is_some()));
    (bot, messages)
}

/// Where `bot` sees the pig (x), or None when it does not know it.
fn pig_x(bot: &SimulatedBot) -> Option<f64> {
    let entity = bot.client.entity_id_by_minecraft_id(MinecraftEntityId(PIG)).ok()??;
    bot.client.ecs.read().get::<Position>(entity).map(|position| position.x)
}

fn add_pig(bot: &SimulatedBot) {
    bot.receive(ClientboundAddEntity {
        id: MinecraftEntityId(PIG),
        uuid: uuid::Uuid::from_u128(PIG as u128),
        entity_type: EntityKind::Pig,
        position: Vec3::new(3.5, 64.0, 3.5),
        movement: Default::default(),
        x_rot: 0,
        y_rot: 0,
        y_head_rot: 0,
        data: 0,
    })
    .unwrap();
}

fn move_pig(bot: &SimulatedBot, x: f64) {
    bot.receive(ClientboundEntityPositionSync {
        id: MinecraftEntityId(PIG),
        position: PositionPath::Linear(Vec3::new(x, 64.0, 3.5)),
        look_direction: LookDirection::default(),
        on_ground: true,
    })
    .unwrap();
}

#[test]
fn the_second_bot_takes_over_an_entitys_updates() {
    let engine = Engine::start_simulated().expect("engine");
    let (first, _first_messages) = join(&engine, "sim_share_a");
    let (second, _second_messages) = join(&engine, "sim_share_b");

    add_pig(&first);
    assert!(wait_until(Duration::from_secs(5), || pig_x(&first).is_some()));
    for x in [4.5, 5.5] {
        move_pig(&first, x);
        assert!(wait_until(Duration::from_secs(5), || pig_x(&first) == Some(x)), "the first bot moves it to {x}");
    }

    // The second bot loads the pig the first one has been following, then the first one walks out of range.
    add_pig(&second);
    assert!(wait_until(Duration::from_secs(5), || pig_x(&second).is_some()));
    first.receive(ClientboundRemoveEntities { entity_ids: vec![MinecraftEntityId(PIG)] }).unwrap();
    std::thread::sleep(Duration::from_millis(200));

    move_pig(&second, 7.5);
    assert!(
        wait_until(Duration::from_secs(5), || pig_x(&second) == Some(7.5)),
        "the second bot applies the pig's updates once it alone gets them: it is at {:?}",
        pig_x(&second)
    );

    // Both get the next one: applied once, not lost.
    move_pig(&second, 9.5);
    assert!(wait_until(Duration::from_secs(5), || pig_x(&second) == Some(9.5)));
}
