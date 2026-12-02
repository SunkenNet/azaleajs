//! The measurements that need the ECS: `moves` (the body packets a bot sends), the ping for `rtt`, the ticks given up
//! when the engine falls behind, the route searches (`paths_*`, `path_nodes`, and their time as `plan_ns`), the
//! packets a bot could not read (`decode_skipped`, `bad_stream`), each search's time and the position packets sent
//! (metrics.rs).
//!
//! The tick measurements run as a system at the end of each game tick, which has the ECS to itself anyway; the event
//! converter, which runs on other threads, never takes the ECS lock (it would wait behind the schedule).

use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use azalea::ecs::entity::Entity;
use azalea::ecs::prelude::*;
use azalea::entity::LocalEntity;
use azalea::pathfinder::{ComputePath, GotoEvent, PathFoundEvent, StopPathfindingEvent};
use azalea::protocol::packets::ConnectionProtocol;
use azalea_client::connection::PacketReadErrorEvent;
use azalea_client::packet::game::SendGamePacketEvent;
use azalea_client::packet::login::{ReceiveHelloEvent, ReceiveLoginPacketEvent};
use azalea_client::player::GameProfileComponent;
use azalea_core::entity_id::MinecraftEntityId;
use azalea_protocol::packets::game::{ServerboundGamePacket, ServerboundPingRequest};
use azalea_protocol::packets::login::ClientboundLoginPacket;

use crate::stats::Stats;

/// How often a bot sends a ping to measure round-trip time, in ticks, by default (`--ping-every 5s`).
pub const PING_EVERY_TICKS: u64 = 100;

/// The ping interval in ticks for this process (`--ping-every`, seconds × 20); 0 sends none.
pub static PING_EVERY: std::sync::atomic::AtomicU64 = std::sync::atomic::AtomicU64::new(PING_EVERY_TICKS);

/// Sets the ping interval from `--ping-every` seconds (0: no pings, so no rtt).
pub fn set_ping_every_seconds(seconds: f64) {
    let ticks = if seconds > 0.0 { ((seconds * 20.0).round() as u64).max(1) } else { 0 };
    PING_EVERY.store(ticks, std::sync::atomic::Ordering::Relaxed);
}

/// Whether a bot (by its entity index) pings on this tick.
pub fn pings_on(tick: u64, index: u32) -> bool {
    let every = PING_EVERY.load(std::sync::atomic::Ordering::Relaxed);
    every > 0 && (tick + index as u64).is_multiple_of(every)
}
/// One game tick.
pub const TICK: Duration = Duration::from_millis(50);
/// azalea's schedule loop runs late game ticks one an update to catch up, and gives them up once it is more than ten
/// behind (500 ms of debt).
pub const TICK_DEBT: Duration = Duration::from_millis(500);

#[derive(Resource)]
pub struct Measure {
    stats: Arc<Stats>,
    tick: u64,
    debt: TickDebt,
}

impl Measure {
    pub fn new(stats: Arc<Stats>) -> Measure {
        Measure { stats, tick: 0, debt: TickDebt::default() }
    }
}

/// The game ticks azalea's schedule loop gives up: it mirrors the loop's clock (`last_tick` moves on 50 ms a tick,
/// and jumps to now once it is more than ten ticks behind), and counts the ticks the jump skipped.
#[derive(Default)]
pub struct TickDebt {
    due: Option<Instant>,
}

impl TickDebt {
    /// A game tick ran at `now`; returns the game ticks given up before it.
    pub fn tick(&mut self, now: Instant) -> u64 {
        let Some(due) = self.due.as_mut() else {
            self.due = Some(now);
            return 0;
        };
        *due += TICK;
        let late = now.saturating_duration_since(*due);
        if late > TICK_DEBT {
            *due = now;
            return (late.as_nanos() / TICK.as_nanos()) as u64;
        }
        0
    }
}

/// The ping payload: nanoseconds since the stats started (the converter subtracts it from the same clock).
pub fn ping_time(stats: &Stats) -> u64 {
    stats.started.elapsed().as_nanos() as u64
}

/// Bots in the game (a local player that has an entity id).
type InGame = (With<LocalEntity>, With<MinecraftEntityId>);

pub fn measure(mut measure: ResMut<Measure>, bots: Query<Entity, InGame>, mut commands: Commands) {
    let measure = &mut *measure;
    measure.tick += 1;
    let mut in_game = 0u64;
    for entity in &bots {
        in_game += 1;
        if pings_on(measure.tick, entity.index_u32()) {
            let packet = ServerboundPingRequest { time: ping_time(&measure.stats) };
            commands.trigger(SendGamePacketEvent::new(entity, packet));
        }
    }
    // In bot ticks: every bot in the game missed each game tick given up. A sprinting engine gives up none (its ticks
    // are not on the clock), so the debt is not kept, and starts afresh once the clock is back.
    if measure.stats.sprinting.load(Ordering::Relaxed) {
        measure.debt = TickDebt::default();
        return;
    }
    let given_up = measure.debt.tick(Instant::now()) * in_game;
    if given_up > 0 {
        measure.stats.ticks_given_up.fetch_add(given_up, Ordering::Relaxed);
    }
}

/// Every route search a bot finished: found (complete), partial (a way towards the goal) or none (no way at all), and
/// the nodes it expanded.
pub fn count_paths(mut found: MessageReader<PathFoundEvent>, measure: Res<Measure>) {
    let stats = &measure.stats;
    for event in found.read() {
        let empty = event.path.as_ref().is_none_or(|path| path.is_empty());
        let counter = match (event.is_partial, empty) {
            (false, _) => &stats.paths_found,
            (true, false) => &stats.paths_partial,
            (true, true) => &stats.paths_none,
        };
        counter.fetch_add(1, Ordering::Relaxed);
        stats.path_nodes.fetch_add(event.num_nodes as u64, Ordering::Relaxed);
        // The search's latency, in whole milliseconds.
        stats.path_times.record(event.search_time.as_millis() as u64);
        // Route planning time (`plan=` on the progress line): the searches' wall time.
        stats.plan_ns.fetch_add(event.search_time.as_nanos() as u64, Ordering::Relaxed);
    }
}

/// The path finder's request counters: every request (a goto), and every search still
/// under way that a stop or another goto cancelled. Runs before azalea's pathfinder, which drops the search.
pub fn count_path_requests(
    mut gotos: MessageReader<GotoEvent>,
    mut stops: MessageReader<StopPathfindingEvent>,
    searching: Query<(), With<ComputePath>>,
    measure: Res<Measure>,
) {
    let stats = &measure.stats;
    for event in stops.read() {
        if searching.contains(event.entity) {
            stats.path_cancels.fetch_add(1, Ordering::Relaxed);
        }
    }
    for event in gotos.read() {
        stats.path_requests.fetch_add(1, Ordering::Relaxed);
        if searching.contains(event.entity) {
            stats.path_cancels.fetch_add(1, Ordering::Relaxed);
        }
    }
}

/// Searches under way now: bots with a path search running.
pub fn paths_in_flight(ecs: &parking_lot::RwLock<azalea::ecs::world::World>) -> u64 {
    let mut ecs = ecs.write();
    let mut query = ecs.query_filtered::<(), With<ComputePath>>();
    query.iter(&ecs).count() as u64
}

/// Whether a packet is a position packet (`position_packets`): azalea's movement
/// sends one of the four each tick something changed, and a script's raw ones count too.
pub fn is_position_packet(packet: &ServerboundGamePacket) -> bool {
    matches!(
        packet,
        ServerboundGamePacket::MovePlayerPos(_)
            | ServerboundGamePacket::MovePlayerPosRot(_)
            | ServerboundGamePacket::MovePlayerRot(_)
            | ServerboundGamePacket::MovePlayerStatusOnly(_)
    )
}

/// `moves`: every body packet a bot sends (a move, a player command or a player input), not the bots that moved.
pub fn is_body_packet(packet: &ServerboundGamePacket) -> bool {
    is_position_packet(packet)
        || matches!(packet, ServerboundGamePacket::PlayerCommand(_) | ServerboundGamePacket::PlayerInput(_))
}

/// Counts every position packet a bot sends (`position_packets`) and every body packet (`moves`).
pub fn count_position_packets(event: On<SendGamePacketEvent>, measure: Res<Measure>) {
    if is_position_packet(&event.packet) {
        measure.stats.position_packets.fetch_add(1, Ordering::Relaxed);
    }
    if is_body_packet(&event.packet) {
        measure.stats.moves.fetch_add(1, Ordering::Relaxed);
    }
}

/// A connection state's name, as the `bad stream in <state>` line prints it.
pub fn state_name(state: ConnectionProtocol) -> &'static str {
    match state {
        ConnectionProtocol::Handshake => "connecting",
        ConnectionProtocol::Status => "status",
        ConnectionProtocol::Login => "login",
        ConnectionProtocol::Configuration => "config",
        ConnectionProtocol::Game => "play",
    }
}

/// Bots past the server's login success (the `config` state until azalea's `Init`), for the state the
/// `disconnected in <state>` line names.
pub fn track_configuration(mut packets: MessageReader<ReceiveLoginPacketEvent>, measure: Res<Measure>) {
    for event in packets.read() {
        if matches!(*event.packet, ClientboundLoginPacket::LoginFinished(_)) {
            measure.stats.configuring.lock().insert(event.entity.to_bits());
        }
    }
}

/// The server asked an offline bot for encryption: it is in online mode, which gets a line.
pub fn on_encryption_request(event: On<ReceiveHelloEvent>, measure: Res<Measure>) {
    if event.packet.should_authenticate && event.account.access_token().is_none() {
        measure.stats.record_encryption_request(event.account.username());
    }
}

/// A packet a bot passed over (it did not decode), or a stream it could not read at all.
pub fn on_read_error(event: On<PacketReadErrorEvent>, profiles: Query<&GameProfileComponent>, measure: Res<Measure>) {
    let stats = &measure.stats;
    if !event.stream {
        stats.decode_skipped.fetch_add(1, Ordering::Relaxed);
        return;
    }
    let name = profiles.get(event.entity).map(|profile| profile.0.name.clone()).unwrap_or_else(|_| "?".to_owned());
    stats.record_bad_stream(&name, state_name(event.state));
}

#[cfg(test)]
mod tests {
    use super::*;

    // --ping-every: seconds × 20 ticks between a bot's pings, 0 none.
    #[test]
    fn ping_every_sets_the_interval_and_zero_stops_pings() {
        set_ping_every_seconds(0.0);
        assert!((0..400).all(|tick| !pings_on(tick, 7)), "no pings with --ping-every 0");
        set_ping_every_seconds(2.5);
        assert_eq!((0..400).filter(|tick| pings_on(*tick, 7)).count(), 8, "every 50 ticks");
        set_ping_every_seconds(5.0);
        assert_eq!(PING_EVERY.load(std::sync::atomic::Ordering::Relaxed), PING_EVERY_TICKS);
        assert_eq!((0..400).filter(|tick| pings_on(*tick, 7)).count(), 4);
    }

    #[test]
    fn ticks_on_time_or_a_little_late_are_not_given_up() {
        let start = Instant::now();
        let mut debt = TickDebt::default();
        assert_eq!(debt.tick(start), 0);
        for n in 1..=100u32 {
            assert_eq!(debt.tick(start + TICK * n + Duration::from_millis(3)), 0);
        }
        // 400 ms behind: azalea catches up one tick an update, nothing is given up.
        assert_eq!(debt.tick(start + TICK * 101 + Duration::from_millis(400)), 0);
    }

    #[test]
    fn a_stall_past_ten_ticks_gives_them_up() {
        let start = Instant::now();
        let mut debt = TickDebt::default();
        debt.tick(start);
        // The next tick comes two seconds late: 40 ticks behind, all given up, and the clock starts again from now.
        let late = start + TICK + Duration::from_secs(2);
        assert_eq!(debt.tick(late), 40);
        assert_eq!(debt.tick(late + TICK), 0);
    }
}
