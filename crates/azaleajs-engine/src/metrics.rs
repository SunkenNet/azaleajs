//! The run's metrics as one reading of the engine's [`Stats`]: what the Prometheus exporter serves (`--prometheus-port`)
//! and the MCP's `metrics_snapshot` tool returns.
//!
//! | metric                 | from                                                                              |
//! |------------------------|-----------------------------------------------------------------------------------|
//! | in_play                | `online`: bots in the world now                                                   |
//! | connect_attempts       | `connect_attempts`: every bot the engine set out to connect (rejoins included)    |
//! | logins                 | `logins`: the server's login success                                              |
//! | spawns                 | `sessions`: a connection's first spawn                                            |
//! | disconnects            | `disconnects`: every disconnect, a quit's included                                |
//! | reconnects             | `rejoins`                                                                         |
//! | kicks                  | `kicks`: a disconnect with the server's reason                                    |
//! | errors                 | `errors`: connections that failed, streams a bot could not read, `error` problems |
//! | position_packets       | `position_packets`: MovePlayer{Pos,PosRot,Rot,StatusOnly} sent (measure.rs)       |
//! | pathfinder_*           | every route search azalea finished; a failure is one that found no way at all    |
//! | planner_*              | every GOAP plan search; a failure found no plan                                  |
//! | place_attempts         | `place_attempts`: placing a block, before the server answers                     |
//! | break_attempts         | `break_attempts`: starting to dig a block                                         |
//! | login latency          | connecting to the login success                                                   |
//!
//! The latencies come from rings of the newest 1024 samples in whole milliseconds, sorted: p99 is the sample at
//! `min(n - 1, floor(n * 0.99))`, the average is the integer mean.

use std::fmt::Write;
use std::sync::atomic::Ordering;

use crate::stats::{JoinTimes, RING, Stats};

/// One reading of every metric.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Metrics {
    pub in_play: u64,
    pub connect_attempts: u64,
    pub logins_completed: u64,
    pub spawns: u64,
    pub disconnects: u64,
    pub reconnects: u64,
    pub kicks: u64,
    pub errors: u64,
    pub position_packets_sent: u64,
    pub pathfinder_invocations: u64,
    pub pathfinder_failures: u64,
    pub planner_invocations: u64,
    pub planner_failures: u64,
    pub place_attempts: u64,
    pub break_attempts: u64,
    pub login: JoinTimes,
    pub path: JoinTimes,
    pub plan: JoinTimes,
}

impl Metrics {
    pub fn of(stats: &Stats) -> Metrics {
        let load = |counter: &std::sync::atomic::AtomicU64| counter.load(Ordering::Relaxed);
        let searches = load(&stats.paths_found) + load(&stats.paths_partial) + load(&stats.paths_none);
        Metrics {
            in_play: load(&stats.online),
            connect_attempts: load(&stats.connect_attempts),
            logins_completed: load(&stats.logins),
            spawns: load(&stats.sessions),
            disconnects: load(&stats.disconnects),
            reconnects: load(&stats.rejoins),
            kicks: load(&stats.kicks),
            errors: load(&stats.errors),
            position_packets_sent: load(&stats.position_packets),
            pathfinder_invocations: searches,
            pathfinder_failures: load(&stats.paths_none),
            planner_invocations: load(&stats.planner_invocations),
            planner_failures: load(&stats.planner_failures),
            place_attempts: load(&stats.place_attempts),
            break_attempts: load(&stats.break_attempts),
            login: stats.login_times.recent(RING),
            path: stats.path_times.recent(RING),
            plan: stats.plan_times.recent(RING),
        }
    }

    /// The exporter's `/metrics` text (exposition format 0.0.4).
    pub fn prometheus(&self) -> String {
        let mut text = String::with_capacity(2048);
        let mut metric = |name: &str, kind: &str, help: &str, value: u64| {
            let _ = write!(text, "# HELP {name} {help}\n# TYPE {name} {kind}\n{name} {value}\n");
        };
        metric("azaleajs_in_play", "gauge", "Bots currently in play state", self.in_play);
        metric("azaleajs_connect_attempts_total", "counter", "Cumulative connect attempts", self.connect_attempts);
        metric("azaleajs_logins_total", "counter", "Cumulative login completions", self.logins_completed);
        metric("azaleajs_spawns_total", "counter", "Cumulative spawns received", self.spawns);
        metric("azaleajs_disconnects_total", "counter", "Cumulative disconnects", self.disconnects);
        metric("azaleajs_reconnects_total", "counter", "Cumulative reconnect attempts", self.reconnects);
        metric("azaleajs_kicks_total", "counter", "Cumulative kicks (server-initiated disconnects)", self.kicks);
        metric("azaleajs_errors_total", "counter", "Cumulative bot errors", self.errors);
        metric(
            "azaleajs_position_packets_total",
            "counter",
            "Cumulative position packets sent",
            self.position_packets_sent,
        );
        metric(
            "azaleajs_pathfinder_invocations_total",
            "counter",
            "Cumulative pathfinder calls",
            self.pathfinder_invocations,
        );
        metric(
            "azaleajs_pathfinder_failures_total",
            "counter",
            "Cumulative pathfinder failures",
            self.pathfinder_failures,
        );
        metric(
            "azaleajs_planner_invocations_total",
            "counter",
            "Cumulative GOAP planner calls",
            self.planner_invocations,
        );
        metric("azaleajs_planner_failures_total", "counter", "Cumulative GOAP planner failures", self.planner_failures);
        metric("azaleajs_place_attempts_total", "counter", "Cumulative block place attempts", self.place_attempts);
        metric("azaleajs_break_attempts_total", "counter", "Cumulative block break attempts", self.break_attempts);
        metric("azaleajs_login_latency_p99_ms", "gauge", "Login latency p99", self.login.p99_ms);
        metric("azaleajs_login_latency_avg_ms", "gauge", "Login latency avg", self.login.avg_ms);
        metric("azaleajs_login_latency_max_ms", "gauge", "Login latency max", self.login.max_ms);
        metric("azaleajs_pathfinder_latency_p99_ms", "gauge", "Pathfinder latency p99", self.path.p99_ms);
        metric("azaleajs_pathfinder_latency_avg_ms", "gauge", "Pathfinder latency avg", self.path.avg_ms);
        metric("azaleajs_planner_latency_p99_ms", "gauge", "Planner latency p99", self.plan.p99_ms);
        metric("azaleajs_planner_latency_avg_ms", "gauge", "Planner latency avg", self.plan.avg_ms);
        text
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample() -> Metrics {
        let stats = Stats::new();
        let set = |counter: &std::sync::atomic::AtomicU64, value: u64| counter.store(value, Ordering::Relaxed);
        set(&stats.online, 3);
        set(&stats.connect_attempts, 5);
        set(&stats.logins, 4);
        set(&stats.sessions, 4);
        set(&stats.disconnects, 1);
        set(&stats.rejoins, 2);
        set(&stats.kicks, 1);
        set(&stats.errors, 6);
        set(&stats.position_packets, 1234);
        set(&stats.paths_found, 7);
        set(&stats.paths_partial, 2);
        set(&stats.paths_none, 1);
        set(&stats.place_attempts, 8);
        set(&stats.break_attempts, 9);
        for millis in [100, 300, 200, 400] {
            stats.login_times.record(millis);
        }
        for millis in [10, 30] {
            stats.path_times.record(millis);
        }
        stats.record_plan(2, true);
        stats.record_plan(4, false);
        stats.record_plan(6, true);
        Metrics::of(&stats)
    }

    // The exposition text: names, help texts, types and order.
    #[test]
    fn the_exporter_text_is_prometheus_format() {
        let expected = "\
# HELP azaleajs_in_play Bots currently in play state
# TYPE azaleajs_in_play gauge
azaleajs_in_play 3
# HELP azaleajs_connect_attempts_total Cumulative connect attempts
# TYPE azaleajs_connect_attempts_total counter
azaleajs_connect_attempts_total 5
# HELP azaleajs_logins_total Cumulative login completions
# TYPE azaleajs_logins_total counter
azaleajs_logins_total 4
# HELP azaleajs_spawns_total Cumulative spawns received
# TYPE azaleajs_spawns_total counter
azaleajs_spawns_total 4
# HELP azaleajs_disconnects_total Cumulative disconnects
# TYPE azaleajs_disconnects_total counter
azaleajs_disconnects_total 1
# HELP azaleajs_reconnects_total Cumulative reconnect attempts
# TYPE azaleajs_reconnects_total counter
azaleajs_reconnects_total 2
# HELP azaleajs_kicks_total Cumulative kicks (server-initiated disconnects)
# TYPE azaleajs_kicks_total counter
azaleajs_kicks_total 1
# HELP azaleajs_errors_total Cumulative bot errors
# TYPE azaleajs_errors_total counter
azaleajs_errors_total 6
# HELP azaleajs_position_packets_total Cumulative position packets sent
# TYPE azaleajs_position_packets_total counter
azaleajs_position_packets_total 1234
# HELP azaleajs_pathfinder_invocations_total Cumulative pathfinder calls
# TYPE azaleajs_pathfinder_invocations_total counter
azaleajs_pathfinder_invocations_total 10
# HELP azaleajs_pathfinder_failures_total Cumulative pathfinder failures
# TYPE azaleajs_pathfinder_failures_total counter
azaleajs_pathfinder_failures_total 1
# HELP azaleajs_planner_invocations_total Cumulative GOAP planner calls
# TYPE azaleajs_planner_invocations_total counter
azaleajs_planner_invocations_total 3
# HELP azaleajs_planner_failures_total Cumulative GOAP planner failures
# TYPE azaleajs_planner_failures_total counter
azaleajs_planner_failures_total 1
# HELP azaleajs_place_attempts_total Cumulative block place attempts
# TYPE azaleajs_place_attempts_total counter
azaleajs_place_attempts_total 8
# HELP azaleajs_break_attempts_total Cumulative block break attempts
# TYPE azaleajs_break_attempts_total counter
azaleajs_break_attempts_total 9
# HELP azaleajs_login_latency_p99_ms Login latency p99
# TYPE azaleajs_login_latency_p99_ms gauge
azaleajs_login_latency_p99_ms 400
# HELP azaleajs_login_latency_avg_ms Login latency avg
# TYPE azaleajs_login_latency_avg_ms gauge
azaleajs_login_latency_avg_ms 250
# HELP azaleajs_login_latency_max_ms Login latency max
# TYPE azaleajs_login_latency_max_ms gauge
azaleajs_login_latency_max_ms 400
# HELP azaleajs_pathfinder_latency_p99_ms Pathfinder latency p99
# TYPE azaleajs_pathfinder_latency_p99_ms gauge
azaleajs_pathfinder_latency_p99_ms 30
# HELP azaleajs_pathfinder_latency_avg_ms Pathfinder latency avg
# TYPE azaleajs_pathfinder_latency_avg_ms gauge
azaleajs_pathfinder_latency_avg_ms 20
# HELP azaleajs_planner_latency_p99_ms Planner latency p99
# TYPE azaleajs_planner_latency_p99_ms gauge
azaleajs_planner_latency_p99_ms 6
# HELP azaleajs_planner_latency_avg_ms Planner latency avg
# TYPE azaleajs_planner_latency_avg_ms gauge
azaleajs_planner_latency_avg_ms 4
";
        assert_eq!(sample().prometheus(), expected);
    }

    // The rings keep the newest 1024 samples.
    #[test]
    fn latencies_are_the_newest_1024() {
        let stats = Stats::new();
        for _ in 0..RING {
            stats.login_times.record(1000);
        }
        for _ in 0..RING {
            stats.login_times.record(10);
        }
        let metrics = Metrics::of(&stats);
        assert_eq!((metrics.login.p99_ms, metrics.login.avg_ms, metrics.login.max_ms), (10, 10, 10));
    }
}
