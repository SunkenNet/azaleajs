//! What every command shares: the connection, the engine and runtimes, and the run command itself.

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::Duration;

use anyhow::{Context, Result, anyhow};
use azaleajs_engine::{Auth, Engine};
use azaleajs_js::run::{self, RunSpec};
use azaleajs_js::{Connection, Host, HostConfig};
use serde_json::{Map, Value, json};

use crate::options::{AuthKind, ConnectArgs, ListArgs, RunArgs};

/// A usage error: the command line itself is wrong. It exits 2; every other error exits 1.
#[derive(Debug)]
pub struct Usage(pub String);

impl std::fmt::Display for Usage {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str(&self.0)
    }
}

impl std::error::Error for Usage {}

/// A usage error (exit 2).
pub fn usage(message: impl Into<String>) -> anyhow::Error {
    anyhow::Error::new(Usage(message.into()))
}

/// The exit code for an error: 2 for a usage error, else 1.
pub fn exit_code_of(error: &anyhow::Error) -> u8 {
    if error.downcast_ref::<Usage>().is_some() { 2 } else { 1 }
}

/// Where the bots go when neither `--server` nor `AZALEAJS_SERVER` says.
pub const DEFAULT_SERVER: &str = "localhost:25565";

/// The connection the flags describe: the server (else the default, which a scenario's `server` may replace), the
/// login and the view distance.
pub fn connection(connect: &ConnectArgs) -> Result<Connection> {
    let auth = match connect.auth {
        AuthKind::Offline => Auth::Offline,
        AuthKind::Microsoft => {
            Auth::Microsoft { email: connect.email.clone().ok_or_else(|| usage("--auth microsoft needs --email"))? }
        }
    };
    let server = connect.server.as_deref().map(str::trim).filter(|server| !server.is_empty());
    let bedrock = connect.edition == crate::options::Edition::Bedrock;
    let address = if bedrock {
        if !matches!(auth, Auth::Offline) {
            return Err(usage("Bedrock requires --auth offline"));
        }
        azaleajs_js::bedrock::address(server.unwrap_or(azaleajs_js::bedrock::DEFAULT_SERVER))
            .map_err(|e| usage(format!("{e:#}")))?
            .to_string()
    } else {
        server.unwrap_or(DEFAULT_SERVER).to_owned()
    };
    Ok(Connection { bedrock, address, default_address: server.is_none(), auth, view_distance: connect.view_distance })
}

/// Limits on a run.
pub const COUNT_MAX: usize = 20_000;
pub const THREADS_MAX: usize = 64;
/// A player name is at most 16 characters, and the bots are numbered with up to five digits.
pub const NAME_MAX: usize = 16 - 5;

/// The checks on a run's flags that clap does not make; each failure exits 2.
pub fn check_usage(args: &RunArgs) -> Result<()> {
    if args.spec.is_none() && args.mix.is_none() {
        return Err(usage(
            "nothing to run: give a scenario, an archetype crowd (wanderer:3,miner:2), a file, or --mix (azaleajs list shows what there is)",
        ));
    }
    if args.spec.is_some() && args.mix.is_some() {
        return Err(usage("give a spec or --mix, not both"));
    }
    if let Some(count) = args.count
        && (count == 0 || count > COUNT_MAX)
    {
        return Err(usage(format!("--count is 1 to {COUNT_MAX}")));
    }
    if args.threads == 0 || args.threads > THREADS_MAX {
        return Err(usage(format!("--threads is 1 to {THREADS_MAX}")));
    }
    if args.join_rate.is_some_and(|rate| !rate.is_finite() || rate <= 0.0) {
        return Err(usage("--join-rate is a positive number of logins a second"));
    }
    if args.max_logins == Some(0) {
        return Err(usage("--max-logins is at least 1"));
    }
    if let Some(name) = &args.name
        && (name.len() > NAME_MAX || !name.chars().all(|c| c.is_ascii_alphanumeric() || c == '_'))
    {
        return Err(usage(format!(
            "--name is at most {NAME_MAX} letters, digits or _ (a player name is at most 16 characters)"
        )));
    }
    if args.session.is_some() && args.rejoin.is_none() {
        return Err(usage("--session needs --rejoin (how long a bot stays away)"));
    }
    if let Some(mix) = &args.mix
        && !mix_is_valid(mix)
    {
        return Err(usage("--mix is ARCHETYPE[:WEIGHT],... with weights of 0 or more, at least one above 0"));
    }
    if args.watch && args.scripts.is_empty() {
        return Err(usage("--watch needs a --scripts folder"));
    }
    for option in &args.options {
        if !option.contains('=') {
            return Err(usage(format!("-o {option}: give key=value")));
        }
    }
    Ok(())
}

/// `archetype[:weight],...`: whole weights, at least one above 0.
fn mix_is_valid(mix: &str) -> bool {
    let mut any = false;
    for item in mix.split(',').map(str::trim).filter(|item| !item.is_empty()) {
        let weight = match item.split_once(':') {
            Some((_, weight)) => match weight.trim().parse::<u32>() {
                Ok(weight) => weight,
                Err(_) => return false,
            },
            None => 1,
        };
        any |= weight > 0;
    }
    any
}

/// Raises the open-file limit to the hard limit: every bot is a socket, and the usual soft limit (1024) is under a big
/// run. Returns the soft limit after. Windows has no such limit on sockets.
#[cfg(unix)]
pub fn raise_file_limit() -> Option<u64> {
    let mut limit = libc::rlimit { rlim_cur: 0, rlim_max: 0 };
    // SAFETY: getrlimit and setrlimit only read and write the struct passed.
    unsafe {
        if libc::getrlimit(libc::RLIMIT_NOFILE, &mut limit) != 0 {
            return None;
        }
        limit.rlim_cur = limit.rlim_max;
        libc::setrlimit(libc::RLIMIT_NOFILE, &limit);
    }
    file_limit()
}

#[cfg(not(unix))]
pub fn raise_file_limit() -> Option<u64> {
    None
}

/// The soft open-file limit.
#[cfg(not(unix))]
pub fn file_limit() -> Option<u64> {
    None
}

/// The soft open-file limit.
#[cfg(unix)]
pub fn file_limit() -> Option<u64> {
    let mut limit = libc::rlimit { rlim_cur: 0, rlim_max: 0 };
    // SAFETY: getrlimit only writes the struct passed.
    if unsafe { libc::getrlimit(libc::RLIMIT_NOFILE, &mut limit) } != 0 {
        return None;
    }
    Some(limit.rlim_cur)
}

/// A warning when the file limit is under the bots (plus 64 for everything else).
pub fn file_limit_warning(count: usize) -> Option<String> {
    let limit = file_limit()?;
    (limit < count as u64 + 64)
        .then(|| format!("warning: the open-file limit ({limit}) is under {count} bots; raise it with ulimit -n"))
}

/// What the scripts read with `native.settings()`: the archetype options (`-o`, `--seed`), the sessions, whether the
/// HUD is drawn, and how long a bot may take to spawn.
pub fn settings(args: Option<&RunArgs>, hud: bool) -> Value {
    let mut options = Map::new();
    let mut session = Value::Null;
    if let Some(args) = args {
        if let Some(seed) = args.seed {
            options.insert("seed".to_owned(), json!(seed));
        }
        for pair in &args.options {
            if let Some((key, value)) = pair.split_once('=') {
                let parsed = serde_json::from_str::<Value>(value).unwrap_or_else(|_| json!(value));
                options.insert(key.trim().to_owned(), parsed);
            }
        }
        if args.session.is_some() || args.rejoin.is_some() {
            session = json!({
                "seconds": args.session.map_or(0.0, |session| session.as_secs_f64()),
                "rejoinSeconds": args.rejoin.map_or(0.0, |rejoin| rejoin.as_secs_f64()),
            });
        }
    }
    json!({
        "options": options,
        "session": session,
        "hud": hud,
        "joinTimeoutMillis": JOIN_TIMEOUT_MILLIS,
    })
}

/// How long a bot may take from connecting to spawning.
pub const JOIN_TIMEOUT_MILLIS: u64 = 30_000;

pub struct Started {
    pub host: Host,
    #[cfg(feature = "render")]
    pub render: Option<azaleajs_render::RenderHandle>,
    #[cfg(feature = "render")]
    pub hud: Option<azaleajs_render::HudBoard>,
}

#[cfg_attr(not(feature = "render"), allow(dead_code))]
pub struct RenderRequest {
    pub assets: Option<PathBuf>,
    pub screenshot: Option<PathBuf>,
    pub exit_after_frames: Option<u32>,
}

/// Starts the engine (with the renderer plugged in when asked) and the runtime threads.
pub fn start(
    threads: usize,
    script_dirs: Vec<PathBuf>,
    cwd: PathBuf,
    render: Option<RenderRequest>,
) -> Result<Started> {
    #[cfg(feature = "render")]
    {
        if let Some(request) = render {
            let assets_dir = match request.assets {
                Some(path) => path,
                None => azaleajs_assets::fetch(azaleajs_assets::MC_VERSION, &azaleajs_assets::default_assets_root())?,
            };
            let hud: azaleajs_render::HudBoard = Default::default();
            let opts = azaleajs_render::RenderOptions {
                assets_dir,
                screenshot: request.screenshot.clone(),
                exit_after_frames: request.exit_after_frames.or(request.screenshot.as_ref().map(|_| 300)),
                width: 1280,
                height: 720,
            };
            let (plugin, handle) = azaleajs_render::render_plugin(&opts, hud.clone());
            let hook: azaleajs_engine::AppHook = Box::new(move |app| {
                app.add_plugins(plugin);
            });
            let engine = Engine::start(Some(hook))?;
            let host = Host::start(engine, HostConfig { threads, script_dirs, cwd, scenario: "run".to_owned() })?;
            return Ok(Started { host, render: Some(handle), hud: Some(hud) });
        }
        let host =
            Host::start_with(engines(threads)?, HostConfig { threads, script_dirs, cwd, scenario: "run".to_owned() })?;
        Ok(Started { host, render: None, hud: None })
    }
    #[cfg(not(feature = "render"))]
    {
        if render.is_some() {
            return Err(anyhow!("this build has no renderer: rebuild with `--features azaleajs-cli/render`"));
        }
        let host =
            Host::start_with(engines(threads)?, HostConfig { threads, script_dirs, cwd, scenario: "run".to_owned() })?;
        Ok(Started { host })
    }
}

/// One engine (one azalea ECS, on its own thread) per runtime thread, all adding to the same stats. azalea reads
/// every bot's socket and runs every bot's physics on its ECS thread, so one ECS falls behind well before 200 busy
/// bots; runtime `i` puts its bots on engine `i`. (With `--render` there is one engine, the one the window draws.)
fn engines(threads: usize) -> Result<Vec<Engine>> {
    let first = Engine::start(None)?;
    let mut engines = vec![first.clone()];
    for _ in 1..threads.max(1) {
        engines.push(Engine::start_sharing(None, first.stats.clone())?);
    }
    Ok(engines)
}

/// Copies what the scripts publish for the HUD into the renderer's board.
#[cfg(feature = "render")]
pub fn bridge_hud(shared: Arc<azaleajs_js::Shared>, board: azaleajs_render::HudBoard) {
    std::thread::Builder::new()
        .name("azaleajs-hud".to_owned())
        .spawn(move || {
            loop {
                std::thread::sleep(Duration::from_millis(250));
                let source = shared.hud.read().clone();
                let mut target = board.write();
                for (name, value) in source {
                    let info = azaleajs_render::HudInfo {
                        name: value["name"].as_str().unwrap_or(&name).to_owned(),
                        archetype: value["archetype"].as_str().unwrap_or_default().to_owned(),
                        step: value["step"].as_str().unwrap_or_default().to_owned(),
                        health: value["health"].as_f64().unwrap_or(0.0) as f32,
                        food: value["food"].as_u64().unwrap_or(0) as u32,
                        perception: value["perception"]
                            .as_array()
                            .map(|lines| lines.iter().filter_map(|line| line.as_str().map(str::to_owned)).collect())
                            .unwrap_or_default(),
                        path: value["path"]
                            .as_array()
                            .map(|nodes| {
                                nodes
                                    .iter()
                                    .filter_map(|node| {
                                        let list = node.as_array()?;
                                        Some([list.first()?.as_f64()?, list.get(1)?.as_f64()?, list.get(2)?.as_f64()?])
                                    })
                                    .collect()
                            })
                            .unwrap_or_default(),
                    };
                    target.insert(name, info);
                }
            }
        })
        .expect("hud thread");
}

/// Where a run's JSON report goes: `--report`, else `.azaleajs/reports/<run>-<time>.json` in the current folder (the
/// time in UTC to the second, `:` as `-`).
pub fn report_path(args: &RunArgs, name: &str) -> PathBuf {
    if let Some(path) = &args.report {
        return path.clone();
    }
    let millis =
        std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as i64).unwrap_or(0);
    let stamp: String = azaleajs_js::report::iso_time(millis).chars().take(19).collect::<String>().replace(':', "-");
    let safe: String =
        name.chars().map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '-' }).collect();
    PathBuf::from(".azaleajs").join("reports").join(format!("{safe}-{stamp}.json"))
}

/// `azaleajs run`.
pub fn run_command(args: RunArgs) -> Result<i32> {
    check_usage(&args)?;
    let connection = connection(&args.connect)?;
    if let Some(warning) = args.count.and_then(file_limit_warning) {
        eprintln!("{warning}");
    }
    let script_dirs = script_folders(&args.scripts)?;
    if connection.bedrock && args.exit_after_frames.is_some() {
        return Err(usage("--exit-after-frames is Java-only"));
    }
    let render = (args.render && !connection.bedrock).then(|| RenderRequest {
        assets: args.assets.clone(),
        screenshot: args.screenshot.clone(),
        exit_after_frames: args.exit_after_frames,
    });
    azaleajs_engine::measure::set_ping_every_seconds(args.ping_every.as_secs_f64());
    if let Some(bytes) = args.rcvbuf {
        azaleajs_engine::set_receive_buffer(bytes);
    }
    azaleajs_engine::set_single_threaded_schedules(args.ecs == crate::options::EcsExecutor::Single);
    let started = start(args.threads, script_dirs.clone(), std::env::current_dir()?, render)?;
    let host = Arc::new(started.host);
    let bedrock = connection.bedrock;
    *host.shared.connection.write() = connection;
    *host.shared.settings.write() = settings(Some(&args), args.render);
    if bedrock {
        host.shared.settings.write()["bedrockScreenshot"] = json!(args.screenshot);
    }
    crate::signals::install(host.shared.clone());
    let spec = run_spec(&args);
    let _mcp = match args.mcp_port {
        Some(port) => {
            let scripts = script_dirs.first().cloned().unwrap_or_else(|| PathBuf::from("scripts"));
            let description = args.mix.clone().or(args.spec.clone()).unwrap_or_default();
            let server = crate::mcp::serve_tcp(port, host.clone(), args.connect.clone(), scripts, description)
                .with_context(|| format!("--mcp-port {port}"))?;
            eprintln!("mcp: listening on port {}", server.port);
            Some(server)
        }
        None => None,
    };
    let _exporter = match args.prometheus_port {
        Some(port) => {
            let exporter = crate::prometheus::Exporter::start(port, host.shared.engine.stats.clone())
                .with_context(|| format!("--prometheus-port {port}"))?;
            eprintln!("metrics: http://0.0.0.0:{}/metrics", exporter.address.port());
            Some(exporter)
        }
        None => None,
    };
    let _watcher = if args.watch {
        let watched = host.clone();
        Some(crate::watch::watch(script_dirs.clone(), move |changes| {
            match crate::watch::reload_into(&watched, changes) {
                Ok(brains) => eprintln!("{}", crate::watch::applied_line(changes, brains)),
                Err(error) => eprintln!("scripts: reload failed: {error:#}"),
            }
        })?)
    } else {
        None
    };

    #[cfg(feature = "render")]
    let outcome = {
        if let (Some(handle), Some(board)) = (started.render, started.hud) {
            bridge_hud(host.shared.clone(), board);
            let worker_host = host.clone();
            let worker = std::thread::spawn(move || run::run(&worker_host, &spec, print_line));
            let window = azaleajs_render::run_window(handle);
            if let Err(error) = &window {
                eprintln!("render: {error:#}");
            }
            if args.screenshot.is_some() || args.exit_after_frames.is_some() {
                host.shared.stopping.store(true, Ordering::Relaxed);
            }
            let outcome = worker.join().map_err(|_| anyhow!("the run panicked"))??;
            if let Err(error) = window {
                return Err(error.context("the renderer failed"));
            }
            finish(&args, outcome, &host)
        } else {
            let outcome = run::run(&host, &spec, print_line)?;
            finish(&args, outcome, &host)
        }
    };
    #[cfg(not(feature = "render"))]
    let outcome = {
        let outcome = run::run(&host, &spec, print_line)?;
        finish(&args, outcome, &host)
    };
    outcome
}

/// A line of a run (the start line, progress, connection events): on stderr, so stdout has the summary or the JSON.
pub fn print_line(line: &str) {
    eprintln!("{line}");
}

/// The `--scripts` folders, made absolute; a missing one is an error.
pub fn script_folders(folders: &[PathBuf]) -> Result<Vec<PathBuf>> {
    folders
        .iter()
        .map(|dir| std::fs::canonicalize(dir).with_context(|| format!("no scripts folder {}", dir.display())))
        .collect()
}

/// What a `run` command line runs.
pub fn run_spec(args: &RunArgs) -> RunSpec {
    RunSpec {
        spec: args.spec.clone(),
        mix: args.mix.clone(),
        count: args.count.or(args.mix.as_ref().map(|_| 1)),
        duration: args.duration,
        ramp: args.ramp,
        hold: args.hold,
        curve_every: args.curve_every,
        limit: None,
        join_rate: args.join_rate,
        name_prefix: args.name.clone(),
        progress: !args.quiet,
        progress_every: args.progress_every,
        max_logins: args.max_logins,
        sprint: args.sprint.then_some(true),
    }
}

/// Writes the JSON report: the folders made, two-space JSON and a newline.
pub fn write_report(path: &Path, report: &Value) -> Result<()> {
    if let Some(parent) = path.parent().filter(|parent| !parent.as_os_str().is_empty()) {
        std::fs::create_dir_all(parent).with_context(|| format!("cannot write the report to {}", path.display()))?;
    }
    std::fs::write(path, serde_json::to_string_pretty(report)? + "\n")
        .with_context(|| format!("cannot write the report to {}", path.display()))
}

/// Where a report's curve goes: beside it, `.csv` for its extension.
pub fn curve_path(report: &Path) -> PathBuf {
    report.with_extension("csv")
}

/// Writes the curve's CSV beside the report; its path. Nothing when the run took no samples, or when the report went
/// to something other than a file (`--report /dev/null`).
pub fn write_curve(report: &Path, curve: &[azaleajs_js::curve::Sample]) -> Result<Option<PathBuf>> {
    if curve.is_empty() || std::fs::metadata(report).is_ok_and(|metadata| !metadata.is_file()) {
        return Ok(None);
    }
    let path = curve_path(report);
    std::fs::write(&path, azaleajs_js::curve::csv(curve))
        .with_context(|| format!("cannot write the curve to {}", path.display()))?;
    Ok(Some(path))
}

/// Writes and prints the report (and the curve beside it); the exit code is 0 when the run passed (a script's own
/// `exit(code)` wins).
fn finish(args: &RunArgs, outcome: run::RunOutcome, host: &Host) -> Result<i32> {
    azaleajs_js::host::print_op_stats();
    let name = outcome.plan["name"].as_str().unwrap_or("run").to_owned();
    let path = report_path(args, &name);
    write_report(&path, &outcome.report)?;
    // A run line (stderr): stdout stays the summary and the report's path, or the JSON.
    if let Some(curve) = write_curve(&path, &outcome.curve)? {
        print_line(&format!("curve: {}", curve.display()));
    }
    if args.json {
        println!("{}", serde_json::to_string_pretty(&outcome.report)?);
    } else {
        println!("{}", outcome.summary);
        println!();
        println!("report: {}", path.display());
    }
    let requested = host.shared.exit_code.load(Ordering::Relaxed);
    if requested >= 0 && outcome.plan["kind"] == "script" {
        return Ok(requested);
    }
    Ok(if outcome.passed { 0 } else { 1 })
}

/// `azaleajs list`.
pub fn list_command(args: ListArgs) -> Result<i32> {
    let mut script_dirs = Vec::new();
    for dir in &args.scripts {
        script_dirs.push(std::fs::canonicalize(dir)?);
    }
    let started = start(1, script_dirs, std::env::current_dir()?, None)?;
    let host = started.host;
    *host.shared.settings.write() = settings(None, false);
    run::prepare(&host)?;
    let catalog = host.call(0, "__azaleajs_catalog", json!({}), Duration::from_secs(60))?;
    if args.json {
        println!("{}", serde_json::to_string_pretty(&catalog)?);
        return Ok(0);
    }
    print!("{}", catalog_text(&catalog));
    Ok(0)
}

/// The catalogue as text: `archetypes:` with `  <id padded to 14> <description>` each, a blank line, then
/// `scenarios:` with `  <name padded to 14> <n> bot(s)[: <description>]` each.
pub fn catalog_text(catalog: &Value) -> String {
    let mut out = String::from("archetypes:\n");
    let text = |value: &Value| value.as_str().unwrap_or_default().to_owned();
    for archetype in catalog["archetypes"].as_array().into_iter().flatten() {
        out.push_str(&format!("  {:<14} {}\n", text(&archetype["id"]), text(&archetype["description"])));
    }
    out.push_str("\nscenarios:\n");
    let scenarios = catalog["scenarios"].as_array().cloned().unwrap_or_default();
    if scenarios.is_empty() {
        out.push_str("  none\n");
    }
    for scenario in &scenarios {
        let description = text(&scenario["description"]);
        let described = if description.is_empty() { String::new() } else { format!(": {description}") };
        out.push_str(&format!("  {:<14} {} bot(s){described}\n", text(&scenario["name"]), scenario["bots"]));
    }
    out
}

#[cfg(test)]
#[path = "common_tests.rs"]
mod tests;
