//! Process-wide counters for the progress line, the report's totals and the metrics.
//!
//! Every counter is an atomic so any thread can bump it. Latencies go into log-scale histograms with four buckets
//! per octave over microseconds.

use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Instant;

const BUCKETS: usize = 112;

/// A lock-free latency histogram (microseconds, four buckets per octave).
pub struct Histogram {
    buckets: Vec<AtomicU64>,
}

impl Default for Histogram {
    fn default() -> Self {
        Self::new()
    }
}

impl Histogram {
    pub fn new() -> Histogram {
        let mut buckets = Vec::with_capacity(BUCKETS);
        for _ in 0..BUCKETS {
            buckets.push(AtomicU64::new(0));
        }
        Histogram { buckets }
    }

    fn index(micros: u64) -> usize {
        if micros == 0 {
            return 0;
        }
        let top = 63 - micros.leading_zeros() as usize;
        let next_two = if top >= 2 { ((micros >> (top - 2)) & 3) as usize } else { (micros << (2 - top) & 3) as usize };
        (top * 4 + next_two + 1).min(BUCKETS - 1)
    }

    fn upper_edge_micros(index: usize) -> f64 {
        if index == 0 {
            return 0.0;
        }
        let top = (index - 1) / 4;
        let fraction = (index - 1) % 4;
        2f64.powi(top as i32) * (1.0 + (fraction as f64 + 1.0) / 4.0)
    }

    pub fn record_micros(&self, micros: u64) {
        self.buckets[Self::index(micros)].fetch_add(1, Ordering::Relaxed);
    }

    pub fn snapshot(&self) -> Vec<u64> {
        let mut counts = Vec::with_capacity(BUCKETS);
        for bucket in &self.buckets {
            counts.push(bucket.load(Ordering::Relaxed));
        }
        counts
    }

    /// The quantile `p` (0..1) in milliseconds of a snapshot (or of a difference of two snapshots).
    pub fn quantile_ms(counts: &[u64], p: f64) -> f64 {
        let total: u64 = counts.iter().sum();
        if total == 0 {
            return 0.0;
        }
        let wanted = ((p * total as f64).ceil() as u64).max(1);
        let mut seen = 0;
        for (index, count) in counts.iter().enumerate() {
            seen += count;
            if seen >= wanted {
                return Self::upper_edge_micros(index) / 1000.0;
            }
        }
        Self::upper_edge_micros(BUCKETS - 1) / 1000.0
    }
}

macro_rules! counters {
    ($($name:ident),* $(,)?) => {
        /// Every counter the engine and the scripts keep.
        pub struct Stats {
            pub started: Instant,
            /// Bots that are leaving on their own (quit), whose disconnect is not a loss.
            pub quitting: parking_lot::Mutex<std::collections::HashSet<u64>>,
            $(pub $name: AtomicU64,)*
            pub rtt: Histogram,
            pub ack: Histogram,
            /// How long each Update / GameTick schedule run held the ECS (microseconds).
            pub update_time: Histogram,
            pub tick_time: Histogram,
            /// How long each join took, from connecting to being in the world, in milliseconds (the newest
            /// [`JOINS_KEPT`]).
            pub joins: Samples,
            /// Latency rings (the newest [`RING`] each, in milliseconds, see [`crate::metrics`]): connecting to
            /// the server's login success, each route search, each GOAP plan.
            pub login_times: Samples,
            pub path_times: Samples,
            pub plan_times: Samples,
            /// The first few bad streams, `(bot, state)`, for the run's `<bot>: bad stream in <state>` lines;
            /// the run takes them as it prints them.
            pub bad_streams: parking_lot::Mutex<Vec<(String, &'static str)>>,
            /// Connection events worth a line (a failed connect, a disconnect with the server's reason, an encryption
            /// request), by bot name; the run takes them as it prints them.
            pub notes: parking_lot::Mutex<Vec<ConnectionNote>>,
            /// Bots past the server's login success and not yet in the game (the `config` state).
            pub configuring: parking_lot::Mutex<std::collections::HashSet<u64>>,
            /// Bots the server asked for encryption: the kick that follows gets no line of its own.
            pub encryption_refused: parking_lot::Mutex<std::collections::HashSet<String>>,
            /// The bots (by name) that reached the game at least once, for `in_play`.
            pub ever_in_play: parking_lot::Mutex<std::collections::HashSet<String>>,
            /// Each bot's worker (by name: the runtime the run gave it); the failed connects and bad streams that get a
            /// line are limited per worker.
            pub workers: parking_lot::RwLock<std::collections::HashMap<String, usize>>,
            /// Per worker, the failed connects and bad streams counted so far.
            pub worker_counts: parking_lot::Mutex<std::collections::HashMap<usize, (u64, u64)>>,
            /// The metrics' window (see [`Stats::recent`]): the reading it starts at and the next one.
            window: parking_lot::Mutex<(Reading, Reading)>,
            /// The run sprints (`run --sprint`): the server's tick rate is the achieved one, and the client cannot fall
            /// behind it (the server waits), so no tick is given up and no interval is `client_behind`.
            pub sprinting: std::sync::atomic::AtomicBool,
            /// While sprinting: the first and the latest game time any bot got from the server (`SetTime`), for how far
            /// the server's game time went against the bots' virtual time.
            pub game_time_first: AtomicU64,
            pub game_time_last: AtomicU64,
        }

        impl Stats {
            pub fn new() -> Stats {
                let started = Instant::now();
                Stats {
                    started,
                    quitting: Default::default(),
                    $($name: AtomicU64::new(0),)*
                    rtt: Histogram::new(),
                    ack: Histogram::new(),
                    update_time: Histogram::new(),
                    tick_time: Histogram::new(),
                    joins: Samples::new(JOINS_KEPT),
                    login_times: Samples::new(RING),
                    path_times: Samples::new(RING),
                    plan_times: Samples::new(RING),
                    bad_streams: Default::default(),
                    notes: Default::default(),
                    configuring: Default::default(),
                    encryption_refused: Default::default(),
                    ever_in_play: Default::default(),
                    workers: Default::default(),
                    worker_counts: Default::default(),
                    window: parking_lot::Mutex::new((Reading::zero(started), Reading::zero(started))),
                    sprinting: std::sync::atomic::AtomicBool::new(false),
                    game_time_first: AtomicU64::new(0),
                    game_time_last: AtomicU64::new(0),
                }
            }

            /// Every counter by name, for the report and for scripts.
            pub fn values(&self) -> Vec<(&'static str, u64)> {
                vec![$((stringify!($name), self.$name.load(Ordering::Relaxed)),)*]
            }

            /// A bot reached the game: `in_play` counts each bot once however often it rejoins (`sessions` counts every
            /// time). True the first time.
            pub fn record_in_play(&self, bot: &str) -> bool {
                let first = self.ever_in_play.lock().insert(bot.to_owned());
                if first {
                    self.in_play.fetch_add(1, Ordering::Relaxed);
                }
                first
            }
        }
    };
}

counters!(
    connected,
    in_play,
    failed_connect,
    lost,
    kicks,
    // Kicks by reason (see KickReason): a timeout, the server refusing the login (full, throttled), anything else.
    kicks_timeout,
    kicks_refused,
    kicks_other,
    online,
    sessions,
    rejoins,
    ticks,
    moves,
    digs,
    places,
    attacks,
    chats,
    commands,
    deaths,
    chunks,
    packets,
    rx_bytes,
    paths_found,
    paths_partial,
    paths_none,
    plan_ns,
    goals_reached,
    goals_failed,
    entities_added,
    game_ticks,
    game_wall_ns,
    bad_stream,
    problems,
    path_nodes,
    decode_skipped,
    ticks_given_up,
    logins,
    // The metrics' own counters (see metrics.rs).
    connect_attempts,
    disconnects,
    errors,
    position_packets,
    place_attempts,
    break_attempts,
    planner_invocations,
    planner_failures,
    // Every path request (a goto), and the searches a stop or a new goto cut short.
    path_requests,
    path_cancels,
);

/// How many failed connects of each worker get a line.
pub const CONNECT_LINES: u64 = 3;

/// A connection event the run prints a line for.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum ConnectionNote {
    /// `<bot>: connect failed: <errno>`.
    ConnectFailed { bot: String, error: String },
    /// `<bot>: disconnected in <state>: <reason>`.
    Disconnected { bot: String, state: &'static str, reason: String },
    /// `<bot>: the server asked for encryption: ...`.
    Encryption { bot: String },
}

impl ConnectionNote {
    pub fn bot(&self) -> &str {
        match self {
            ConnectionNote::ConnectFailed { bot, .. }
            | ConnectionNote::Disconnected { bot, .. }
            | ConnectionNote::Encryption { bot } => bot,
        }
    }

    /// The line.
    pub fn line(&self) -> String {
        match self {
            ConnectionNote::ConnectFailed { bot, error } => format!("{bot}: connect failed: {error}"),
            ConnectionNote::Disconnected { bot, state, reason } => {
                // The reason's printable ASCII, at most 200 bytes.
                let text: String = reason.chars().filter(|c| (' '..='~').contains(c)).take(200).collect();
                format!("{bot}: disconnected in {state}: {text}")
            }
            ConnectionNote::Encryption { bot } => {
                format!(
                    "{bot}: the server asked for encryption: it is in online mode (set online-mode=false, or use --auth microsoft)"
                )
            }
        }
    }
}

/// A connection error as a line prints it: the errno's name (`CONNREFUSED`), else the error's text.
pub fn errno_name(error: &std::io::Error) -> String {
    let name = match error.raw_os_error() {
        Some(1) => "PERM",
        Some(4) => "INTR",
        Some(11) => "AGAIN",
        Some(13) => "ACCES",
        Some(23) => "NFILE",
        Some(24) => "MFILE",
        Some(98) => "ADDRINUSE",
        Some(99) => "ADDRNOTAVAIL",
        Some(100) => "NETDOWN",
        Some(101) => "NETUNREACH",
        Some(103) => "CONNABORTED",
        Some(104) => "CONNRESET",
        Some(105) => "NOBUFS",
        Some(110) => "TIMEDOUT",
        Some(111) => "CONNREFUSED",
        Some(112) => "HOSTDOWN",
        Some(113) => "HOSTUNREACH",
        _ => return error.to_string(),
    };
    name.to_owned()
}

/// How many join times [`Stats::joins`] keeps.
pub const JOINS_KEPT: usize = 65_536;
/// How many samples the latency rings keep.
pub const RING: usize = 1024;

/// The newest `kept` samples of a latency, in milliseconds.
pub struct Samples {
    kept: usize,
    values: parking_lot::Mutex<std::collections::VecDeque<u64>>,
    /// Every sample recorded, kept or not (a reading's mark for [`Samples::since`]).
    recorded: AtomicU64,
}

impl Samples {
    pub fn new(kept: usize) -> Samples {
        Samples { kept: kept.max(1), values: Default::default(), recorded: AtomicU64::new(0) }
    }

    pub fn record(&self, millis: u64) {
        let mut values = self.values.lock();
        if values.len() == self.kept {
            values.pop_front();
        }
        values.push_back(millis);
        self.recorded.fetch_add(1, Ordering::Relaxed);
    }

    /// How many samples were ever recorded.
    pub fn recorded(&self) -> u64 {
        self.recorded.load(Ordering::Relaxed)
    }

    /// The samples recorded after `recorded()` read `mark` (at most the newest kept), summed up.
    pub fn since(&self, mark: u64) -> JoinTimes {
        let values = self.values.lock();
        let fresh = self.recorded.load(Ordering::Relaxed).saturating_sub(mark);
        let newest: Vec<u64> =
            values.iter().skip(values.len().saturating_sub(fresh.min(usize::MAX as u64) as usize)).copied().collect();
        JoinTimes::of(&newest)
    }

    /// Every sample kept, summed up.
    pub fn times(&self) -> JoinTimes {
        self.recent(self.kept)
    }

    /// The newest `count` samples, summed up.
    pub fn recent(&self, count: usize) -> JoinTimes {
        let values = self.values.lock();
        let newest: Vec<u64> = values.iter().skip(values.len().saturating_sub(count)).copied().collect();
        JoinTimes::of(&newest)
    }
}
/// How many bad streams of each worker get a line of their own.
pub const BAD_STREAM_LINES: u64 = 3;

/// Join times: exact samples, sorted, `p` by nearest rank.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct JoinTimes {
    pub samples: usize,
    pub p50_ms: u64,
    pub p99_ms: u64,
    pub max_ms: u64,
    pub avg_ms: u64,
}

impl JoinTimes {
    pub fn of(samples: &[u64]) -> JoinTimes {
        if samples.is_empty() {
            return JoinTimes::default();
        }
        let mut sorted = samples.to_vec();
        sorted.sort_unstable();
        let n = sorted.len();
        let at = |p: f64| sorted[((n as f64 * p) as usize).min(n - 1)];
        JoinTimes {
            samples: n,
            p50_ms: at(0.5),
            p99_ms: at(0.99),
            max_ms: sorted[n - 1],
            avg_ms: sorted.iter().sum::<u64>() / n as u64,
        }
    }
}

impl Default for Stats {
    fn default() -> Self {
        Self::new()
    }
}

impl Stats {
    pub fn add(&self, counter: &AtomicU64, amount: u64) {
        counter.fetch_add(amount, Ordering::Relaxed);
    }

    /// Records one join (connect to in the world).
    pub fn record_join(&self, millis: u64) {
        self.joins.record(millis);
    }

    pub fn join_times(&self) -> JoinTimes {
        self.joins.times()
    }

    /// The join times of the newest `count` joins.
    pub fn join_times_recent(&self, count: usize) -> JoinTimes {
        self.joins.recent(count)
    }

    /// One GOAP plan search that took `millis` and found a plan or not.
    pub fn record_plan(&self, millis: u64, found: bool) {
        self.planner_invocations.fetch_add(1, Ordering::Relaxed);
        if !found {
            self.planner_failures.fetch_add(1, Ordering::Relaxed);
        }
        self.plan_times.record(millis);
    }

    /// Deals the run's bots to their workers (bot name, worker), for the per-worker line limits; a bot the run did not
    /// deal (an MCP player) counts with the others of no worker.
    pub fn set_workers(&self, workers: impl IntoIterator<Item = (String, usize)>) {
        *self.workers.write() = workers.into_iter().collect();
        self.worker_counts.lock().clear();
    }

    /// Counts one failed connect (`.0`) or bad stream (`.1`) on `bot`'s worker; returns that worker's count before it.
    fn count_on_worker(&self, bot: &str, bad_stream: bool) -> u64 {
        let worker = self.workers.read().get(bot).copied().unwrap_or(usize::MAX);
        let mut counts = self.worker_counts.lock();
        let entry = counts.entry(worker).or_default();
        let count = if bad_stream { &mut entry.1 } else { &mut entry.0 };
        *count += 1;
        *count - 1
    }

    /// A connection that failed; the first three of each worker get a line.
    pub fn record_failed_connect(&self, bot: &str, error: &str) {
        self.failed_connect.fetch_add(1, Ordering::Relaxed);
        if self.count_on_worker(bot, false) < CONNECT_LINES {
            self.notes.lock().push(ConnectionNote::ConnectFailed { bot: bot.to_owned(), error: error.to_owned() });
        }
    }

    /// The server closed a bot's connection with a reason (every one gets a line, and is counted by [`KickReason`]);
    /// no line for a bot whose encryption request already got one.
    pub fn record_disconnected(&self, bot: &str, state: &'static str, reason: &str) {
        let counter = match KickReason::of(reason) {
            KickReason::Timeout => &self.kicks_timeout,
            KickReason::Refused => &self.kicks_refused,
            KickReason::Other => &self.kicks_other,
        };
        counter.fetch_add(1, Ordering::Relaxed);
        if self.encryption_refused.lock().remove(bot) {
            return;
        }
        self.notes.lock().push(ConnectionNote::Disconnected { bot: bot.to_owned(), state, reason: reason.to_owned() });
    }

    /// An offline bot was asked for encryption: the server is in online mode.
    pub fn record_encryption_request(&self, bot: &str) {
        self.encryption_refused.lock().insert(bot.to_owned());
        self.notes.lock().push(ConnectionNote::Encryption { bot: bot.to_owned() });
    }

    /// Counts a stream a bot could not read, keeping the first few of each worker for a line of their own.
    pub fn record_bad_stream(&self, bot: &str, state: &'static str) {
        self.errors.fetch_add(1, Ordering::Relaxed);
        self.bad_stream.fetch_add(1, Ordering::Relaxed);
        if self.count_on_worker(bot, true) < BAD_STREAM_LINES {
            self.bad_streams.lock().push((bot.to_owned(), state));
        }
    }

    pub fn get(&self, name: &str) -> u64 {
        for (key, value) in self.values() {
            if key == name {
                return value;
            }
        }
        0
    }

    /// Adds to a counter by name (used by scripts); unknown names are ignored.
    pub fn add_named(&self, name: &str, amount: u64) {
        let counter = match name {
            "digs" => &self.digs,
            "places" => &self.places,
            "attacks" => &self.attacks,
            "chats" => &self.chats,
            "commands" => &self.commands,
            "paths_found" => &self.paths_found,
            "paths_partial" => &self.paths_partial,
            "paths_none" => &self.paths_none,
            "goals_reached" => &self.goals_reached,
            "goals_failed" => &self.goals_failed,
            "rejoins" => &self.rejoins,
            "problems" => &self.problems,
            "plan_ns" => &self.plan_ns,
            "place_attempts" => &self.place_attempts,
            "break_attempts" => &self.break_attempts,
            "errors" => &self.errors,
            _ => return,
        };
        counter.fetch_add(amount, Ordering::Relaxed);
    }
}

/// Why the server kicked a bot, as the curve and the metrics count kicks. Kick reasons are free text: a vanilla reason
/// arrives as a translation azalea renders in English (`disconnect.timeout` is "Timed out"), a plugin's as its own
/// words, so this goes by words in the text (a key azalea does not know stays the key, which also matches).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum KickReason {
    /// The connection timed out (no keep-alive answer, a read timeout) or the login took too long.
    Timeout,
    /// The server would not take the login: full, or throttled for connecting too fast.
    Refused,
    Other,
}

impl KickReason {
    const TIMEOUT: [&'static str; 4] = ["timed out", "timeout", "took too long to log in", "slow_login"];
    const REFUSED: [&'static str; 4] = ["server is full", "server_full", "throttled", "too fast"];

    pub fn of(reason: &str) -> KickReason {
        let text = reason.to_ascii_lowercase();
        if Self::TIMEOUT.iter().any(|word| text.contains(word)) {
            KickReason::Timeout
        } else if Self::REFUSED.iter().any(|word| text.contains(word)) {
            KickReason::Refused
        } else {
            KickReason::Other
        }
    }
}

/// One reading of the counters, the rtt, ack and client tick histograms, the login ring and the process's CPU time;
/// two readings give what happened between them ([`Interval`]).
#[derive(Clone)]
pub struct Reading {
    pub at: Instant,
    values: Vec<(&'static str, u64)>,
    rtt: Vec<u64>,
    ack: Vec<u64>,
    tick_time: Vec<u64>,
    logins: u64,
    cpu_ns: u64,
}

impl Reading {
    pub fn take(stats: &Stats) -> Reading {
        Reading {
            at: Instant::now(),
            values: stats.values(),
            rtt: stats.rtt.snapshot(),
            ack: stats.ack.snapshot(),
            tick_time: stats.tick_time.snapshot(),
            logins: stats.login_times.recorded(),
            cpu_ns: process_cpu_ns(),
        }
    }

    /// Nothing counted yet, at `at` (the stats' start); the process's CPU from now.
    pub fn zero(at: Instant) -> Reading {
        Reading {
            at,
            values: Vec::new(),
            rtt: vec![0; BUCKETS],
            ack: vec![0; BUCKETS],
            tick_time: vec![0; BUCKETS],
            logins: 0,
            cpu_ns: process_cpu_ns(),
        }
    }

    pub fn get(&self, name: &str) -> u64 {
        self.values.iter().find(|(key, _)| *key == name).map(|(_, value)| *value).unwrap_or(0)
    }

    pub fn rtt(&self) -> &[u64] {
        &self.rtt
    }

    pub fn ack(&self) -> &[u64] {
        &self.ack
    }
}

/// How long one client game tick may take: the engine runs `GameTick` 20 times a second.
pub const TICK_BUDGET_MS: f64 = 50.0;

/// What happened between two readings. A latency is `None` when nothing was measured in the interval (no pong, no
/// ack, no login), and so is the tick rate when no bot got the server's time.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Interval {
    pub seconds: f64,
    /// The server's ticks a second, from the game time it sent.
    pub tps: Option<f64>,
    pub rtt_p50_ms: Option<f64>,
    pub rtt_p99_ms: Option<f64>,
    pub ack_p50_ms: Option<f64>,
    pub ack_p99_ms: Option<f64>,
    /// The client's `GameTick` schedule runs (each holds its engine's ECS), p99.
    pub tick_p99_ms: Option<f64>,
    /// The logins that finished in the interval.
    pub login: JoinTimes,
    /// This process's CPU over the interval, in percent of one core.
    pub cpu_percent: f64,
    /// The run sprints: the client paces the server, so it cannot fall behind it.
    pub sprinting: bool,
    deltas: Vec<(&'static str, u64)>,
}

fn quantile(counts: &[u64], p: f64) -> Option<f64> {
    (counts.iter().sum::<u64>() > 0).then(|| Histogram::quantile_ms(counts, p))
}

fn minus(now: &[u64], before: &[u64]) -> Vec<u64> {
    now.iter().zip(before.iter().chain(std::iter::repeat(&0))).map(|(a, b)| a.saturating_sub(*b)).collect()
}

impl Interval {
    pub fn between(stats: &Stats, before: &Reading, now: &Reading) -> Interval {
        let seconds = now.at.saturating_duration_since(before.at).as_secs_f64();
        let deltas: Vec<(&'static str, u64)> =
            now.values.iter().map(|(name, value)| (*name, value.saturating_sub(before.get(name)))).collect();
        let delta = |name: &str| deltas.iter().find(|(key, _)| *key == name).map_or(0, |(_, value)| *value);
        let wall = delta("game_wall_ns") as f64;
        let rtt = minus(&now.rtt, &before.rtt);
        let ack = minus(&now.ack, &before.ack);
        let tick = minus(&now.tick_time, &before.tick_time);
        let cpu = now.cpu_ns.saturating_sub(before.cpu_ns) as f64;
        let mark = before.logins.max(now.logins.saturating_sub(RING as u64));
        let login = if now.logins > before.logins { stats.login_times.since(mark) } else { JoinTimes::default() };
        Interval {
            seconds,
            tps: (wall > 0.0).then(|| delta("game_ticks") as f64 * 1e9 / wall),
            rtt_p50_ms: quantile(&rtt, 0.5),
            rtt_p99_ms: quantile(&rtt, 0.99),
            ack_p50_ms: quantile(&ack, 0.5),
            ack_p99_ms: quantile(&ack, 0.99),
            tick_p99_ms: quantile(&tick, 0.99),
            login,
            cpu_percent: if seconds > 0.0 { cpu * 100.0 / (seconds * 1e9) } else { 0.0 },
            sprinting: stats.sprinting.load(Ordering::Relaxed),
            deltas,
        }
    }

    /// How much a counter went up in the interval.
    pub fn delta(&self, name: &str) -> u64 {
        self.deltas.iter().find(|(key, _)| *key == name).map_or(0, |(_, value)| *value)
    }

    /// The client itself fell behind in the interval: its engines gave up game ticks, or a tick took longer than the
    /// tick's 50 ms (p99). A server that looks slow then may only be a client that is. Never in a sprinted run: the
    /// server waits for the client, whose tick time is then what bounds the speed, not a sign of falling behind.
    pub fn client_behind(&self) -> bool {
        if self.sprinting {
            return false;
        }
        self.delta("ticks_given_up") > 0 || self.tick_p99_ms.is_some_and(|millis| millis > TICK_BUDGET_MS)
    }
}

/// How old the reading the metrics' window starts at gets before the next one takes its place.
pub const WINDOW: std::time::Duration = std::time::Duration::from_secs(10);

impl Stats {
    /// What happened lately, for the metrics (Prometheus, `metrics_snapshot`): the interval from a reading 10 to 20 s
    /// old, when read at least every 10 s; else since the reading before (the first read: since the start).
    pub fn recent(&self) -> Interval {
        let now = Reading::take(self);
        let mut window = self.window.lock();
        let (from, next) = &mut *window;
        if now.at.saturating_duration_since(next.at) >= WINDOW {
            *from = std::mem::replace(next, now.clone());
        }
        Interval::between(self, from, &now)
    }
}

/// This process's CPU time (user and system, every thread) in nanoseconds, from `/proc/self/stat`; 0 where there is
/// none.
pub fn process_cpu_ns() -> u64 {
    let Ok(stat) = std::fs::read_to_string("/proc/self/stat") else {
        return 0;
    };
    let Some(close) = stat.rfind(')') else {
        return 0;
    };
    let fields: Vec<&str> = stat[close + 2..].split_whitespace().collect();
    if fields.len() < 13 {
        return 0;
    }
    let user: u64 = fields[11].parse().unwrap_or(0);
    let system: u64 = fields[12].parse().unwrap_or(0);
    (user + system) * 1_000_000_000 / 100
}

/// Resident memory of this process in MB, from `/proc/self/statm`.
pub fn rss_mb() -> u64 {
    let Ok(text) = std::fs::read_to_string("/proc/self/statm") else {
        return 0;
    };
    let pages: u64 = text.split_whitespace().nth(1).and_then(|value| value.parse().ok()).unwrap_or(0);
    pages * 4096 / (1024 * 1024)
}

/// CPU time of every thread of this process, by thread name, in nanoseconds (from `/proc/self/task`).
pub fn thread_cpu_ns() -> Vec<(String, u64)> {
    let mut result = Vec::new();
    let Ok(entries) = std::fs::read_dir("/proc/self/task") else {
        return result;
    };
    let ticks_per_second = 100u64;
    for entry in entries.flatten() {
        let path = entry.path();
        let name = std::fs::read_to_string(path.join("comm")).unwrap_or_default().trim().to_owned();
        let Ok(stat) = std::fs::read_to_string(path.join("stat")) else {
            continue;
        };
        // Fields after the closing paren of comm; utime and stime are fields 14 and 15 (1-based).
        let Some(close) = stat.rfind(')') else {
            continue;
        };
        let fields: Vec<&str> = stat[close + 2..].split_whitespace().collect();
        if fields.len() < 13 {
            continue;
        }
        let user: u64 = fields[11].parse().unwrap_or(0);
        let system: u64 = fields[12].parse().unwrap_or(0);
        result.push((name, (user + system) * 1_000_000_000 / ticks_per_second));
    }
    result
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quantiles_are_upper_bucket_edges() {
        let histogram = Histogram::new();
        for _ in 0..90 {
            histogram.record_micros(1000);
        }
        for _ in 0..10 {
            histogram.record_micros(100_000);
        }
        let counts = histogram.snapshot();
        let p50 = Histogram::quantile_ms(&counts, 0.5);
        let p99 = Histogram::quantile_ms(&counts, 0.99);
        assert!((1.0..1.3).contains(&p50), "p50 {p50}");
        assert!((100.0..130.0).contains(&p99), "p99 {p99}");
    }

    #[test]
    fn join_times_are_nearest_rank() {
        // Sorted copy, p99 = copy[min(n - 1, floor(n * 0.99))], max = the last.
        let samples: Vec<u64> = (1..=200).rev().collect();
        let times = JoinTimes::of(&samples);
        assert_eq!(times.samples, 200);
        assert_eq!(times.p50_ms, 101);
        assert_eq!(times.p99_ms, 199);
        assert_eq!(times.max_ms, 200);
        assert_eq!(times.avg_ms, 100);
        assert_eq!(JoinTimes::of(&[]), JoinTimes::default());
        let stats = Stats::new();
        stats.record_join(40);
        stats.record_join(10);
        assert_eq!(stats.join_times().max_ms, 40);
    }

    // A line for the first three failed connects, for every server disconnect, and for the encryption request (whose
    // kick gets no line of its own).
    #[test]
    fn connection_lines() {
        let stats = Stats::new();
        for index in 0..5 {
            stats.record_failed_connect(&format!("bot_{index}"), "CONNREFUSED");
        }
        stats.record_encryption_request("bot_7");
        stats.record_disconnected("bot_7", "login", "Failed to verify username!");
        stats.record_disconnected("bot_8", "config", "You are banned\n\u{1}from this server");
        let notes = std::mem::take(&mut *stats.notes.lock());
        let lines: Vec<String> = notes.iter().map(ConnectionNote::line).collect();
        assert_eq!(lines.len(), 5, "{lines:?}");
        assert_eq!(
            &lines[..3],
            [
                "bot_0: connect failed: CONNREFUSED",
                "bot_1: connect failed: CONNREFUSED",
                "bot_2: connect failed: CONNREFUSED"
            ]
        );
        assert!(lines[3].starts_with("bot_7: the server asked for encryption"), "{}", lines[3]);
        assert_eq!(lines[4], "bot_8: disconnected in config: You are bannedfrom this server");
        assert_eq!(stats.failed_connect.load(Ordering::Relaxed), 5);
        assert_eq!(errno_name(&std::io::Error::from_raw_os_error(111)), "CONNREFUSED");
        assert_eq!(errno_name(&std::io::Error::from_raw_os_error(110)), "TIMEDOUT");
    }

    // Failed connects and bad streams are limited per worker: each worker prints its own first three.
    #[test]
    fn connection_line_limits_are_per_worker() {
        let stats = Stats::new();
        stats.set_workers((0..8).map(|index| (format!("bot_{index}"), index % 2)));
        for round in 0..3 {
            for index in 0..8 {
                stats.record_failed_connect(&format!("bot_{index}"), "CONNREFUSED");
                if round == 0 {
                    stats.record_bad_stream(&format!("bot_{index}"), "play");
                }
            }
        }
        let notes = std::mem::take(&mut *stats.notes.lock());
        let bots: Vec<&str> = notes.iter().map(ConnectionNote::bot).collect();
        assert_eq!(bots, ["bot_0", "bot_1", "bot_2", "bot_3", "bot_4", "bot_5"]);
        assert_eq!(stats.failed_connect.load(Ordering::Relaxed), 24);
        let bad: Vec<String> = stats.bad_streams.lock().iter().map(|(bot, _)| bot.clone()).collect();
        assert_eq!(bad, ["bot_0", "bot_1", "bot_2", "bot_3", "bot_4", "bot_5"]);
        assert_eq!(stats.bad_stream.load(Ordering::Relaxed), 8);
    }

    // Kick reasons as azalea renders vanilla's translations, Paper's and Spigot's own words, and the raw keys.
    #[test]
    fn kicks_are_split_by_reason() {
        for timeout in ["Timed out", "Took too long to log in", "disconnect.timeout", "Read timed out", "ReadTimeout"] {
            assert_eq!(KickReason::of(timeout), KickReason::Timeout, "{timeout}");
        }
        for refused in [
            "The server is full!",
            "multiplayer.disconnect.server_full",
            "Connection throttled! Please wait before reconnecting.",
            "You are logging in too fast, try again later.",
        ] {
            assert_eq!(KickReason::of(refused), KickReason::Refused, "{refused}");
        }
        for other in ["You logged in from another location", "Kicked for spamming", "Flying is not enabled", ""] {
            assert_eq!(KickReason::of(other), KickReason::Other, "{other}");
        }
        let stats = Stats::new();
        stats.record_disconnected("bot_0", "play", "Timed out");
        stats.record_disconnected("bot_1", "login", "The server is full!");
        stats.record_disconnected("bot_2", "play", "Kicked for spamming");
        stats.record_encryption_request("bot_3");
        stats.record_disconnected("bot_3", "login", "Failed to verify username!");
        let count = |name| stats.get(name);
        assert_eq!((count("kicks_timeout"), count("kicks_refused"), count("kicks_other")), (1, 1, 2));
    }

    // An interval's numbers are what happened in it, not since the start.
    #[test]
    fn intervals_hold_only_their_own_samples() {
        let stats = Stats::new();
        for _ in 0..100 {
            stats.rtt.record_micros(100_000);
        }
        stats.login_times.record(9000);
        stats.kicks.fetch_add(3, Ordering::Relaxed);
        stats.game_ticks.fetch_add(100, Ordering::Relaxed);
        stats.game_wall_ns.fetch_add(10_000_000_000, Ordering::Relaxed);
        let before = Reading::take(&stats);
        let quiet = Interval::between(&stats, &before, &Reading::take(&stats));
        assert_eq!((quiet.rtt_p99_ms, quiet.tps, quiet.login.samples, quiet.delta("kicks")), (None, None, 0, 0));
        assert!(!quiet.client_behind());

        for _ in 0..10 {
            stats.rtt.record_micros(2000);
        }
        stats.login_times.record(40);
        stats.login_times.record(60);
        stats.kicks.fetch_add(1, Ordering::Relaxed);
        stats.game_ticks.fetch_add(10, Ordering::Relaxed);
        stats.game_wall_ns.fetch_add(1_000_000_000, Ordering::Relaxed);
        let interval = Interval::between(&stats, &before, &Reading::take(&stats));
        let rtt = interval.rtt_p99_ms.unwrap();
        assert!((2.0..2.6).contains(&rtt), "only the interval's pongs, not the 100 ms ones before: {rtt}");
        assert_eq!((interval.login.samples, interval.login.max_ms), (2, 60), "only the interval's logins");
        assert_eq!(interval.delta("kicks"), 1);
        assert_eq!(interval.tps, Some(10.0));

        // The client fell behind: a tick given up, or a tick over its 50 ms.
        stats.ticks_given_up.fetch_add(4, Ordering::Relaxed);
        assert!(Interval::between(&stats, &before, &Reading::take(&stats)).client_behind());
        let before = Reading::take(&stats);
        stats.tick_time.record_micros(80_000);
        let slow = Interval::between(&stats, &before, &Reading::take(&stats));
        assert!(slow.client_behind() && slow.delta("ticks_given_up") == 0, "{slow:?}");

        // The metrics' window: the first read is since the start.
        let recent = stats.recent();
        assert_eq!(recent.delta("kicks"), 4);
        assert_eq!(recent.login.samples, 3);
    }

    #[test]
    fn only_the_first_bad_streams_get_a_line() {
        let stats = Stats::new();
        for index in 0..5 {
            stats.record_bad_stream(&format!("bot_{index}"), "play");
        }
        assert_eq!(stats.bad_stream.load(Ordering::Relaxed), 5);
        assert_eq!(stats.bad_streams.lock().len(), 3);
    }
}
