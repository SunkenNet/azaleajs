//! `tps` and `rtt` from what the server sends: every SetTime carries the server's game time, so the ticks between two
//! of them over the wall time between them is the server's tick rate (the progress line's
//! `game_ticks * 1e9 / game_wall_ns`); a PongResponse echoes the time its ping was sent,
//! so now minus that is the round trip.

use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use azalea::Client;
use azalea::Event;
use azalea::protocol::packets::game::ClientboundGamePacket;
use azalea::protocol::packets::game::c_pong_response::ClientboundPongResponse;
use azalea::protocol::packets::game::c_set_time::ClientboundSetTime;
use azaleajs_engine::Stats;
use azaleajs_engine::convert::Converter;
use azaleajs_engine::stats::Histogram;

fn converter(stats: Arc<Stats>) -> Converter {
    let mut world = azalea::ecs::world::World::new();
    let entity = world.spawn_empty().id();
    let client = Client::new(entity, Arc::new(parking_lot::RwLock::new(world)));
    Converter::new(1, "bot", client, stats, Instant::now())
}

fn set_time(game_time: u64) -> Event {
    Event::Packet(Arc::new(ClientboundGamePacket::SetTime(ClientboundSetTime {
        game_time,
        clock_updates: Default::default(),
    })))
}

fn tps(stats: &Stats) -> f64 {
    let wall = stats.game_wall_ns.load(Ordering::Relaxed) as f64;
    if wall > 0.0 { stats.game_ticks.load(Ordering::Relaxed) as f64 * 1e9 / wall } else { 0.0 }
}

#[test]
fn tps_is_game_ticks_over_wall_time_between_set_times() {
    let stats = Arc::new(Stats::new());
    let mut converter = converter(stats.clone());
    // The first SetTime only starts the clock.
    let start = Instant::now();
    converter.convert(&set_time(1000));
    assert_eq!(stats.game_ticks.load(Ordering::Relaxed), 0);
    assert_eq!(tps(&stats), 0.0);
    // 6 game ticks in about 300 ms: a server at 20 TPS. The bounds come from the time that really passed, which a
    // busy machine stretches.
    std::thread::sleep(Duration::from_millis(300));
    converter.convert(&set_time(1006));
    let after = start.elapsed();
    assert_eq!(stats.game_ticks.load(Ordering::Relaxed), 6);
    let wall = stats.game_wall_ns.load(Ordering::Relaxed) as u128;
    assert!((300_000_000..=after.as_nanos()).contains(&wall), "{wall} ns, at most {after:?}");
    let expected = 6.0 / (wall as f64 / 1e9);
    assert!((tps(&stats) - expected).abs() < 0.5, "tps {} for 6 ticks in {wall} ns", tps(&stats));
    // A lagging server: 2 ticks in the next 300 ms brings the average down (8 ticks over ~600 ms).
    std::thread::sleep(Duration::from_millis(300));
    converter.convert(&set_time(1008));
    assert_eq!(stats.game_ticks.load(Ordering::Relaxed), 8);
    let wall = stats.game_wall_ns.load(Ordering::Relaxed);
    let expected = 8.0 / (wall as f64 / 1e9);
    assert!((tps(&stats) - expected).abs() < 0.5, "tps {} for 8 ticks in {wall} ns", tps(&stats));
    assert!(tps(&stats) < 14.0, "lagging: tps {}", tps(&stats));
    // A game time that goes back (a restart, another world) counts nothing and restarts the clock.
    let before = (stats.game_ticks.load(Ordering::Relaxed), stats.game_wall_ns.load(Ordering::Relaxed));
    converter.convert(&set_time(10));
    assert_eq!((stats.game_ticks.load(Ordering::Relaxed), stats.game_wall_ns.load(Ordering::Relaxed)), before);
    converter.convert(&set_time(11));
    assert_eq!(stats.game_ticks.load(Ordering::Relaxed), 9, "counted from the new clock");
}

#[test]
fn rtt_is_now_minus_the_echoed_ping_time() {
    let stats = Arc::new(Stats::new());
    let mut converter = converter(stats.clone());
    let start = Instant::now();
    let sent = azaleajs_engine::measure::ping_time(&stats);
    std::thread::sleep(Duration::from_millis(40));
    converter
        .convert(&Event::Packet(Arc::new(ClientboundGamePacket::PongResponse(ClientboundPongResponse { time: sent }))));
    let rtt = stats.rtt.snapshot();
    assert_eq!(rtt.iter().sum::<u64>(), 1);
    let p50 = Histogram::quantile_ms(&rtt, 0.5);
    // The histogram reports a bucket bound, so allow its width over the time that really passed.
    let elapsed = start.elapsed().as_secs_f64() * 1000.0;
    assert!(p50 >= 40.0 && p50 <= elapsed * 1.5 + 10.0, "rtt p50 {p50} ms after {elapsed:.1} ms");
    // A pong from the future (another clock) is not a round trip.
    converter.convert(&Event::Packet(Arc::new(ClientboundGamePacket::PongResponse(ClientboundPongResponse {
        time: u64::MAX,
    }))));
    assert_eq!(stats.rtt.snapshot().iter().sum::<u64>(), 1);
}
