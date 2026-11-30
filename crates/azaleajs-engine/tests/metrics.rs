//! The metrics from a bot: its connect attempt, and the position packets it sends (measure.rs counts every MovePlayer
//! packet, azalea's own and a script's, and nothing else); `moves` and `in_play`.

use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use azalea_core::entity_id::MinecraftEntityId;
use azalea_entity::LookDirection;
use azalea_protocol::common::movements::MoveFlags;
use azalea_protocol::packets::game::s_player_command::Action;
use azalea_protocol::packets::game::{
    ServerboundClientTickEnd, ServerboundMovePlayerRot, ServerboundPlayerCommand, ServerboundPlayerInput,
};
use azaleajs_engine::metrics::Metrics;
use azaleajs_engine::{Admission, Auth, BotMsg, BotSpec, Engine};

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

#[test]
fn a_bot_counts_its_connect_and_its_position_packets() {
    let engine = Engine::start_simulated().expect("engine");
    let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    let spec = BotSpec {
        username: "sim_metrics".to_owned(),
        address: "127.0.0.1:25565".to_owned(),
        handshake_host: None,
        admission: Admission::None,
        auth: Auth::Offline,
        view_distance: 4,
        simulated: true,
    };
    engine.spawn(id, spec, sink);
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    assert_eq!(engine.stats.connect_attempts.load(Ordering::Relaxed), 1);
    let before = engine.stats.position_packets.load(Ordering::Relaxed);
    bot.client.write_packet(ServerboundClientTickEnd);
    bot.client.write_packet(ServerboundMovePlayerRot {
        look_direction: LookDirection::new(90.0, 0.0),
        flags: MoveFlags { on_ground: true, horizontal_collision: false },
    });
    assert!(
        wait_until(Duration::from_secs(5), || engine.stats.position_packets.load(Ordering::Relaxed) == before + 1),
        "position packets {} (before {before})",
        engine.stats.position_packets.load(Ordering::Relaxed)
    );
    std::thread::sleep(Duration::from_millis(200));
    assert_eq!(
        engine.stats.position_packets.load(Ordering::Relaxed),
        before + 1,
        "a tick end is not a position packet"
    );
    let metrics = Metrics::of(&engine.stats);
    assert_eq!((metrics.connect_attempts, metrics.position_packets_sent), (1, before + 1));

    // `moves`: every body packet (a move, a player command or a player input), not a tick end.
    let moves = engine.stats.moves.load(Ordering::Relaxed);
    bot.client.write_packet(ServerboundPlayerInput::default());
    bot.client.write_packet(ServerboundPlayerCommand {
        id: MinecraftEntityId(1),
        action: Action::StartSprinting,
        data: 0,
    });
    bot.client.write_packet(ServerboundClientTickEnd);
    assert!(
        wait_until(Duration::from_secs(5), || engine.stats.moves.load(Ordering::Relaxed) >= moves + 2),
        "moves {} (before {moves})",
        engine.stats.moves.load(Ordering::Relaxed)
    );
    std::thread::sleep(Duration::from_millis(200));
    let counted = engine.stats.moves.load(Ordering::Relaxed) - moves;
    let positions = engine.stats.position_packets.load(Ordering::Relaxed) - (before + 1);
    assert_eq!(counted, 2 + positions, "the input and the command, plus any position packet azalea sent meanwhile");
    drop(messages);
}

// `in_play` (`joined=` on the progress line): a bot is counted once, however often it comes back; `sessions` counts
// every time.
#[test]
fn in_play_counts_bots_not_sessions() {
    let stats = azaleajs_engine::Stats::new();
    assert!(stats.record_in_play("bot_0"));
    assert!(!stats.record_in_play("bot_0"), "a rejoin");
    assert!(stats.record_in_play("bot_1"));
    assert_eq!(stats.in_play.load(Ordering::Relaxed), 2);
}
