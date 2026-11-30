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
        }

        impl Stats {
            pub fn new() -> Stats {
                Stats {
                    started: Instant::now(),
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
                    "{bot}: the server asked for encryption: it is in online mode (use --handshake-secret with a verifier, or online-mode=false)"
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
}

impl Samples {
    pub fn new(kept: usize) -> Samples {
        Samples { kept: kept.max(1), values: Default::default() }
    }

    pub fn record(&self, millis: u64) {
        let mut values = self.values.lock();
        if values.len() == self.kept {
            values.pop_front();
        }
        values.push_back(millis);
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

    /// The server closed a bot's connection with a reason (every one gets a line); not for a bot whose encryption
    /// request already got a line.
    pub fn record_disconnected(&self, bot: &str, state: &'static str, reason: &str) {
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
