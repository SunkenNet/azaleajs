//! Sprint mode (`run --sprint`): the bots tick as fast as a lockstep server lets them instead of every 50 ms, so a run
//! plays its game time in less wall time.
//!
//! **The lockstep protocol** (a server's `ticksync` plugin):
//! - A bot in the game opts in with a serverbound custom payload on `ticksync:lockstep` (a VarInt: the version, 1), sent
//!   again every second until it is answered.
//! - The server ends each of its ticks with a clientbound custom payload on `ticksync:tick` to every bot that opted in:
//!   the tick's number (a long) and flags (a byte; 1: lockstep is over, tick on your own clock again).
//! - The server runs its next tick once every bot that opted in has answered its marker with the
//!   `ServerboundClientTickEnd` it sends at the end of each game tick (azalea's `TickEndPlugin`), or once a bot that did
//!   not answer has been waited for as long as the server allows.
//!
//! **An engine in sprint** runs its next game tick once every bot of it in lockstep has a marker it has not ticked for,
//! and the runtimes on it have caught up with the last tick (`register_script`), with Update as often as it takes in
//! between. A path search under way gets up to 50 ms of wall time a tick, as in real time ([`Gate::decide`]). One game tick per marker: a bot that got several (it fell behind) ticks back to back, which keeps its
//! answers counted against the right markers. A bot not in lockstep (joining, or the server ended it) ticks along. With
//! no bot in lockstep the engine keeps azalea's clock (Update at 60 Hz, a game tick every 50 ms).
//!
//! Every wait is bounded: a marker [`MARKER_WAIT`] (the server is gone or stuck: the engine ticks anyway, counted), the
//! runtimes [`SCRIPT_WAIT`] (a script busy that long), the first answer [`HELLO_WAIT`] (the server does not lockstep: the
//! run fails, [`Sprint::refused`]).
//!
//! The runner is a copy of azalea's `start_ecs_runner` and `run_schedule_loop` (`azalea_client::client`), which pace
//! by the clock alone; with sprint off it is that loop line for line, and the sprint systems are not in the schedule.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::thread;
use std::time::{Duration, Instant};

use azalea::app::{AppExit, PluginsState, SubApp, Update};
use azalea::core::tick::GameTick;
use azalea::ecs::entity::Entity;
use azalea::ecs::message::{MessageCursor, MessageReader, Messages};
use azalea::ecs::prelude::*;
use azalea::ecs::query::QueryState;
use azalea::ecs::schedule::{InternedScheduleLabel, Schedules};
use azalea::ecs::world::World;
use azalea::entity::LocalEntity;
use azalea::pathfinder::ComputePath;
use azalea::player::GameProfileComponent;
use azalea_client::InGameState;
use azalea_client::packet::game::{ReceiveGamePacketEvent, SendGamePacketEvent};
use azalea_core::entity_id::MinecraftEntityId;
use azalea_protocol::packets::game::{ClientboundGamePacket, ServerboundCustomPayload};
use parking_lot::{Mutex, RwLock};
use serde_json::{Value, json};
use tokio::sync::oneshot;

/// The channel a bot opts in on.
pub const HELLO_CHANNEL: &str = "ticksync:lockstep";
/// The channel of the server's per-tick markers.
pub const TICK_CHANNEL: &str = "ticksync:tick";
/// The protocol version a hello carries.
pub const PROTOCOL_VERSION: u8 = 1;
/// A marker's flag: lockstep is over (the server's plugin was turned off).
pub const FLAG_END: u8 = 1;

/// How often a bot that got no marker yet says hello again.
pub const HELLO_EVERY: Duration = Duration::from_secs(1);
/// How long a bot waits for its first marker before the run fails: the server does not lockstep.
pub const HELLO_WAIT: Duration = Duration::from_secs(5);
/// The longest an engine waits for a marker before it ticks anyway (a server stuck in a long tick still gets this long).
pub const MARKER_WAIT: Duration = Duration::from_secs(5);
/// The longest an engine waits for its runtimes to catch up with the last tick.
pub const SCRIPT_WAIT: Duration = Duration::from_secs(1);
/// How long a waiting engine spins (Update, yield) after the last progress (a tick, the markers all in) before it sleeps
/// a millisecond between looks: an answer is usually a server tick or a runtime's turn away.
const SPIN: Duration = Duration::from_millis(2);

/// azalea's Update and game tick periods (`run_schedule_loop`).
const UPDATE_DURATION_TARGET: Duration = Duration::from_micros(1_000_000 / 60);
const GAME_TICK_DURATION_TARGET: Duration = Duration::from_micros(1_000_000 / 20);

/// One engine's sprint: on or off, its game ticks while on (the virtual clock of the runtimes on it: 50 ms a tick),
/// and what held it back. Shared with the runtimes and the run.
#[derive(Default)]
pub struct Sprint {
    on: AtomicBool,
    /// Game ticks since sprint went on.
    ticks: AtomicU64,
    /// Of them, the ticks a marker let run (the others ran on azalea's clock: no bot in lockstep, or a wait ran out).
    lockstep_ticks: AtomicU64,
    /// From a tick to the markers for the next, and from the markers to the runtimes caught up (nanoseconds, summed).
    marker_wait_ns: AtomicU64,
    script_wait_ns: AtomicU64,
    /// From the runtimes caught up to the tick: a path search under way (it gets up to 50 ms a tick, as in real time).
    path_wait_ns: AtomicU64,
    marker_timeouts: AtomicU64,
    script_timeouts: AtomicU64,
    /// Bots the server took out of lockstep (a marker with [`FLAG_END`]).
    ended_by_server: AtomicU64,
    /// Bots in lockstep now.
    lockstepped: AtomicU64,
    /// Each runtime on this engine: the last tick it has handled everything for ([`Sprint::register_script`]).
    scripts: Mutex<Vec<Arc<AtomicU64>>>,
    /// Why the run cannot sprint: a bot got no marker within [`HELLO_WAIT`].
    refused: Mutex<Option<String>>,
    /// When sprint went on.
    since: Mutex<Option<Instant>>,
}

/// A runtime's "caught up through tick n" while it sleeps with nothing due: any tick.
pub const SCRIPT_IDLE: u64 = u64::MAX;

impl Sprint {
    /// Sprint on (the tick count starts again from 0) or off. Set before the bots join.
    pub fn set_on(&self, on: bool) {
        if on && !self.on.load(Ordering::Acquire) {
            self.ticks.store(0, Ordering::Release);
            *self.since.lock() = Some(Instant::now());
            *self.refused.lock() = None;
        }
        self.on.store(on, Ordering::Release);
    }

    pub fn is_on(&self) -> bool {
        self.on.load(Ordering::Acquire)
    }

    /// Game ticks since sprint went on.
    pub fn ticks(&self) -> u64 {
        self.ticks.load(Ordering::Acquire)
    }

    /// One game tick, as the runner counts it (tests of the clocks built on this one).
    #[doc(hidden)]
    pub fn add_tick_for_test(&self) {
        self.ticks.fetch_add(1, Ordering::AcqRel);
    }

    /// A runtime that puts its bots on this engine: it stores the last tick it has handled everything for (its bots'
    /// messages and the timers due by then), [`SCRIPT_IDLE`] while it sleeps with nothing due.
    pub fn register_script(&self) -> Arc<AtomicU64> {
        let caught_up = Arc::new(AtomicU64::new(SCRIPT_IDLE));
        self.scripts.lock().push(caught_up.clone());
        caught_up
    }

    fn scripts_caught_up(&self, tick: u64) -> bool {
        self.scripts.lock().iter().all(|caught_up| caught_up.load(Ordering::Acquire) >= tick)
    }

    /// Why this engine's bots cannot sprint (no lockstep from the server), once a bot waited [`HELLO_WAIT`].
    pub fn refused(&self) -> Option<String> {
        self.refused.lock().clone()
    }

    /// Bots in lockstep now.
    pub fn lockstepped(&self) -> u64 {
        self.lockstepped.load(Ordering::Relaxed)
    }

    /// Bots the server took out of lockstep.
    pub fn ended_by_server(&self) -> u64 {
        self.ended_by_server.load(Ordering::Relaxed)
    }

    /// The report's line for this engine: its ticks, and where its time between ticks went.
    pub fn report(&self) -> Value {
        let ticks = self.ticks();
        let lockstep = self.lockstep_ticks.load(Ordering::Relaxed);
        let per_tick = |ns: &AtomicU64| {
            let ns = ns.load(Ordering::Relaxed) as f64;
            if lockstep == 0 { 0.0 } else { (ns / lockstep as f64 / 1e4).round() / 100.0 }
        };
        json!({
            "ticks": ticks,
            "lockstepTicks": lockstep,
            "markerWaitMillis": per_tick(&self.marker_wait_ns),
            "scriptWaitMillis": per_tick(&self.script_wait_ns),
            "pathWaitMillis": per_tick(&self.path_wait_ns),
            "markerTimeouts": self.marker_timeouts.load(Ordering::Relaxed),
            "scriptTimeouts": self.script_timeouts.load(Ordering::Relaxed),
            "endedByServer": self.ended_by_server(),
        })
    }
}

/// The engine's [`Sprint`], for its systems.
#[derive(Resource, Clone)]
pub struct SprintHandle(pub Arc<Sprint>);

/// A bot's part in the lockstep (sprint on, in the game).
#[derive(Component, Debug)]
pub struct Lockstep {
    hello_first: Instant,
    hello_last: Instant,
    /// Markers received.
    pub markers: u64,
    /// Markers not ticked for yet.
    pub pending: u32,
    /// The server ended lockstep for it.
    pub ended: bool,
    refused: bool,
}

impl Lockstep {
    /// In lockstep: answered, and not ended.
    pub fn active(&self) -> bool {
        self.markers > 0 && !self.ended
    }
}

/// A bot in the game opts in, and again every [`HELLO_EVERY`] until a marker comes; past [`HELLO_WAIT`] the engine
/// records that the server does not lockstep. A bot that left the game state loses its `Lockstep` (it says hello again
/// when it is back).
#[allow(clippy::type_complexity)]
pub fn say_hello(
    mut commands: Commands,
    bots: Query<
        (Entity, Option<&mut Lockstep>, Option<&GameProfileComponent>),
        (With<LocalEntity>, With<InGameState>, With<MinecraftEntityId>),
    >,
    gone: Query<Entity, (With<Lockstep>, Without<InGameState>)>,
    sprint: Res<SprintHandle>,
) {
    let now = Instant::now();
    for entity in &gone {
        commands.entity(entity).remove::<Lockstep>();
    }
    for (entity, lockstep, profile) in bots {
        let hello = || SendGamePacketEvent::new(entity, hello_packet());
        match lockstep {
            None => {
                commands.trigger(hello());
                commands.entity(entity).insert(Lockstep {
                    hello_first: now,
                    hello_last: now,
                    markers: 0,
                    pending: 0,
                    ended: false,
                    refused: false,
                });
            }
            Some(mut lockstep) if lockstep.markers == 0 && !lockstep.ended => {
                if now.duration_since(lockstep.hello_first) >= HELLO_WAIT && !lockstep.refused {
                    lockstep.refused = true;
                    let name = profile.map(|profile| profile.0.name.clone()).unwrap_or_else(|| "a bot".to_owned());
                    let mut refused = sprint.0.refused.lock();
                    if refused.is_none() {
                        *refused = Some(format!(
                            "{name} got no lockstep marker within {} s of saying hello on {HELLO_CHANNEL}: enable the ticksync lockstep plugin on the server or run without --sprint",
                            HELLO_WAIT.as_secs()
                        ));
                    }
                } else if now.duration_since(lockstep.hello_last) >= HELLO_EVERY && !lockstep.refused {
                    lockstep.hello_last = now;
                    commands.trigger(hello());
                }
            }
            Some(_) => {}
        }
    }
}

/// The hello: `ticksync:lockstep` with the protocol version (a VarInt).
pub fn hello_packet() -> ServerboundCustomPayload {
    ServerboundCustomPayload {
        identifier: azalea::Identifier::new(HELLO_CHANNEL),
        data: azalea::buf::UnsizedByteArray(vec![PROTOCOL_VERSION]),
    }
}

/// What a `ticksync:tick` payload says: the server's tick and its flags, or None when it is not one.
pub fn read_marker(packet: &ClientboundGamePacket) -> Option<(i64, u8)> {
    let ClientboundGamePacket::CustomPayload(payload) = packet else {
        return None;
    };
    if payload.identifier.namespace() != "ticksync" || payload.identifier.path() != "tick" {
        return None;
    }
    let data: &[u8] = &payload.data;
    let tick = i64::from_be_bytes(data.get(..8)?.try_into().ok()?);
    Some((tick, data.get(8).copied().unwrap_or(0)))
}

/// Counts each bot's markers.
pub fn count_markers(
    mut packets: MessageReader<ReceiveGamePacketEvent>,
    mut bots: Query<&mut Lockstep>,
    sprint: Res<SprintHandle>,
) {
    for event in packets.read() {
        let Some((_, flags)) = read_marker(&event.packet) else {
            continue;
        };
        let Ok(mut lockstep) = bots.get_mut(event.entity) else {
            continue;
        };
        if flags & FLAG_END != 0 {
            if !lockstep.ended {
                lockstep.ended = true;
                sprint.0.ended_by_server.fetch_add(1, Ordering::Relaxed);
            }
            continue;
        }
        lockstep.markers += 1;
        lockstep.pending += 1;
    }
}

/// The sprint systems, put into the schedule the first time sprint is on (with it off they are not there at all).
fn install(ecs: &mut World) {
    let mut schedules = ecs.resource_mut::<Schedules>();
    schedules.add_systems(Update, (count_markers, say_hello).chain());
}

/// What the gate saw: bots in lockstep, and whether each of them has a marker to tick for.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Markers {
    pub lockstepped: usize,
    pub ready: bool,
}

/// What an engine in sprint does next, from what it saw now.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Decision {
    /// No bot in lockstep: azalea's clock.
    Clock,
    /// Run the game tick.
    Tick,
    /// Run it: a wait ran out (the marker's, or the runtimes').
    TickMarkerTimeout,
    TickScriptTimeout,
    /// Run Update again and look once more.
    Wait,
}

/// The sprint gate, kept between looks: when the last tick ran, when the markers for the next were all in, and when the
/// runtimes had caught up.
#[derive(Debug, Default)]
pub struct Gate {
    since_tick: Option<Instant>,
    markers_at: Option<Instant>,
    scripts_at: Option<Instant>,
}

/// Where a tick's wait went: for the markers, for the runtimes, for path searches.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Waited {
    pub markers: Duration,
    pub scripts: Duration,
    pub paths: Duration,
}

impl Gate {
    /// The next step, at `now`: the markers seen, whether the runtimes have caught up, and whether a path search is
    /// under way. A search gets the wall time real time would give it: the tick waits for it, up to 50 ms from the
    /// last (in real time a search of 120 ms costs the bot three ticks, so it does here, not a hundred).
    pub fn decide(&mut self, now: Instant, markers: Markers, scripts_ready: bool, searching: bool) -> Decision {
        if markers.lockstepped == 0 {
            *self = Gate::default();
            return Decision::Clock;
        }
        let since = *self.since_tick.get_or_insert(now);
        if !markers.ready {
            return if now.duration_since(since) >= MARKER_WAIT { Decision::TickMarkerTimeout } else { Decision::Wait };
        }
        let markers_at = *self.markers_at.get_or_insert(now);
        if !scripts_ready {
            return if now.duration_since(markers_at) >= SCRIPT_WAIT {
                Decision::TickScriptTimeout
            } else {
                Decision::Wait
            };
        }
        self.scripts_at.get_or_insert(now);
        if searching && now.duration_since(since) < GAME_TICK_DURATION_TARGET {
            return Decision::Wait;
        }
        Decision::Tick
    }

    /// A tick ran at `now`; where its wait went (nothing when it ran on the clock).
    pub fn ticked(&mut self, now: Instant) -> Waited {
        let since = self.since_tick.replace(now);
        let markers_at = self.markers_at.take();
        let scripts_at = self.scripts_at.take();
        let Some(since) = since else {
            return Waited::default();
        };
        let markers_at = markers_at.unwrap_or(now);
        let scripts_at = scripts_at.unwrap_or(now).max(markers_at);
        Waited {
            markers: markers_at.duration_since(since),
            scripts: scripts_at.duration_since(markers_at),
            paths: now.duration_since(scripts_at),
        }
    }

    /// How long the gate has been waiting since the last progress: the last tick, the markers all in, the runtimes.
    pub fn waiting(&self, now: Instant) -> Duration {
        self.scripts_at
            .or(self.markers_at)
            .or(self.since_tick)
            .map_or(Duration::ZERO, |since| now.duration_since(since))
    }
}

/// The bots in lockstep and whether each has a marker to tick for.
fn markers(ecs: &mut World, query: &mut QueryState<&Lockstep, With<InGameState>>) -> Markers {
    let mut seen = Markers { lockstepped: 0, ready: true };
    for lockstep in query.iter(ecs) {
        if lockstep.active() {
            seen.lockstepped += 1;
            seen.ready &= lockstep.pending > 0;
        }
    }
    seen
}

/// A game tick for every bot in lockstep: one marker each is used up.
fn use_markers(ecs: &mut World, query: &mut QueryState<&mut Lockstep, With<InGameState>>) {
    for mut lockstep in query.iter_mut(ecs) {
        if lockstep.active() {
            lockstep.pending = lockstep.pending.saturating_sub(1);
        }
    }
}

/// `azalea_client::start_ecs_runner` with this module's loop: the ECS, and what starts its systems.
pub fn start_runner(
    app: &mut SubApp,
    sprint: Arc<Sprint>,
) -> (Arc<RwLock<World>>, impl FnOnce(), oneshot::Receiver<AppExit>) {
    if app.plugins_state() != PluginsState::Cleaned {
        if app.plugins_state() == PluginsState::Adding {
            while app.plugins_state() == PluginsState::Adding {
                thread::yield_now();
            }
        }
        app.finish();
        app.cleanup();
    }
    if crate::single_threaded_schedules() {
        let mut schedules = app.world_mut().resource_mut::<Schedules>();
        for (_, schedule) in schedules.iter_mut() {
            schedule.set_executor(azalea::ecs::schedule::SingleThreadedExecutor::new());
        }
    }
    let ecs = Arc::new(RwLock::new(std::mem::take(app.world_mut())));
    let ecs_clone = ecs.clone();
    let outer_schedule_label = *app.update_schedule.as_ref().expect("the app's update schedule");
    let (appexit_tx, appexit_rx) = oneshot::channel();
    let start_running_systems = move || {
        tokio::task::spawn_local(async move {
            let appexit = run_schedule_loop(ecs_clone, outer_schedule_label, sprint).await;
            appexit_tx.send(appexit)
        });
    };
    (ecs, start_running_systems, appexit_rx)
}

/// azalea's `run_schedule_loop` (Update at most 60 times a second, a game tick every 50 ms, given up past ten behind)
/// while sprint is off or no bot is in lockstep; the sprint gate ([`Gate`]) while one is.
async fn run_schedule_loop(
    ecs: Arc<RwLock<World>>,
    outer_schedule_label: InternedScheduleLabel,
    sprint: Arc<Sprint>,
) -> AppExit {
    let mut last_update: Option<Instant> = None;
    let mut last_tick: Option<Instant> = None;
    let mut installed = false;
    let mut gate = Gate::default();
    let mut lockstepping = false;
    let mut reading: Option<QueryState<&Lockstep, With<InGameState>>> = None;
    let mut using: Option<QueryState<&mut Lockstep, With<InGameState>>> = None;
    let mut searches: Option<QueryState<(), With<ComputePath>>> = None;

    loop {
        let now = Instant::now();
        if lockstepping {
            // Waiting for markers or scripts: spin a little (a marker is usually a server tick away), then sleep.
            if gate.waiting(now) < SPIN {
                tokio::task::yield_now().await;
            } else {
                tokio::time::sleep(Duration::from_millis(1)).await;
            }
        } else if let Some(last_update) = last_update {
            let elapsed = now.duration_since(last_update);
            if elapsed < UPDATE_DURATION_TARGET {
                tokio::time::sleep(UPDATE_DURATION_TARGET - elapsed).await;
            }
        }
        last_update = Some(now);

        let mut ecs = ecs.write();
        ecs.run_schedule(outer_schedule_label);

        let sprinting = sprint.is_on();
        let decision = if sprinting {
            if !installed {
                install(&mut ecs);
                installed = true;
            }
            let query = reading.get_or_insert_with(|| ecs.query_filtered::<&Lockstep, With<InGameState>>());
            let seen = markers(&mut ecs, query);
            sprint.lockstepped.store(seen.lockstepped as u64, Ordering::Relaxed);
            let scripts = seen.lockstepped == 0 || sprint.scripts_caught_up(sprint.ticks());
            let searching = seen.lockstepped > 0 && {
                let query = searches.get_or_insert_with(|| ecs.query_filtered::<(), With<ComputePath>>());
                query.iter(&ecs).next().is_some()
            };
            gate.decide(Instant::now(), seen, scripts, searching)
        } else {
            Decision::Clock
        };
        lockstepping = decision != Decision::Clock;

        let tick = match decision {
            Decision::Clock => {
                // azalea's: if last tick is None or more than 50ms ago, run the GameTick schedule
                let due = last_tick.map(|last_tick| last_tick.elapsed() > GAME_TICK_DURATION_TARGET).unwrap_or(true);
                if due {
                    if let Some(last_tick) = &mut last_tick {
                        *last_tick += GAME_TICK_DURATION_TARGET;
                        // if we're more than 10 ticks behind, set last_tick to now.
                        if (now - *last_tick) > GAME_TICK_DURATION_TARGET * 10 {
                            tracing::warn!(
                                "GameTick is more than 10 ticks behind, skipping ticks so we don't have to burst too much"
                            );
                            *last_tick = now;
                        }
                    } else {
                        last_tick = Some(now);
                    }
                }
                due
            }
            Decision::Wait => false,
            Decision::Tick | Decision::TickMarkerTimeout | Decision::TickScriptTimeout => {
                match decision {
                    Decision::TickMarkerTimeout => sprint.marker_timeouts.fetch_add(1, Ordering::Relaxed),
                    Decision::TickScriptTimeout => sprint.script_timeouts.fetch_add(1, Ordering::Relaxed),
                    _ => sprint.lockstep_ticks.fetch_add(1, Ordering::Relaxed),
                };
                let query = using.get_or_insert_with(|| ecs.query_filtered::<&mut Lockstep, With<InGameState>>());
                use_markers(&mut ecs, query);
                last_tick = Some(now);
                true
            }
        };
        if tick {
            ecs.run_schedule(GameTick);
            if sprinting {
                sprint.ticks.fetch_add(1, Ordering::AcqRel);
                if lockstepping {
                    let waited = gate.ticked(Instant::now());
                    sprint.marker_wait_ns.fetch_add(waited.markers.as_nanos() as u64, Ordering::Relaxed);
                    sprint.script_wait_ns.fetch_add(waited.scripts.as_nanos() as u64, Ordering::Relaxed);
                    sprint.path_wait_ns.fetch_add(waited.paths.as_nanos() as u64, Ordering::Relaxed);
                }
            }
        }

        ecs.clear_trackers();
        if let Some(exit) = should_exit(&mut ecs) {
            // it's possible for references to the World to stay around, so we clear the ecs
            ecs.clear_all();
            return exit;
        }
    }
}

/// azalea's `should_exit`: whether the [`AppExit`] message was sent.
fn should_exit(ecs: &mut World) -> Option<AppExit> {
    let mut reader = MessageCursor::default();
    let events = ecs.get_resource::<Messages<AppExit>>()?;
    let mut events = reader.read(events);
    if events.len() != 0 {
        return Some(events.find(|exit| exit.is_error()).cloned().unwrap_or(AppExit::Success));
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    fn seen(lockstepped: usize, ready: bool) -> Markers {
        Markers { lockstepped, ready }
    }

    // With nobody in lockstep the engine keeps azalea's clock.
    #[test]
    fn no_bot_in_lockstep_is_the_clock() {
        let mut gate = Gate::default();
        assert_eq!(gate.decide(Instant::now(), seen(0, true), false, false), Decision::Clock);
    }

    // The tick waits for every bot's marker, then for the runtimes; each wait ends at its limit.
    #[test]
    fn the_gate_waits_for_the_markers_then_the_scripts() {
        let start = Instant::now();
        let mut gate = Gate::default();
        assert_eq!(gate.decide(start, seen(3, false), true, false), Decision::Wait, "a bot has no marker yet");
        let ms = Duration::from_millis;
        assert_eq!(gate.decide(start + ms(4), seen(3, true), false, false), Decision::Wait, "the runtimes are behind");
        assert_eq!(gate.decide(start + ms(6), seen(3, true), true, false), Decision::Tick);
        let waited = gate.ticked(start + ms(6));
        assert_eq!(waited, Waited { markers: ms(4), scripts: ms(2), paths: Duration::ZERO });
        // The next tick: the server never answers.
        assert_eq!(gate.decide(start + ms(7), seen(3, false), true, false), Decision::Wait);
        let late = start + ms(6) + MARKER_WAIT;
        assert_eq!(gate.decide(late, seen(3, false), true, false), Decision::TickMarkerTimeout);
        gate.ticked(late);
        // The runtimes never catch up: the wait for them runs from the markers.
        assert_eq!(gate.decide(late + ms(1), seen(3, true), false, false), Decision::Wait);
        assert_eq!(gate.decide(late + ms(1) + SCRIPT_WAIT, seen(3, true), false, false), Decision::TickScriptTimeout);
    }

    // A path search under way gets what real time gives it: the tick waits for it, up to 50 ms from the last tick.
    #[test]
    fn a_path_search_gets_real_times_tick() {
        let start = Instant::now();
        let ms = Duration::from_millis;
        let mut gate = Gate::default();
        gate.decide(start, seen(1, false), true, false);
        assert_eq!(gate.decide(start + ms(2), seen(1, true), true, true), Decision::Wait, "searching");
        assert_eq!(gate.decide(start + ms(20), seen(1, true), true, false), Decision::Tick, "the search ended");
        let waited = gate.ticked(start + ms(20));
        assert_eq!(waited, Waited { markers: ms(2), scripts: Duration::ZERO, paths: ms(18) });
        let next = start + ms(20);
        gate.decide(next, seen(1, true), true, true);
        assert_eq!(gate.decide(next + ms(49), seen(1, true), true, true), Decision::Wait);
        assert_eq!(
            gate.decide(next + ms(50), seen(1, true), true, true),
            Decision::Tick,
            "a tick's worth of wall time"
        );
    }

    // A marker is `ticksync:tick` with a long and a byte; anything else is not one.
    #[test]
    fn markers_are_read_from_their_channel() {
        use azalea_protocol::packets::game::ClientboundCustomPayload;
        let payload = |channel: &str, data: Vec<u8>| {
            ClientboundGamePacket::CustomPayload(ClientboundCustomPayload {
                identifier: azalea::Identifier::new(channel),
                data: azalea::buf::UnsizedByteArray(data),
            })
        };
        let mut data = 1234i64.to_be_bytes().to_vec();
        data.push(0);
        assert_eq!(read_marker(&payload(TICK_CHANNEL, data.clone())), Some((1234, 0)));
        data[8] = FLAG_END;
        assert_eq!(read_marker(&payload(TICK_CHANNEL, data)), Some((1234, FLAG_END)));
        assert_eq!(read_marker(&payload("minecraft:brand", b"vanilla".to_vec())), None);
        assert_eq!(read_marker(&payload(TICK_CHANNEL, vec![1, 2])), None, "too short");
        let hello = hello_packet();
        assert_eq!(hello.identifier.to_string(), HELLO_CHANNEL);
        assert_eq!(&hello.data[..], &[PROTOCOL_VERSION]);
    }

    // The runtimes' caught-up ticks gate the engine; one that sleeps with nothing due holds nothing back.
    #[test]
    fn runtimes_gate_the_ticks() {
        let sprint = Sprint::default();
        assert!(sprint.scripts_caught_up(10), "no runtime");
        let first = sprint.register_script();
        let second = sprint.register_script();
        assert!(sprint.scripts_caught_up(10), "both idle");
        first.store(9, Ordering::Release);
        assert!(!sprint.scripts_caught_up(10));
        first.store(10, Ordering::Release);
        second.store(12, Ordering::Release);
        assert!(sprint.scripts_caught_up(10));
        sprint.set_on(true);
        assert_eq!(sprint.ticks(), 0);
        assert!(sprint.is_on());
    }
}
