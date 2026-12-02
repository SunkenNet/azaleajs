//! The run's curve: one sample of how the server and the client held up every interval (`--curve-every`, 5 s), for
//! the report (`curve`) and the CSV written beside it. Every number of a sample is for its own interval (from the
//! reading before), except the gauges `online` and `rss_mb`.
//!
//! `client_behind` marks a sample where the client itself fell behind (its engines gave up game ticks, or a client
//! tick took over its 50 ms at p99): there a slow server may be a slow client, so read the server's numbers with care.
//!
//! In a sprinted run the intervals and `t` are virtual time (the run's clock, [`RunClock`]), `wall_s` is the wall time
//! at the end of each, `tps` is the tick rate achieved, and `client_behind` is never set (the server waits for the
//! client).

use std::time::Duration;

use azaleajs_engine::stats::{self, Interval, Reading, Stats};
use serde::Serialize;

use crate::clock::RunClock;
use crate::ramp::Schedule;

/// How often a sample is taken when nothing says.
pub const DEFAULT_EVERY: Duration = Duration::from_secs(5);

/// One interval of the curve.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Sample {
    /// Seconds from the run's first join to the end of the interval.
    pub t: f64,
    /// The ramp's step under way (from 1; 1 without a ramp).
    pub step: usize,
    /// The bots the schedule has brought the crowd to by now.
    pub target: usize,
    /// The bots the run has started joining so far (behind `target` while the join gap or the server holds them up).
    pub started: usize,
    /// Bots in the world at the end of the interval.
    pub online: u64,
    pub tps: Option<f64>,
    pub rtt_p50_ms: Option<f64>,
    pub rtt_p99_ms: Option<f64>,
    pub ack_p50_ms: Option<f64>,
    pub ack_p99_ms: Option<f64>,
    /// Logins that finished in the interval, and their p99.
    pub logins: usize,
    pub login_p99_ms: Option<u64>,
    pub kicks_timeout: u64,
    /// The server refused the login: full, throttled.
    pub kicks_refused: u64,
    pub kicks_other: u64,
    /// Connections that failed before the server said anything (refused, reset).
    pub failed_connects: u64,
    /// Every disconnect, kicks included.
    pub disconnects: u64,
    pub deaths: u64,
    pub client_tick_p99_ms: Option<f64>,
    pub ticks_given_up: u64,
    pub client_behind: bool,
    /// This process's CPU over the interval, in percent of one core.
    pub cpu_percent: f64,
    pub rss_mb: u64,
    /// A sprinted run: the wall seconds from the first join to the end of the interval (`t` is virtual). Not in a
    /// real-time run's curve (nor its CSV).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub wall_s: Option<f64>,
}

/// The CSV's columns, in order (the fields of [`Sample`]).
pub const COLUMNS: [&str; 23] = [
    "t",
    "step",
    "target",
    "started",
    "online",
    "tps",
    "rtt_p50_ms",
    "rtt_p99_ms",
    "ack_p50_ms",
    "ack_p99_ms",
    "logins",
    "login_p99_ms",
    "kicks_timeout",
    "kicks_refused",
    "kicks_other",
    "failed_connects",
    "disconnects",
    "deaths",
    "client_tick_p99_ms",
    "ticks_given_up",
    "client_behind",
    "cpu_percent",
    "rss_mb",
];

fn round(value: f64) -> f64 {
    (value * 100.0).round() / 100.0
}

impl Sample {
    /// A sample from an interval: `elapsed` from the first join, the bots started so far, the gauges now.
    pub fn of(
        schedule: &Schedule,
        elapsed: Duration,
        started: usize,
        online: u64,
        rss_mb: u64,
        interval: &Interval,
    ) -> Sample {
        let (step, target) = schedule.step_at(elapsed);
        Sample {
            t: (elapsed.as_secs_f64() * 10.0).round() / 10.0,
            step,
            target,
            started,
            online,
            tps: interval.tps.map(round),
            rtt_p50_ms: interval.rtt_p50_ms.map(round),
            rtt_p99_ms: interval.rtt_p99_ms.map(round),
            ack_p50_ms: interval.ack_p50_ms.map(round),
            ack_p99_ms: interval.ack_p99_ms.map(round),
            logins: interval.login.samples,
            login_p99_ms: (interval.login.samples > 0).then_some(interval.login.p99_ms),
            kicks_timeout: interval.delta("kicks_timeout"),
            kicks_refused: interval.delta("kicks_refused"),
            kicks_other: interval.delta("kicks_other"),
            failed_connects: interval.delta("failed_connect"),
            disconnects: interval.delta("disconnects"),
            deaths: interval.delta("deaths"),
            client_tick_p99_ms: interval.tick_p99_ms.map(round),
            ticks_given_up: interval.delta("ticks_given_up"),
            client_behind: interval.client_behind(),
            cpu_percent: interval.cpu_percent.round(),
            rss_mb,
            wall_s: None,
        }
    }

    /// The CSV row: a number as is, nothing measured as an empty cell, the flag as 0 or 1.
    fn row(&self) -> String {
        fn cell<T: ToString>(value: Option<T>) -> String {
            value.map(|value| value.to_string()).unwrap_or_default()
        }
        [
            self.t.to_string(),
            self.step.to_string(),
            self.target.to_string(),
            self.started.to_string(),
            self.online.to_string(),
            cell(self.tps),
            cell(self.rtt_p50_ms),
            cell(self.rtt_p99_ms),
            cell(self.ack_p50_ms),
            cell(self.ack_p99_ms),
            self.logins.to_string(),
            cell(self.login_p99_ms),
            self.kicks_timeout.to_string(),
            self.kicks_refused.to_string(),
            self.kicks_other.to_string(),
            self.failed_connects.to_string(),
            self.disconnects.to_string(),
            self.deaths.to_string(),
            cell(self.client_tick_p99_ms),
            self.ticks_given_up.to_string(),
            u8::from(self.client_behind).to_string(),
            self.cpu_percent.to_string(),
            self.rss_mb.to_string(),
        ]
        .join(",")
    }
}

/// The curve as CSV: the header, then a row per sample; a sprinted run's has `wall_s` last.
pub fn csv(samples: &[Sample]) -> String {
    let sprinted = samples.iter().any(|sample| sample.wall_s.is_some());
    let mut out = COLUMNS.join(",");
    if sprinted {
        out.push_str(",wall_s");
    }
    out.push('\n');
    for sample in samples {
        out.push_str(&sample.row());
        if sprinted {
            out.push(',');
            out.push_str(&sample.wall_s.map(|wall| wall.to_string()).unwrap_or_default());
        }
        out.push('\n');
    }
    out
}

/// Takes the samples as a run goes: [`Curve::due`] says when, [`Curve::sample`] takes one.
pub struct Curve {
    every: Duration,
    /// The run's clock, from its first join.
    clock: RunClock,
    last: Reading,
    /// When the last sample was taken and the next is due, on the run's clock.
    last_at: Duration,
    next: Duration,
    pub samples: Vec<Sample>,
}

impl Curve {
    /// A curve on the run's clock (from its first join), a sample every `every` (zero: none).
    pub fn new(stats: &Stats, every: Duration, clock: RunClock) -> Curve {
        Curve { every, clock, last: Reading::take(stats), last_at: Duration::ZERO, next: every, samples: Vec::new() }
    }

    pub fn due(&self) -> bool {
        !self.every.is_zero() && self.clock.elapsed() >= self.next
    }

    /// Takes the sample of the interval since the last one.
    pub fn sample(&mut self, stats: &Stats, schedule: &Schedule, started: usize) {
        let now = Reading::take(stats);
        let interval = Interval::between(stats, &self.last, &now);
        let elapsed = self.clock.elapsed();
        let online = now.get("online");
        let mut sample = Sample::of(schedule, elapsed, started, online, stats::rss_mb(), &interval);
        if self.clock.is_virtual() {
            sample.wall_s = Some((self.clock.wall_elapsed().as_secs_f64() * 10.0).round() / 10.0);
        }
        self.samples.push(sample);
        self.last = now;
        self.last_at = elapsed;
        while self.next <= elapsed {
            self.next += self.every;
        }
    }

    /// The last, shorter interval when the run ends (at least a second of it).
    pub fn finish(&mut self, stats: &Stats, schedule: &Schedule, started: usize) {
        if !self.every.is_zero() && self.clock.elapsed().saturating_sub(self.last_at) >= Duration::from_secs(1) {
            self.sample(stats, schedule, started);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ramp::Ramp;
    use std::sync::atomic::Ordering;

    fn schedule() -> Schedule {
        Schedule {
            count: 30,
            ramp: Some(Ramp { bots: 10, every: Duration::from_secs(20) }),
            duration: None,
            hold: Duration::from_secs(20),
        }
    }

    // Each sample holds its own interval: kicks, logins and rtt of the second interval are not the first's.
    #[test]
    fn samples_are_per_interval() {
        let stats = Stats::new();
        let mut curve = Curve::new(&stats, Duration::from_secs(5), RunClock::wall());
        stats.online.store(10, Ordering::Relaxed);
        stats.record_disconnected("bot_0", "play", "Timed out");
        stats.login_times.record(900);
        for _ in 0..20 {
            stats.rtt.record_micros(50_000);
        }
        curve.sample(&stats, &schedule(), 10);
        stats.online.store(20, Ordering::Relaxed);
        stats.record_disconnected("bot_1", "login", "The server is full!");
        stats.login_times.record(30);
        stats.rtt.record_micros(1000);
        curve.sample(&stats, &schedule(), 20);
        let [first, second] = &curve.samples[..] else { panic!("{:?}", curve.samples) };
        assert_eq!((first.online, first.kicks_timeout, first.kicks_refused, first.logins), (10, 1, 0, 1));
        assert_eq!(first.login_p99_ms, Some(900));
        assert_eq!((second.online, second.kicks_timeout, second.kicks_refused, second.logins), (20, 0, 1, 1));
        assert_eq!(second.login_p99_ms, Some(30));
        assert!(first.rtt_p99_ms.unwrap() > 50.0 && second.rtt_p99_ms.unwrap() < 2.0, "{first:?} {second:?}");
        assert_eq!((first.ack_p99_ms, first.tps), (None, None), "nothing measured");
        assert_eq!((first.step, first.target, first.started), (1, 10, 10));
        assert!(!first.client_behind);
    }

    #[test]
    fn the_csv_has_a_column_per_field() {
        let sample = Sample {
            t: 25.0,
            step: 2,
            target: 20,
            started: 18,
            online: 17,
            tps: Some(19.95),
            rtt_p50_ms: Some(1.25),
            rtt_p99_ms: Some(3.5),
            logins: 8,
            login_p99_ms: Some(410),
            kicks_timeout: 1,
            client_behind: true,
            cpu_percent: 230.0,
            rss_mb: 512,
            ..Default::default()
        };
        let text = csv(std::slice::from_ref(&sample));
        let lines: Vec<&str> = text.lines().collect();
        assert_eq!(lines[0], COLUMNS.join(","));
        assert_eq!(lines[1], "25,2,20,18,17,19.95,1.25,3.5,,,8,410,1,0,0,0,0,0,,0,1,230,512");
        assert_eq!(lines[1].split(',').count(), COLUMNS.len());
        // The JSON sample has the CSV's names.
        let json = serde_json::to_value(&sample).unwrap();
        let keys: Vec<&String> = json.as_object().unwrap().keys().collect();
        assert_eq!(keys.len(), COLUMNS.len());
        for column in COLUMNS {
            assert!(json.get(column).is_some(), "{column}");
        }
        assert!(json["ack_p50_ms"].is_null());
        assert_eq!(csv(&[]), COLUMNS.join(",") + "\n");
    }

    // A sprinted run's curve: `t` virtual, the wall time beside it as the last column and in the JSON.
    #[test]
    fn a_sprinted_curve_has_the_wall_time() {
        let sample = Sample { t: 60.0, wall_s: Some(9.5), ..Default::default() };
        let text = csv(std::slice::from_ref(&sample));
        let lines: Vec<&str> = text.lines().collect();
        assert_eq!(lines[0], COLUMNS.join(",") + ",wall_s");
        assert!(lines[1].starts_with("60,") && lines[1].ends_with(",9.5"), "{}", lines[1]);
        assert_eq!(serde_json::to_value(&sample).unwrap()["wall_s"], 9.5);
    }
}
