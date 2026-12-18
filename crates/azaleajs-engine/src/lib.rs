//! The bot engine.
//!
//! Every bot lives in ONE azalea ECS (one bevy `World`), so chunks are shared between bots in the same world and
//! the per-bot cost is a connection plus a few components. The ECS runs on its own thread ("engine thread") inside
//! a tokio `LocalSet`, as azalea requires.
//!
//! Bots are added with [`Engine::spawn`]. Each bot's azalea events are converted on the engine thread into
//! [`BotMsg`]s and sent to the sink the caller gave (a JS runtime thread). Actions and queries go the other way
//! through [`ops`], called directly on the bot's [`azalea::Client`] from the caller's thread: a `Client` is a
//! handle (an `Arc` of the ECS lock plus an entity id), so calling it from another thread only takes the ECS
//! lock for the length of the call. No lock is ever held across an `await`.

pub mod classes;
pub mod classify;
pub mod convert;
pub mod diag;
pub mod gamedata;
pub mod goals;
pub mod measure;
pub mod metrics;
pub mod ops;
pub mod registry;
pub mod screenshot;
pub mod sim;
pub mod snapshot;
pub mod sprint;
pub mod stats;
pub mod textures;
mod timing;

use std::collections::HashMap;
use std::sync::Arc;
use std::thread;
use std::time::Duration;

use anyhow::{Context, Result, anyhow};
use azalea::Client;
use azalea::StartClientOpts;
use azalea::app::{App, PluginGroup};
use azalea::ecs::schedule::IntoScheduleConfigs;
use azalea::ecs::world::World;
use azalea::protocol::address::{ResolvedAddr, ServerAddr};
use azalea_client::account::Account;
use azalea_client::join::ConnectOpts;
use crossbeam_channel::Sender;
use parking_lot::RwLock;
use serde_json::Value;
use tokio::sync::mpsc;

pub use stats::Stats;

/// A bot's id inside this process. Never reused.
pub type BotId = u64;

/// What the engine tells the owner of a bot.
pub enum BotMsg {
    /// The bot's entity exists and actions can be sent to it (it may still be logging in).
    Started { id: BotId, client: Client },
    /// An event: `name` is azalea's `Event` name or the clientbound packet's (see `convert.rs`), `data` its JSON.
    Event { id: BotId, name: &'static str, data: Value },
    /// Game ticks passed for this bot (azalea's `Event::Tick`). Ticks are state, not events: while one `Tick` is
    /// still queued, later ticks only add to its count (`ticks`, which the receiver takes with a swap to 0), so a
    /// runtime that fell behind finds one message per bot, not one per tick.
    Tick { id: BotId, ticks: Arc<std::sync::atomic::AtomicU32> },
    /// The bot is gone: kicked, disconnected or never connected. No more messages follow for it.
    Ended { id: BotId, reason: String },
}

/// How a bot logs in.
#[derive(Clone, Debug, Default)]
pub enum Auth {
    #[default]
    Offline,
    /// Microsoft login through azalea-auth's device-code flow, cached by email.
    Microsoft { email: String },
}

/// Everything needed to start one bot.
#[derive(Clone, Debug)]
pub struct BotSpec {
    pub username: String,
    /// What a player types: `host`, `host:port` or an IP; names use the `_minecraft._tcp` SRV record.
    pub address: String,
    pub auth: Auth,
    pub view_distance: u8,
    /// A bot with no server (tests): see [`sim`].
    pub simulated: bool,
    /// The host the handshake names instead of the address's, for a proxy that reads a login ticket from it.
    pub handshake_host: Option<String>,
}

enum Cmd {
    Spawn { id: BotId, spec: BotSpec, sink: Sender<BotMsg> },
}

/// Extra setup for the azalea `App`, run on the engine thread before the ECS starts (the renderer plugs in here).
pub type AppHook = Box<dyn FnOnce(&mut App) + Send>;

/// The running engine. Cheap to clone.
#[derive(Clone)]
pub struct Engine {
    cmd_tx: mpsc::UnboundedSender<Cmd>,
    pub stats: Arc<Stats>,
    pub ecs: Arc<RwLock<World>>,
    next_id: Arc<std::sync::atomic::AtomicU64>,
    /// Simulated bots by id, and what they sent (only for an engine started with [`Engine::start_simulated`]).
    pub simulated: Arc<parking_lot::Mutex<HashMap<BotId, sim::SimulatedBot>>>,
    pub sent: Option<sim::SentLog>,
    pub sent_config: Option<sim::SentConfigLog>,
    /// The bots and worlds as of the last game tick (read without the ECS lock).
    pub snapshots: snapshot::Snapshots,
    /// Sprint mode (`run --sprint`, see [`sprint`]): off unless a run turns it on.
    pub sprint: Arc<sprint::Sprint>,
}

impl Engine {
    /// Starts the engine thread and waits until the ECS is running.
    pub fn start(hook: Option<AppHook>) -> Result<Engine> {
        Self::start_inner(hook, None, None, None)
    }

    /// Another engine (another ECS, on its own thread) that adds to the same stats. A process runs several when it
    /// has more bots than one ECS thread can read packets for.
    pub fn start_sharing(hook: Option<AppHook>, stats: Arc<Stats>) -> Result<Engine> {
        Self::start_inner(hook, None, None, Some(stats))
    }

    /// An engine for simulated bots (tests): every packet a bot sends is recorded.
    pub fn start_simulated() -> Result<Engine> {
        let log: sim::SentLog = Default::default();
        let config_log: sim::SentConfigLog = Default::default();
        let hook = sim::record_sent_packets(log.clone(), config_log.clone());
        Self::start_inner(Some(hook), Some(log), Some(config_log), None)
    }

    /// The handle of a simulated bot, once its entity exists.
    pub fn simulated_bot(&self, id: BotId, timeout: Duration) -> Option<sim::SimulatedBot> {
        let until = std::time::Instant::now() + timeout;
        loop {
            if let Some(bot) = self.simulated.lock().get(&id) {
                return Some(bot.clone());
            }
            if std::time::Instant::now() > until {
                return None;
            }
            thread::sleep(Duration::from_millis(10));
        }
    }

    fn start_inner(
        hook: Option<AppHook>,
        sent: Option<sim::SentLog>,
        sent_config: Option<sim::SentConfigLog>,
        stats: Option<Arc<Stats>>,
    ) -> Result<Engine> {
        let (cmd_tx, cmd_rx) = mpsc::unbounded_channel::<Cmd>();
        let (ready_tx, ready_rx) = std::sync::mpsc::channel::<Arc<RwLock<World>>>();
        let stats = stats.unwrap_or_else(|| Arc::new(Stats::new()));
        let thread_stats = stats.clone();
        let simulated: Arc<parking_lot::Mutex<HashMap<BotId, sim::SimulatedBot>>> = Default::default();
        let thread_simulated = simulated.clone();
        let thread_sent = sent.clone();
        let thread_sent_config = sent_config.clone();
        let snapshots = snapshot::Snapshots::default();
        let thread_snapshots = snapshots.clone();
        let sprint: Arc<sprint::Sprint> = Default::default();
        let thread_sprint = sprint.clone();
        thread::Builder::new()
            .name("azaleajs-engine".to_owned())
            .spawn(move || {
                run_engine_thread(
                    hook,
                    cmd_rx,
                    ready_tx,
                    thread_stats,
                    thread_simulated,
                    (thread_sent, thread_sent_config),
                    (thread_snapshots, thread_sprint),
                )
            })
            .context("could not start the engine thread")?;
        let ecs = ready_rx
            .recv_timeout(Duration::from_secs(60))
            .map_err(|_| anyhow!("the engine did not start within 60 s"))?;
        Ok(Engine {
            cmd_tx,
            stats,
            ecs,
            next_id: Arc::new(std::sync::atomic::AtomicU64::new(1)),
            simulated,
            sent,
            sent_config,
            snapshots,
            sprint,
        })
    }

    /// The chunk columns this engine's worlds hold now, as (world name, x, z): a column stays while a bot has it in
    /// view (azalea's shared chunk storage).
    pub fn loaded_columns(&self) -> Vec<(String, i32, i32)> {
        let ecs = self.ecs.read();
        let Some(worlds) = ecs.get_resource::<azalea::world::Worlds>() else {
            return Vec::new();
        };
        let mut columns = Vec::new();
        for (name, world) in &worlds.map {
            let Some(world) = world.upgrade() else {
                continue;
            };
            let world = world.read();
            for position in world.chunks.0.chunks().iter() {
                if world.chunks.0.get(position).is_some() {
                    columns.push((name.0.to_string(), position.x, position.z));
                }
            }
        }
        columns
    }

    /// A fresh bot id.
    pub fn next_bot_id(&self) -> BotId {
        self.next_id.fetch_add(1, std::sync::atomic::Ordering::Relaxed)
    }

    /// Starts a bot. Its messages go to `sink`, starting with [`BotMsg::Started`] (or [`BotMsg::Ended`] if it
    /// could not be started at all).
    pub fn spawn(&self, id: BotId, spec: BotSpec, sink: Sender<BotMsg>) {
        let command = Cmd::Spawn { id, spec, sink: sink.clone() };
        if self.cmd_tx.send(command).is_err() {
            let _ = sink.send(BotMsg::Ended { id, reason: "the engine has stopped".to_owned() });
        }
    }
}

type SimulatedBots = Arc<parking_lot::Mutex<HashMap<BotId, sim::SimulatedBot>>>;
type SentLogs = (Option<sim::SentLog>, Option<sim::SentConfigLog>);

fn run_engine_thread(
    hook: Option<AppHook>,
    cmd_rx: mpsc::UnboundedReceiver<Cmd>,
    ready_tx: std::sync::mpsc::Sender<Arc<RwLock<World>>>,
    stats: Arc<Stats>,
    simulated: SimulatedBots,
    sent: SentLogs,
    (snapshots, sprint): (snapshot::Snapshots, Arc<sprint::Sprint>),
) {
    let runtime = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(2)
        .thread_name("azaleajs-net")
        .enable_all()
        .build()
        .expect("tokio runtime");
    let local = tokio::task::LocalSet::new();
    local.block_on(&runtime, async move {
        let mut app = App::new();
        // azalea caps its I/O and async-compute pools at 4 threads each. Hundreds of bots write packets on the I/O
        // pool and search paths on the async-compute pool; give both a share of the machine so a busy crowd can't
        // starve a joining bot's handshake.
        let pools = azalea_client::task_pool::TaskPoolPlugin {
            task_pool_options: azalea_client::task_pool::TaskPoolOptions {
                io: azalea_client::task_pool::TaskPoolThreadAssignmentPolicy {
                    min_threads: 2,
                    max_threads: 16,
                    percent: 0.25,
                },
                async_compute: azalea_client::task_pool::TaskPoolThreadAssignmentPolicy {
                    min_threads: 2,
                    max_threads: 16,
                    percent: 0.25,
                },
                // With single-threaded schedules (`run --ecs single`) nothing fans systems out any more; a one-thread
                // compute pool also makes `par_iter` (the path obstruction check, fluids) run inline on the engine
                // thread instead of waking pool threads every tick. The pool is the process's, set by the first engine.
                compute: if single_threaded_schedules() {
                    azalea_client::task_pool::TaskPoolThreadAssignmentPolicy {
                        min_threads: 1,
                        max_threads: 1,
                        percent: 1.0,
                    }
                } else {
                    azalea_client::task_pool::TaskPoolOptions::default().compute
                },
                ..Default::default()
            },
        };
        // Without azalea's auto-reconnect: the run decides when a bot comes back (sessions, hoppers, kicks in a
        // session run). Left on, it rejoined every bot the run had quit 5 s later, under the same entity, racing the
        // run's own rejoin: each connection kicked the other ("You logged in from another location").
        app.add_plugins((
            azalea_client::DefaultPlugins.set(pools),
            azalea::bot::DefaultBotPlugins.build().disable::<azalea::auto_reconnect::AutoReconnectPlugin>(),
        ));
        timing::add_schedule_timing(&mut app, stats.clone());
        app.insert_resource(snapshots.clone());
        app.insert_resource(sprint::SprintHandle(sprint.clone()));
        app.insert_resource(measure::Measure::new(stats.clone()));
        app.init_resource::<EarlyConnectionFailures>();
        app.add_systems(
            azalea::app::Update,
            record_early_connection_failures
                .after(azalea_client::join::poll_create_connection_task)
                .ambiguous_with_all(),
        );
        app.add_systems(
            azalea::core::tick::GameTick,
            // They only read what physics wrote; the order against systems that also read it does not matter.
            (snapshot::publish, measure::measure).after(azalea::physics::PhysicsSystems).ambiguous_with_all(),
        );
        app.add_systems(azalea::app::Update, measure::count_paths.ambiguous_with_all());
        app.add_systems(azalea::app::Update, measure::track_configuration.ambiguous_with_all());
        app.add_systems(
            azalea::app::Update,
            measure::count_path_requests.before(azalea::pathfinder::PathfinderSystems).ambiguous_with_all(),
        );
        app.add_observer(measure::on_read_error);
        app.add_observer(measure::on_encryption_request);
        app.add_observer(measure::count_position_packets);
        if let Some(hook) = hook {
            hook(&mut app);
        }
        // azalea's runner with the sprint gate (sprint.rs): its loop line for line while sprint is off.
        let (ecs, start_running_systems, _appexit_rx) = sprint::start_runner(app.main_mut(), sprint);
        ecs.write().insert_resource(azalea::TokioRuntimeHandle(tokio::runtime::Handle::current()));
        start_running_systems();
        let _ = ready_tx.send(ecs.clone());
        command_loop(ecs, cmd_rx, stats, simulated, sent).await;
    });
}

async fn command_loop(
    ecs: Arc<RwLock<World>>,
    mut cmd_rx: mpsc::UnboundedReceiver<Cmd>,
    stats: Arc<Stats>,
    simulated: SimulatedBots,
    sent: SentLogs,
) {
    let resolved: Arc<tokio::sync::Mutex<HashMap<String, ResolvedAddr>>> = Default::default();
    while let Some(cmd) = cmd_rx.recv().await {
        // Every command is a bot to connect: the attempt counts before anything can fail.
        stats.connect_attempts.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
        match cmd {
            Cmd::Spawn { id, spec, sink } if spec.simulated => {
                let ecs = ecs.clone();
                let stats = stats.clone();
                let simulated = simulated.clone();
                let sent_config = sent.1.clone().unwrap_or_default();
                let sent = sent.0.clone().unwrap_or_default();
                tokio::task::spawn_local(async move {
                    let (event_tx, event_rx) = mpsc::unbounded_channel();
                    let username = spec.username.clone();
                    let spawn_ecs = ecs.clone();
                    let entity =
                        tokio::task::spawn_blocking(move || sim::spawn_entity(&spawn_ecs, &username, event_tx))
                            .await
                            .expect("simulated bot entity");
                    let client = Client::new(entity, ecs);
                    simulated
                        .lock()
                        .insert(id, sim::SimulatedBot { entity, client: client.clone(), sent, sent_config });
                    stats.connected.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                    let _ = sink.send(BotMsg::Started { id, client: client.clone() });
                    let started = std::time::Instant::now();
                    let _ =
                        tokio::spawn(forward_events(id, spec.username.clone(), client, event_rx, sink, stats, started))
                            .await;
                });
            }
            Cmd::Spawn { id, spec, sink } => {
                let ecs = ecs.clone();
                let stats = stats.clone();
                let resolved = resolved.clone();
                tokio::task::spawn_local(async move {
                    let name = spec.username.clone();
                    if let Err(error) = run_bot(ecs, id, spec, sink.clone(), stats.clone(), resolved).await {
                        stats.record_failed_connect(&name, &format!("{error:#}"));
                        stats.errors.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
                        let _ = sink.send(BotMsg::Ended { id, reason: format!("could not start: {error:#}") });
                    }
                });
            }
        }
    }
}

/// Resolves an address the way the vanilla client does (SRV, then A), once per distinct address.
async fn resolve(cache: &tokio::sync::Mutex<HashMap<String, ResolvedAddr>>, address: &str) -> Result<ResolvedAddr> {
    let mut cache = cache.lock().await;
    if let Some(found) = cache.get(address) {
        return Ok(found.clone());
    }
    let server_addr = ServerAddr::try_from(address).map_err(|_| anyhow!("not a server address: {address}"))?;
    let resolved =
        ResolvedAddr::new(server_addr).await.map_err(|error| anyhow!("could not resolve {address}: {error}"))?;
    cache.insert(address.to_owned(), resolved.clone());
    Ok(resolved)
}

async fn make_account(spec: &BotSpec) -> Result<Account> {
    match &spec.auth {
        Auth::Offline => Ok(Account::offline(&spec.username)),
        Auth::Microsoft { email } => {
            Account::microsoft(email).await.map_err(|error| anyhow!("Microsoft login for {email} failed: {error}"))
        }
    }
}

async fn run_bot(
    ecs: Arc<RwLock<World>>,
    id: BotId,
    spec: BotSpec,
    sink: Sender<BotMsg>,
    stats: Arc<Stats>,
    resolved_cache: Arc<tokio::sync::Mutex<HashMap<String, ResolvedAddr>>>,
) -> Result<()> {
    let connect_started = std::time::Instant::now();
    let mut address = resolve(&resolved_cache, &spec.address).await?;
    if let Some(host) = &spec.handshake_host {
        address.server.host = host.clone();
    }
    let account = make_account(&spec).await?;

    if std::env::var_os("AZALEAJS_DEBUG_JOIN").is_some() {
        eprintln!("[join] bot {id} ({}) connecting", spec.username);
    }
    close_earlier_connection(&ecs, account.uuid(), &stats).await;
    let (event_tx, event_rx) = mpsc::unbounded_channel();
    stats.connected.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
    let client = Client::start_client(StartClientOpts {
        ecs_lock: ecs,
        account,
        connect_opts: ConnectOpts { address, server_proxy: None, sessionserver_proxy: None },
        event_sender: Some(event_tx.clone()),
    })
    .await;
    let information = client_information(spec.view_distance);
    // A connection that failed before start_client attached this client's event channel never reached it (azalea
    // forwards ConnectionFailed only to a client that has one): hand it over now, so the bot ends with the error.
    let early = client.ecs.write().resource_mut::<EarlyConnectionFailures>().0.remove(&client.entity);
    if let Some(error) = early {
        let _ = event_tx.send(azalea::Event::ConnectionFailed(error));
    }
    let _ = client.set_client_information(information);
    if std::env::var_os("AZALEAJS_DEBUG_JOIN").is_some() {
        eprintln!("[join] bot {id} started");
    }
    let _ = sink.send(BotMsg::Started { id, client: client.clone() });
    // Converting a bot's events is the heaviest per-bot work outside the ECS (every packet is an event): it runs on
    // the multi-threaded pool, so the engine thread only runs the ECS.
    let _ =
        tokio::spawn(forward_events(id, spec.username.clone(), client, event_rx, sink, stats, connect_started)).await;
    Ok(())
}

/// The ClientInformation every bot sends: the view distance as given, and `allows_listing` on (azalea's default is
/// off), so the bots show in the server list as players do.
pub fn client_information(view_distance: u8) -> azalea_client::ClientInformation {
    azalea_client::ClientInformation { view_distance, allows_listing: true, ..Default::default() }
}

/// azalea keeps one entity per account (by its uuid) and gives a join for an account it knows that same entity back:
/// the old one while its connection is still alive, else the old entity reconnected, where the old connection's last
/// events (a kick for the duplicate login) can still land. A bot that rejoins (sessions, hoppers) starts clean instead:
/// its earlier connection is closed (waiting up to 5 s), and the account is taken out of the index so the join makes
/// a new entity.
async fn close_earlier_connection(ecs: &Arc<RwLock<World>>, uuid: uuid::Uuid, stats: &Stats) {
    use azalea::entity::LocalEntity;
    use azalea::entity::indexing::EntityUuidIndex;
    use azalea_client::connection::RawConnection;
    let earlier = {
        let ecs = ecs.read();
        ecs.get_resource::<EntityUuidIndex>()
            .and_then(|index| index.get(&uuid))
            .filter(|entity| ecs.get::<LocalEntity>(*entity).is_some())
    };
    let Some(entity) = earlier else {
        return;
    };
    let alive = |ecs: &Arc<RwLock<World>>| ecs.read().get::<RawConnection>(entity).is_some_and(RawConnection::is_alive);
    if alive(ecs) {
        // The bot left on purpose; its old connection closing is not a lost bot.
        stats.quitting.lock().insert(entity.to_bits());
        ecs.write().write_message(azalea_client::disconnect::DisconnectEvent { entity, reason: None });
        for _ in 0..100 {
            tokio::time::sleep(Duration::from_millis(50)).await;
            if !alive(ecs) {
                break;
            }
        }
    }
    let mut ecs = ecs.write();
    if let Some(mut index) = ecs.get_resource_mut::<EntityUuidIndex>()
        && index.get(&uuid) == Some(entity)
    {
        index.remove(&uuid);
    }
}

/// Converts a bot's azalea events and sends them on until it is gone.
async fn forward_events(
    id: BotId,
    name: String,
    client: Client,
    mut event_rx: mpsc::UnboundedReceiver<azalea::Event>,
    sink: Sender<BotMsg>,
    stats: Arc<Stats>,
    connect_started: std::time::Instant,
) {
    let mut converter = convert::Converter::new(id, &name, client.clone(), stats.clone(), connect_started);
    let mut ended: Option<String> = None;
    let diag = diag::enabled();
    let mut backlog = 0;
    while let Some(event) = event_rx.recv().await {
        if diag {
            let now = event_rx.len();
            diag::event_backlog(backlog, now);
            backlog = now;
        }
        let messages = converter.convert(&event);
        for message in messages {
            if let BotMsg::Ended { reason, .. } = &message {
                ended = Some(reason.clone());
                continue;
            }
            if sink.send(message).is_err() {
                // The owner is gone: drop the bot.
                client.disconnect();
                return;
            }
        }
        if ended.is_some() {
            break;
        }
    }
    if diag {
        diag::event_backlog(backlog, 0);
    }
    converter.finish();
    let reason = ended.unwrap_or_else(|| "disconnected".to_owned());
    let _ = sink.send(BotMsg::Ended { id, reason });
    // Remove the entity so a long run with rejoins does not keep dead bots in the ECS.
    client.disconnect();
}

/// Whether engines started from now on run their schedules on their own thread (`run --ecs single`), not on bevy's
/// shared compute pool. See [`set_single_threaded_schedules`].
static SINGLE_THREADED_SCHEDULES: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

/// `run --ecs single`: every engine started from now on runs its schedules' systems one after another on its own engine
/// thread instead of fanning them out to bevy's compute pool. A process with an engine per bot or two (sculk's swarm:
/// 64 engines of one bot) spent most of its CPU handing each engine's few hundred systems, 60 frames a second, to the
/// one shared pool and waking its threads (futexes, work stealing); the engines are its parallelism already.
pub fn set_single_threaded_schedules(on: bool) {
    SINGLE_THREADED_SCHEDULES.store(on, std::sync::atomic::Ordering::Relaxed);
}

pub(crate) fn single_threaded_schedules() -> bool {
    SINGLE_THREADED_SCHEDULES.load(std::sync::atomic::Ordering::Relaxed)
}

/// `--rcvbuf`: SO_RCVBUF in bytes for every connection this process opens from now on (0: the system's).
pub fn set_receive_buffer(bytes: u32) {
    azalea::protocol::connect::RECEIVE_BUFFER.store(bytes, std::sync::atomic::Ordering::Relaxed);
}

/// Connection failures of clients that had no event channel yet (see `run_bot`).
#[derive(Default, azalea::ecs::prelude::Resource)]
struct EarlyConnectionFailures(HashMap<azalea::ecs::entity::Entity, Arc<azalea::protocol::connect::ConnectionError>>);

/// azalea's `connection_failed_listener` sends ConnectionFailed only to a client with `LocalPlayerEvents`, which
/// `start_client` inserts after the join has started: a refused local connection can fail before that and be lost,
/// leaving the bot to wait out its join timeout. Those are kept here for `run_bot`.
fn record_early_connection_failures(
    mut events: azalea::ecs::message::MessageReader<azalea_client::join::ConnectionFailedEvent>,
    query: azalea::ecs::system::Query<Option<&azalea::events::LocalPlayerEvents>>,
    mut early: azalea::ecs::system::ResMut<EarlyConnectionFailures>,
) {
    for event in events.read() {
        if query.get(event.entity).is_ok_and(|events| events.is_none()) {
            early.0.insert(event.entity, event.error.clone());
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // Listed in the server list, and the view distance sent as given (no clamp).
    #[test]
    fn client_information_allows_listing_and_keeps_the_view_distance() {
        for distance in [0u8, 1, 4, 12, 33, 255] {
            let information = client_information(distance);
            assert!(information.allows_listing);
            assert_eq!(information.view_distance, distance);
        }
    }

    // `--host` as a player types it: a name from /etc/hosts with a port, a bare IP on the default port. (SRV records
    // go through the same azalea resolver; there is no DNS server in the test.)
    #[tokio::test]
    async fn resolves_addresses_as_a_player_types_them() {
        let cache = Default::default();
        let named = resolve(&cache, "localhost:25600").await.unwrap();
        assert!(named.socket.ip().is_loopback(), "{:?}", named.socket);
        assert_eq!(named.socket.port(), 25600);
        let bare = resolve(&cache, "127.0.0.1").await.unwrap();
        assert_eq!(bare.socket.to_string(), "127.0.0.1:25565");
        assert!(cache.lock().await.contains_key("localhost:25600"), "resolved once, then cached");
        assert!(resolve(&cache, "not a host:x").await.is_err());
    }
}
