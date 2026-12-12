//! A run: plan on runtime 0, pace the joins over every runtime, watch the clock, stop, collect and report.
//!
//! What the run prints goes to `on_line`: the start line, a progress line every `progress_every`, and a line for each
//! of the first failed connects, disconnects and bad streams. The summary table and the JSON report are
//! [`crate::report`]'s; the report also carries the run's totals (`totals`).

use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use anyhow::{Context, Result, anyhow};
use azaleajs_engine::metrics::Metrics;
use azaleajs_engine::stats::{self, Histogram, Stats};
use serde_json::{Value, json};

use crate::clock::RunClock;
use crate::curve::{Curve, Sample};
use crate::host::Host;
use crate::ramp::{Ramp, Schedule};

/// What to run.
#[derive(Clone, Debug)]
pub struct RunSpec {
    /// A scenario name, an ad hoc `archetype[:count],...` list, or a script / scenario / archetype file.
    pub spec: Option<String>,
    /// A weighted mix `archetype:weight,...` (with `count` bots).
    pub mix: Option<String>,
    pub count: Option<usize>,
    /// How long the bots play once the last one started joining (else the scenario's, else 60 s). With a ramp: the
    /// longest the whole run may take from the first join (else the scenario's, else no limit).
    pub duration: Option<Duration>,
    /// Join in steps: `bots` more every `every` (else the scenario's `ramp`, else all at once).
    pub ramp: Option<Ramp>,
    /// With a ramp: how long the full crowd plays once the last bot started joining (else the scenario's, else one
    /// step).
    pub hold: Option<Duration>,
    /// A curve sample every `curve_every` (zero: no curve).
    pub curve_every: Duration,
    /// A cap on `duration` whatever the plan says (the MCP's hour): on the play after the last join started, or with
    /// a ramp on the whole run.
    pub limit: Option<Duration>,
    /// Logins a second (else the scenario's join gap, else 10).
    pub join_rate: Option<f64>,
    /// The bots are `<prefix><index>` (else the scenario's prefix, else `bot_`).
    pub name_prefix: Option<String>,
    /// Print the progress line every `progress_every`.
    pub progress: bool,
    pub progress_every: Duration,
    /// At most this many logins under way at once (see [`LoginPacing`]).
    pub max_logins: Option<usize>,
    /// Sprint (`--sprint`, azaleajs_engine::sprint): on or off, else the scenario's (`sprint: true`). The run's
    /// schedule and every script's clock are then virtual; `limit` stays on the wall clock.
    pub sprint: Option<bool>,
}

impl Default for RunSpec {
    fn default() -> Self {
        RunSpec {
            spec: None,
            mix: None,
            count: None,
            duration: None,
            ramp: None,
            hold: None,
            curve_every: crate::curve::DEFAULT_EVERY,
            limit: None,
            join_rate: None,
            name_prefix: None,
            progress: true,
            progress_every: Duration::from_secs(5),
            max_logins: None,
            sprint: None,
        }
    }
}

/// The login pacer of `--max-logins`: a login starts only while fewer than `max_in_flight` are under way (connecting
/// until spawned), and the join gap stretches while the server is slow to let bots in (3x once the logins' p99 passes
/// 4 s, 8x past 8 s).
#[derive(Clone, Debug)]
pub struct LoginPacing {
    pub max_in_flight: usize,
}

impl LoginPacing {
    /// The gap wanted between two logins, given the usual gap and the logins' p99 so far.
    pub fn interval(&self, gap: Duration, join_p99_ms: u64) -> Duration {
        if join_p99_ms >= 8000 {
            gap * 8
        } else if join_p99_ms >= 4000 {
            gap * 3
        } else {
            gap
        }
    }

    /// Whether the next login may start.
    pub fn may_start(&self, in_flight: usize, since_last: Option<Duration>, gap: Duration, join_p99_ms: u64) -> bool {
        in_flight < self.max_in_flight && since_last.is_none_or(|since| since >= self.interval(gap, join_p99_ms))
    }
}

/// How many of the newest login times the pacer reads.
const PACER_SAMPLES: usize = 1024;

pub struct RunOutcome {
    pub plan: Value,
    pub passed: bool,
    pub report: Value,
    pub summary: String,
    /// The curve (also the report's `curve`), for the CSV.
    pub curve: Vec<Sample>,
}

const CALL_TIMEOUT: Duration = Duration::from_secs(120);

/// Imports `azaleajs:run` on every runtime (idempotent).
pub fn prepare(host: &Host) -> Result<()> {
    for index in 0..host.runtimes.len() {
        host.call(index, "__azaleajs_import", json!({ "specifier": "azaleajs:run" }), CALL_TIMEOUT)
            .with_context(|| format!("runtime {index} could not load azaleajs:run"))?;
    }
    Ok(())
}

/// Plans a run without starting it.
pub fn plan(host: &Host, spec: &RunSpec) -> Result<Value> {
    prepare(host)?;
    let argument = json!({
        "spec": spec.spec,
        "mix": spec.mix,
        "count": spec.count,
        "duration": spec.duration.map(|duration| duration.as_millis() as u64),
        "ramp": spec.ramp.map(|ramp| json!({ "bots": ramp.bots, "every": ramp.every.as_millis() as u64 })),
        "hold": spec.hold.map(|hold| hold.as_millis() as u64),
        "joinEvery": spec.join_rate.map(|rate| 1000.0 / rate),
        "namePrefix": spec.name_prefix,
        "sprint": spec.sprint,
    });
    host.call(0, "__azaleajs_plan", argument, CALL_TIMEOUT)
}

/// Snapshot of the counters for an interval line.
#[derive(Clone)]
pub struct Snapshot {
    at: Instant,
    values: Vec<(&'static str, u64)>,
    rtt: Vec<u64>,
    ack: Vec<u64>,
}

impl Snapshot {
    pub fn take(stats: &Stats) -> Snapshot {
        Snapshot { at: Instant::now(), values: stats.values(), rtt: stats.rtt.snapshot(), ack: stats.ack.snapshot() }
    }

    fn get(&self, name: &str) -> u64 {
        self.values.iter().find(|(key, _)| *key == name).map(|(_, value)| *value).unwrap_or(0)
    }
}

fn minus(now: &[u64], before: &[u64]) -> Vec<u64> {
    now.iter().zip(before.iter()).map(|(a, b)| a.saturating_sub(*b)).collect()
}

/// The busiest azaleajs thread's CPU since the start, in percent of one core.
fn cpu_max_percent(stats: &Stats) -> f64 {
    let elapsed = stats.started.elapsed().as_nanos() as f64;
    if elapsed <= 0.0 {
        return 0.0;
    }
    let mut busiest = 0u64;
    for (name, nanos) in stats::thread_cpu_ns() {
        if name.starts_with("azaleajs") && nanos > busiest {
            busiest = nanos;
        }
    }
    busiest as f64 * 100.0 / elapsed
}

/// The server's tick rate between two snapshots, from the game time it sends.
fn tps_between(before: &Snapshot, now: &Snapshot) -> f64 {
    let ticks = now.get("game_ticks").saturating_sub(before.get("game_ticks")) as f64;
    let wall = now.get("game_wall_ns").saturating_sub(before.get("game_wall_ns")) as f64;
    if wall > 0.0 { ticks * 1e9 / wall } else { 0.0 }
}

/// The progress line: since the start, who is online, then rates over the last interval.
pub fn progress_line(stats: &Stats, before: &Snapshot, now: &Snapshot) -> String {
    let dt = now.at.duration_since(before.at).as_secs_f64().max(0.001);
    let delta = |name: &str| now.get(name).saturating_sub(before.get(name)) as f64;
    let rtt = minus(&now.rtt, &before.rtt);
    let reached = delta("goals_reached");
    let failed = delta("goals_failed");
    let login = stats.login_times.recent(PACER_SAMPLES);
    format!(
        "t={:.0}s online={} joined={} lost={} kicks={} errors={} tps={:.1} rtt={:.1}/{:.1}ms login_p99={}ms moves={:.0}/s digs={:.1}/s places={:.1}/s attacks={:.1}/s chat={:.1}/s paths={:.1}/s goals={}/{} plan={:.1}ms/s chunks={} rx={:.1}MB/s deaths={} cpu_max={:.0}% rss={}MB",
        stats.started.elapsed().as_secs_f64(),
        now.get("online"),
        now.get("in_play"),
        now.get("lost") + now.get("failed_connect"),
        now.get("kicks"),
        now.get("errors"),
        tps_between(before, now),
        Histogram::quantile_ms(&rtt, 0.5),
        Histogram::quantile_ms(&rtt, 0.99),
        login.p99_ms,
        delta("moves") / dt,
        delta("digs") / dt,
        delta("places") / dt,
        delta("attacks") / dt,
        (delta("chats") + delta("commands")) / dt,
        (delta("paths_found") + delta("paths_partial") + delta("paths_none")) / dt,
        reached as u64,
        (reached + failed) as u64,
        delta("plan_ns") / 1e6 / dt,
        now.get("chunks"),
        delta("rx_bytes") / 1e6 / dt,
        now.get("deaths"),
        cpu_max_percent(stats),
        stats::rss_mb(),
    )
}

/// The run's totals for the report: every counter, the server's tick rate, rtt and ack quantiles, the login, path and
/// plan latencies, and the process's peak CPU and memory.
pub fn totals(stats: &Stats) -> Value {
    let snapshot = Snapshot::take(stats);
    let mut counters = serde_json::Map::new();
    for (name, value) in &snapshot.values {
        counters.insert((*name).to_owned(), json!(value));
    }
    let game_wall = snapshot.get("game_wall_ns") as f64;
    let tps = if game_wall > 0.0 { snapshot.get("game_ticks") as f64 * 1e9 / game_wall } else { 0.0 };
    let metrics = Metrics::of(stats);
    let latency = |times: &stats::JoinTimes| json!({ "p50": times.p50_ms, "p99": times.p99_ms, "avg": times.avg_ms, "max": times.max_ms });
    let round = |value: f64| (value * 100.0).round() / 100.0;
    json!({
        "counters": counters,
        "serverTps": round(tps),
        "rttMillis": { "p50": round(Histogram::quantile_ms(&snapshot.rtt, 0.5)), "p99": round(Histogram::quantile_ms(&snapshot.rtt, 0.99)) },
        "ackMillis": { "p50": round(Histogram::quantile_ms(&snapshot.ack, 0.5)), "p99": round(Histogram::quantile_ms(&snapshot.ack, 0.99)) },
        "loginMillis": latency(&metrics.login),
        "pathMillis": latency(&metrics.path),
        "planMillis": latency(&metrics.plan),
        "cpuMaxPercent": cpu_max_percent(stats).round(),
        "rssMb": stats::rss_mb(),
    })
}

/// A bot's runtime: bot `index` on runtime `index % runtimes`.
pub fn worker_of(index: usize, workers: usize) -> usize {
    index % workers.max(1)
}

/// Puts the command line's connection back when a run ends (a scenario's server is for that run only).
struct RestoreConnection<'a> {
    shared: &'a crate::host::Shared,
    connection: crate::host::Connection,
}

impl Drop for RestoreConnection<'_> {
    fn drop(&mut self) {
        *self.shared.connection.write() = self.connection.clone();
    }
}

/// The start line: `<name>: <n> bots to <address> for <duration>, <threads> threads`; with a ramp
/// `<name>: <n> bots to <address>, <b> more every <every> (<k> steps), then <hold> at the top[, at most <limit> in
/// all], <threads> threads`.
pub fn start_line(name: &str, schedule: &Schedule, connection: &crate::host::Connection, threads: usize) -> String {
    let seconds = |duration: Duration| (duration.as_millis() as f64 / 1000.0).round() as u64;
    let count = schedule.count;
    let bots = if count == 1 { "bot" } else { "bots" };
    let address = &connection.address;
    match schedule.ramp {
        None => {
            let duration = seconds(schedule.duration.unwrap_or(crate::ramp::DEFAULT_DURATION));
            format!("{name}: {count} {bots} to {address} for {duration}s, {threads} threads")
        }
        Some(ramp) => {
            let limit =
                schedule.duration.map(|limit| format!(", at most {}s in all", seconds(limit))).unwrap_or_default();
            format!(
                "{name}: {count} {bots} to {address}, {} more every {}s ({} steps), then {}s at the top{limit}, {threads} threads",
                ramp.bots,
                seconds(ramp.every),
                schedule.steps(),
                seconds(schedule.hold),
            )
        }
    }
}

/// The plan's schedule: its crowd, ramp, duration (a limit with a ramp, `null` for none) and hold; `limit` caps the
/// duration (see [`RunSpec::limit`]).
fn schedule_of(plan: &Value, count: usize, limit: Option<Duration>) -> Schedule {
    let millis = |value: &Value| value.as_f64().map(|millis| Duration::from_millis(millis.max(0.0) as u64));
    let ramp = plan["ramp"].as_object().and_then(|ramp| {
        let bots = ramp.get("bots")?.as_u64()? as usize;
        let every = millis(ramp.get("everyMillis")?)?;
        (bots > 0 && !every.is_zero()).then_some(Ramp { bots, every })
    });
    let mut duration = millis(&plan["durationMillis"]);
    if ramp.is_none() {
        duration = duration.or(Some(crate::ramp::DEFAULT_DURATION));
    }
    if let Some(limit) = limit {
        duration = Some(duration.map_or(limit, |duration| duration.min(limit)));
    }
    Schedule {
        count,
        ramp,
        duration,
        hold: millis(&plan["ramp"]["holdMillis"]).or(ramp.map(|ramp| ramp.every)).unwrap_or_default(),
    }
}

/// What the run's loops keep between two looks: the progress line's last snapshot and when the next line is due, and
/// the curve.
struct Watch {
    last: Snapshot,
    next_report: Instant,
    curve: Curve,
    /// A sprinted run: the engines' gates, and how many bots the server has taken out of lockstep so far.
    sprints: Vec<std::sync::Arc<azaleajs_engine::sprint::Sprint>>,
    ended: u64,
}

fn sleep_for(wait: Duration, host: &Host) -> bool {
    let deadline = Instant::now() + wait;
    while Instant::now() < deadline {
        if host.shared.stopping.load(Ordering::Relaxed) {
            return false;
        }
        std::thread::sleep(Duration::from_millis(50).min(deadline.saturating_duration_since(Instant::now())));
    }
    true
}

/// A sprinted run's lines: the run cannot sprint (a bot got no lockstep from the server: the run fails at once, a
/// `sprint` problem), or the server took bots out of lockstep (they tick on their own clock, a line).
fn watch_sprint(watch: &mut Watch, host: &Host, on_line: &mut dyn FnMut(&str)) {
    if watch.sprints.is_empty() {
        return;
    }
    if !host.shared.stopping.load(Ordering::Relaxed)
        && let Some(reason) = watch.sprints.iter().find_map(|sprint| sprint.refused())
    {
        on_line(&format!("sprint: {reason}"));
        host.shared.report.lock().problem("sprint", "", &reason);
        host.shared.stopping.store(true, Ordering::Relaxed);
    }
    let ended: u64 = watch.sprints.iter().map(|sprint| sprint.ended_by_server()).sum();
    if ended > watch.ended {
        on_line(&format!(
            "sprint: the server ended lockstep for {} bot(s) ({ended} so far): they tick on their own clock",
            ended - watch.ended
        ));
        watch.ended = ended;
    }
}

/// The report's `sprint` section: that the run was sprinted, its virtual and wall time and the speed-up, the tick rate
/// achieved, how far the server's game time went against the bots' ticks, and each engine's waits.
pub fn sprint_section(clock: &RunClock, stats: &Stats, engines: &[Value]) -> Value {
    let round = |value: f64| (value * 100.0).round() / 100.0;
    let virtual_seconds = clock.elapsed().as_secs_f64();
    let wall_seconds = clock.wall_elapsed().as_secs_f64();
    let first = stats.game_time_first.load(Ordering::Relaxed);
    let last = stats.game_time_last.load(Ordering::Relaxed);
    let game_wall = stats.game_wall_ns.load(Ordering::Relaxed) as f64;
    let achieved =
        if game_wall > 0.0 { stats.game_ticks.load(Ordering::Relaxed) as f64 * 1e9 / game_wall } else { 0.0 };
    json!({
        "sprinted": true,
        "virtualSeconds": round(virtual_seconds),
        "wallSeconds": round(wall_seconds),
        "speedup": if wall_seconds > 0.0 { round(virtual_seconds / wall_seconds) } else { 0.0 },
        "achievedTps": round(achieved),
        "clientTicks": clock.ticks(),
        "serverGameTicks": if first > 0 { last.saturating_sub(first) } else { 0 },
        "engines": engines,
    })
}

/// The summary's line for a sprinted run.
pub fn sprint_line(section: &Value) -> String {
    format!(
        "sprinted: {} s of game time in {} s of wall time ({}x real time), {} TPS achieved; the bots ticked {} times, the server's game time went {} ticks",
        section["virtualSeconds"],
        section["wallSeconds"],
        section["speedup"],
        section["achievedTps"],
        section["clientTicks"],
        section["serverGameTicks"],
    )
}

/// Runs to the end and reports. `on_line` gets the start line, the progress lines and the connection lines.
pub fn run(host: &Host, spec: &RunSpec, mut on_line: impl FnMut(&str)) -> Result<RunOutcome> {
    let shared = host.shared.clone();
    let bedrock = shared.connection.read().bedrock;
    if bedrock {
        azaleajs_bedrock::binary()?;
    }
    let plan = plan(host, spec)?;
    let name = plan["name"].as_str().unwrap_or("scenario").to_owned();
    let kind = plan["kind"].as_str().unwrap_or("scenario").to_owned();
    let entries = plan["entries"].as_array().cloned().unwrap_or_default();
    let allow: Vec<String> = plan["allow"]
        .as_array()
        .map(|list| list.iter().filter_map(|value| value.as_str().map(str::to_owned)).collect())
        .unwrap_or_default();
    *shared.allow.write() = allow.clone();
    {
        let mut report = shared.report.lock();
        *report = crate::report::Report::new(&name);
    }
    {
        let mut names = shared.bot_names.write();
        names.clear();
        for entry in &entries {
            if let Some(bot) = entry["name"].as_str() {
                names.push(bot.to_owned());
            }
        }
    }
    // A sprinted run's schedule is virtual time; the cap on it (the MCP's hour) stays on the wall clock.
    let sprint = plan["sprint"].as_bool().unwrap_or(false);
    if sprint && bedrock {
        return Err(anyhow!("--sprint needs Java ticksync"));
    }
    let schedule = schedule_of(&plan, entries.len(), if sprint { None } else { spec.limit });
    let wall_limit = if sprint { spec.limit } else { None };
    let join_gap = Duration::from_millis(plan["joinEveryMillis"].as_f64().unwrap_or(100.0).max(0.0) as u64);
    if kind == "script" && schedule.ramp.is_some() {
        return Err(anyhow!("a ramp is for a crowd: a script joins its own bots"));
    }
    // The scenario's server, where the command line gave none (for this run only).
    let base_connection = shared.connection.read().clone();
    let connection = base_connection.for_scenario(plan["server"].as_str());
    *shared.connection.write() = connection.clone();
    let _restore = RestoreConnection { shared: &shared, connection: base_connection };
    on_line(&start_line(&name, &schedule, &connection, host.runtimes.len()));
    if sprint {
        host.set_sprint(true)?;
        on_line(
            "sprint: the bots tick as fast as the server's lockstep lets them; every time in the run is virtual (50 ms a game tick)",
        );
    }

    let stats = shared.engine.stats.clone();
    let workers = host.runtimes.len();
    stats.set_workers(
        entries
            .iter()
            .enumerate()
            .filter_map(|(index, entry)| entry["name"].as_str().map(|bot| (bot.to_owned(), worker_of(index, workers)))),
    );
    let progress_every = if spec.progress_every.is_zero() { Duration::from_secs(5) } else { spec.progress_every };
    // Times are from here: the first join may start now. The run's clock is virtual in a sprinted run.
    let clock = if sprint {
        RunClock::sprint(shared.engines.iter().map(|engine| engine.sprint.clone()).collect())
    } else {
        RunClock::wall()
    };
    let mut watch = Watch {
        last: Snapshot::take(&stats),
        next_report: Instant::now() + progress_every,
        curve: Curve::new(&stats, spec.curve_every, clock.clone()),
        sprints: if sprint { shared.engines.iter().map(|engine| engine.sprint.clone()).collect() } else { Vec::new() },
        ended: 0,
    };
    // Notes from before this run (another run of the same process) are not this run's.
    stats.notes.lock().clear();
    stats.bad_streams.lock().clear();
    let connection_lines = |on_line: &mut dyn FnMut(&str)| {
        let bad: Vec<(String, &'static str)> = std::mem::take(&mut *stats.bad_streams.lock());
        for (bot, state) in bad {
            on_line(&format!("{bot}: bad stream in {state}"));
        }
        let notes = std::mem::take(&mut *stats.notes.lock());
        for note in notes {
            on_line(&note.line());
        }
    };
    // The connection lines, the progress line when due, and the curve's sample when due (`started`: the bots started
    // so far).
    let report_line = |on_line: &mut dyn FnMut(&str), watch: &mut Watch, started: usize| {
        connection_lines(on_line);
        watch_sprint(watch, host, on_line);
        if spec.progress && Instant::now() >= watch.next_report {
            let now = Snapshot::take(&stats);
            let mut line = progress_line(&stats, &watch.last, &now);
            if clock.is_virtual() {
                let wall = clock.wall_elapsed().as_secs_f64().max(0.001);
                let game = clock.elapsed().as_secs_f64();
                line.push_str(&format!(" virtual={game:.0}s speed={:.1}x", game / wall));
            }
            on_line(&line);
            watch.last = now;
            watch.next_report += progress_every;
        }
        if watch.curve.due() {
            watch.curve.sample(&stats, &schedule, started);
        }
    };

    let pacing = spec.max_logins.map(|max_in_flight| LoginPacing { max_in_flight });
    let mut pending_joins: Vec<crossbeam_channel::Receiver<Result<Value, String>>> = Vec::new();
    // When the last join started, on the run's clock.
    let mut last_start: Option<Duration> = None;
    if kind == "script" {
        let specifier = plan["scriptSpecifier"].as_str().unwrap_or_default().to_owned();
        host.call(0, "__azaleajs_runScript", json!({ "specifier": specifier }), CALL_TIMEOUT)
            .map_err(|error| anyhow!("the script failed to load: {error}"))?;
    } else {
        // Bot n joins no sooner than the join gap after bot n - 1 started; with --max-logins, also only while fewer
        // logins than that are under way; with a ramp, also not before its step (see crate::ramp), and the ramp's
        // groups interleaved.
        let order: Vec<usize> =
            if schedule.ramp.is_some() { crate::ramp::join_order(&entries) } else { (0..entries.len()).collect() };
        'joins: for (position, &index) in order.iter().enumerate() {
            let entry = &entries[index];
            let earliest = schedule.earliest(position);
            loop {
                if shared.stopping.load(Ordering::Relaxed) {
                    break 'joins;
                }
                if wall_limit.is_some_and(|limit| clock.wall_elapsed() >= limit) {
                    break 'joins;
                }
                if !schedule.joining(clock.elapsed()) {
                    on_line(&format!(
                        "ramp: the run's limit came at step {} of {}: {} of {} bots joined",
                        schedule.step_of(position.saturating_sub(1)) + 1,
                        schedule.steps(),
                        position,
                        entries.len()
                    ));
                    break 'joins;
                }
                let elapsed = clock.elapsed();
                let since = last_start.map(|at| elapsed.saturating_sub(at));
                let due = elapsed >= earliest;
                let ready = due
                    && match &pacing {
                        Some(pacing) => {
                            let in_flight = pending_joins.iter().filter(|receiver| receiver.is_empty()).count();
                            let p99 = stats.login_times.recent(PACER_SAMPLES).p99_ms;
                            pacing.may_start(in_flight, since, join_gap, p99)
                        }
                        None => since.is_none_or(|since| since >= join_gap),
                    };
                if ready {
                    break;
                }
                report_line(&mut on_line, &mut watch, pending_joins.len());
                let wait = match since {
                    _ if !due => earliest.saturating_sub(elapsed).min(Duration::from_millis(50)),
                    Some(since) if since < join_gap => (join_gap - since).min(Duration::from_millis(50)),
                    _ => Duration::from_millis(20),
                };
                if !sleep_for(clock.poll(wait), host) {
                    break 'joins;
                }
            }
            if let Some(ramp) = schedule.ramp
                && position % ramp.bots == 0
            {
                let step = schedule.step_of(position) + 1;
                let to = (step * ramp.bots).min(entries.len());
                on_line(&format!("ramp: step {step} of {}, to {to} bots", schedule.steps()));
            }
            let runtime = worker_of(index, host.runtimes.len());
            let receiver = host.call_async(runtime, "__azaleajs_startBot", json!({ "entry": entry, "plan": plan }))?;
            last_start = Some(clock.elapsed());
            pending_joins.push(receiver);
            report_line(&mut on_line, &mut watch, pending_joins.len());
        }
    }

    // Play for the duration after the last join started (a ramp: the hold, within the run's limit). The run ends
    // sooner when every bot finished what it was run for (Archetype.finish), or when nobody is online, joining or
    // coming back (a script's run: once its bots left).
    let last_join = last_start.unwrap_or_else(|| clock.elapsed());
    let until = schedule.end(last_join);
    let session_rejoin = shared.settings.read()["session"]["rejoinSeconds"].as_f64().unwrap_or(0.0) > 0.0;
    let mut seen_online = false;
    let mut nobody_polls = 0;
    loop {
        if shared.stopping.load(Ordering::Relaxed) || clock.elapsed() >= until {
            break;
        }
        if wall_limit.is_some_and(|limit| clock.wall_elapsed() >= limit) {
            break;
        }
        let online = stats.online.load(Ordering::Relaxed);
        if online > 0 {
            seen_online = true;
        }
        if kind == "script" {
            // Renderer startup can outlast another player's entire session.
            let finished = if bedrock {
                stats.connect_attempts.load(Ordering::Relaxed) > 0
                    && shared.load.iter().all(|load| load.load(Ordering::Relaxed) == 0)
            } else {
                seen_online
            };
            if online == 0 && finished && pending_joins.is_empty() {
                break;
            }
        } else {
            let finished = shared.report.lock().counter("bots-finished") as usize;
            if !entries.is_empty() && finished >= entries.len() {
                break;
            }
            let joins_outstanding = pending_joins.iter().any(|receiver| receiver.is_empty());
            let rejoining = shared.rejoining.load(Ordering::Relaxed) > 0;
            let nobody = online == 0 && !joins_outstanding && !rejoining && !session_rejoin && !entries.is_empty();
            // Two polls in a row: a bot's rejoin is counted in JavaScript a moment after its old connection went.
            nobody_polls = if nobody { nobody_polls + 1 } else { 0 };
            if nobody_polls >= 2 {
                break;
            }
        }
        report_line(&mut on_line, &mut watch, pending_joins.len());
        std::thread::sleep(clock.poll(Duration::from_millis(100)));
    }
    // The last interval, before the bots leave.
    watch.curve.finish(&stats, &schedule, pending_joins.len());

    // Stop every runtime's bots and wait for their loops (each runtime has its own grace).
    shared.stopping.store(true, Ordering::Relaxed);
    let mut stops = Vec::new();
    for index in 0..host.runtimes.len() {
        stops.push(host.call_async(index, "__azaleajs_stopBots", json!({}))?);
    }
    for receiver in stops {
        let _ = receiver.recv_timeout(Duration::from_secs(40));
    }
    connection_lines(&mut on_line);
    let mut summaries: Vec<Value> = Vec::new();
    for index in 0..host.runtimes.len() {
        if let Ok(Value::Array(list)) = host.call(index, "__azaleajs_botSummaries", json!({}), CALL_TIMEOUT) {
            summaries.extend(list);
        }
    }
    // In plan order.
    let order: Vec<String> = entries.iter().filter_map(|entry| entry["name"].as_str().map(str::to_owned)).collect();
    summaries.sort_by_key(|summary| {
        let name = summary["name"].as_str().unwrap_or_default();
        order.iter().position(|candidate| candidate == name).unwrap_or(usize::MAX)
    });
    if kind != "script"
        && let Err(error) = host.call(0, "__azaleajs_after", json!({ "plan": plan, "bots": summaries }), CALL_TIMEOUT)
    {
        shared.report.lock().problem("error", "after", &error.to_string());
    }
    let (passed, mut report, summary) = {
        let mut report = shared.report.lock();
        // A planned bot that never joined fails the run even when its failure was not reported: it can land as the
        // run stops (a short run against a server that refuses), and a run is not a pass with a bot missing.
        if kind != "script" && report.problem_count_of("join-failed") == 0 {
            for summary in &summaries {
                if summary["joined"] == Value::Bool(false) {
                    let name = summary["name"].as_str().unwrap_or_default();
                    report.problem("join-failed", name, &format!("{name} never joined"));
                }
            }
        }
        for summary in &summaries {
            report.add_bot(summary.clone());
        }
        if bedrock && kind == "script" {
            let attempts = stats.connect_attempts.load(Ordering::Relaxed);
            if stats.sessions.load(Ordering::Relaxed) < attempts {
                report.problem("join-failed", "", "a Bedrock script client never spawned");
            }
            if stats.lost.load(Ordering::Relaxed) > 0 {
                report.problem("disconnect", "", "a Bedrock script client lost its connection");
            }
        }
        report.finish();
        let json = report.to_json(&allow);
        let passed = json["passed"].as_bool().unwrap_or(false);
        (passed, json, report.summary(&allow))
    };
    report["totals"] = totals(&stats);
    if bedrock {
        report["edition"] = json!("bedrock");
    }
    if let Some(ramp) = schedule.ramp {
        let joined = pending_joins.len();
        report["ramp"] = json!({
            "bots": ramp.bots,
            "everySeconds": ramp.every.as_secs_f64(),
            "holdSeconds": schedule.hold.as_secs_f64(),
            "limitSeconds": schedule.duration.map(|limit| limit.as_secs_f64()),
            "steps": schedule.steps(),
            "stepsStarted": if joined == 0 { 0 } else { schedule.step_of(joined - 1) + 1 },
            "botsStarted": joined,
        });
    }
    let mut summary = summary;
    if sprint {
        let engines: Vec<Value> = shared.engines.iter().map(|engine| engine.sprint.report()).collect();
        let section = sprint_section(&clock, &stats, &engines);
        summary.push_str(&format!("\n\n{}", sprint_line(&section)));
        report["sprint"] = section;
        let _ = host.set_sprint(false);
    }
    let curve = std::mem::take(&mut watch.curve.samples);
    if !spec.curve_every.is_zero() {
        report["curve"] = serde_json::to_value(&curve)?;
    }
    Ok(RunOutcome { plan, passed, report, summary, curve })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_start_line() {
        use crate::host::Connection;
        let plain = Connection { address: "localhost:25565".to_owned(), ..Default::default() };
        let all_at_once =
            |count, duration| Schedule { count, ramp: None, duration: Some(duration), hold: Duration::ZERO };
        assert_eq!(
            start_line("smoke", &all_at_once(3, Duration::from_millis(89_600)), &plain, 4),
            "smoke: 3 bots to localhost:25565 for 90s, 4 threads"
        );
        assert_eq!(
            start_line("x", &all_at_once(1, Duration::from_secs(10)), &plain, 1),
            "x: 1 bot to localhost:25565 for 10s, 1 threads"
        );
        let mut ramp = Schedule {
            count: 30,
            ramp: Some(Ramp { bots: 10, every: Duration::from_secs(20) }),
            duration: None,
            hold: Duration::from_secs(60),
        };
        assert_eq!(
            start_line("mix", &ramp, &plain, 4),
            "mix: 30 bots to localhost:25565, 10 more every 20s (3 steps), then 60s at the top, 4 threads"
        );
        ramp.duration = Some(Duration::from_secs(3600));
        assert!(
            start_line("mix", &ramp, &plain, 4).ends_with(", then 60s at the top, at most 3600s in all, 4 threads")
        );
    }

    // The plan's ramp: the hold defaults to one step; the duration is the run's limit with a ramp (none when the plan
    // has none), and the play time after the last join without one (60 s when the plan has none).
    #[test]
    fn the_plans_schedule() {
        let plain = schedule_of(&json!({ "durationMillis": 30_000 }), 3, None);
        assert_eq!((plain.ramp, plain.duration), (None, Some(Duration::from_secs(30))));
        assert_eq!(schedule_of(&json!({}), 3, None).duration, Some(Duration::from_secs(60)));
        let ramp = json!({ "durationMillis": null, "ramp": { "bots": 10, "everyMillis": 20_000 } });
        let ramped = schedule_of(&ramp, 30, None);
        assert_eq!(ramped.ramp, Some(Ramp { bots: 10, every: Duration::from_secs(20) }));
        assert_eq!((ramped.duration, ramped.hold), (None, Duration::from_secs(20)));
        let held =
            json!({ "durationMillis": 600_000, "ramp": { "bots": 10, "everyMillis": 20_000, "holdMillis": 90_000 } });
        let held = schedule_of(&held, 30, None);
        assert_eq!((held.duration, held.hold), (Some(Duration::from_secs(600)), Duration::from_secs(90)));
        // The MCP's hour caps the play after the last join, and with a ramp the whole run.
        let hour = Some(Duration::from_secs(3600));
        assert_eq!(schedule_of(&ramp, 30, hour).duration, hour);
        assert_eq!(schedule_of(&json!({ "durationMillis": 7_200_000 }), 3, hour).duration, hour);
        assert_eq!(schedule_of(&json!({ "durationMillis": 30_000 }), 3, hour).duration, Some(Duration::from_secs(30)));
    }

    #[test]
    fn paths_count_route_searches_not_goals() {
        let stats = Stats::new();
        let before = Snapshot::take(&stats);
        stats.add_named("goals_reached", 4);
        stats.add_named("goals_failed", 1);
        let now = Snapshot::take(&stats);
        let line = progress_line(&stats, &before, &now);
        assert!(line.starts_with("t="), "{line}");
        assert!(line.contains(" paths=0.0/s "), "{line}");
        assert!(line.contains(" goals=4/5 "), "{line}");
    }

    #[test]
    fn totals_carry_every_counter() {
        let stats = Stats::new();
        stats.path_nodes.store(1234, Ordering::Relaxed);
        stats.record_join(120);
        let totals = totals(&stats);
        assert_eq!(totals["counters"]["path_nodes"], 1234);
        assert!(totals["rttMillis"]["p99"].is_number());
        assert!(totals["loginMillis"]["p99"].is_number());
    }

    // The report's sprint section: virtual and wall time, the speed-up, the tick rate achieved, the server's game time
    // against the bots' ticks; and the summary's line.
    #[test]
    fn the_sprint_section() {
        let stats = Stats::new();
        let sprint = std::sync::Arc::new(azaleajs_engine::sprint::Sprint::default());
        sprint.set_on(true);
        let clock = RunClock::sprint(vec![sprint.clone()]);
        for _ in 0..200 {
            sprint.add_tick_for_test();
        }
        stats.game_ticks.store(400, Ordering::Relaxed);
        stats.game_wall_ns.store(2_000_000_000, Ordering::Relaxed);
        stats.game_time_first.store(1000, Ordering::Relaxed);
        stats.game_time_last.store(1190, Ordering::Relaxed);
        let section = sprint_section(&clock, &stats, &[json!({ "ticks": 200 })]);
        assert_eq!(section["sprinted"], true);
        assert_eq!(section["virtualSeconds"], 10.0);
        assert!(section["wallSeconds"].as_f64().unwrap() < 5.0, "{section}");
        assert!(section["speedup"].as_f64().unwrap() > 2.0, "{section}");
        assert_eq!((section["achievedTps"].as_f64(), section["clientTicks"].as_u64()), (Some(200.0), Some(200)));
        assert_eq!(section["serverGameTicks"], 190);
        assert_eq!(section["engines"][0]["ticks"], 200);
        let line = sprint_line(&section);
        assert!(line.starts_with("sprinted: 10.0 s of game time in "), "{line}");
        assert!(
            line.contains(
                "x real time), 200.0 TPS achieved; the bots ticked 200 times, the server's game time went 190 ticks"
            ),
            "{line}"
        );
    }

    #[test]
    fn the_login_pacer() {
        let pacing = LoginPacing { max_in_flight: 3 };
        let gap = Duration::from_millis(300);
        assert!(pacing.may_start(0, None, gap, 0));
        assert!(!pacing.may_start(3, None, gap, 0), "three in flight");
        assert!(!pacing.may_start(1, Some(Duration::from_millis(299)), gap, 0));
        assert!(pacing.may_start(2, Some(Duration::from_millis(300)), gap, 0));
        // Slow logins stretch the gap: 3x past a 4 s p99, 8x past 8 s.
        assert_eq!(pacing.interval(gap, 3999), gap);
        assert_eq!(pacing.interval(gap, 4000), Duration::from_millis(900));
        assert_eq!(pacing.interval(gap, 8000), Duration::from_millis(2400));
        assert!(!pacing.may_start(0, Some(Duration::from_millis(800)), gap, 5000));
    }
}
