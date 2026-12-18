//! Command-line flags.

use std::path::PathBuf;
use std::time::Duration;

use clap::{Args, Parser, Subcommand, ValueEnum};

#[derive(Parser)]
#[command(
    name = "azaleajs",
    version,
    about = "Minecraft bots on azalea, scripted in JavaScript",
    long_about = None,
    args_conflicts_with_subcommands = true,
    after_help = "With no command, in a terminal: a full-screen command shell (highlighting, completion, several runs at once)."
)]
pub struct Cli {
    /// Run one line as the shell would, without the shell: -p "run smoke --duration 30s".
    #[arg(short = 'p', long = "print", value_name = "LINE")]
    pub print: Option<String>,
    #[command(subcommand)]
    pub command: Option<Command>,
}

#[derive(Subcommand)]
pub enum Command {
    /// Run bots: a scenario, an archetype crowd, a mix, or a script.
    #[command(after_help = RUN_EXAMPLES)]
    Run(Box<RunArgs>),
    /// List the archetypes and scenarios (bundled and --scripts).
    List(ListArgs),
    /// An MCP server over stdio: drive players by hand (mc_*), run bots (bots_*), read and write scripts (script_*).
    /// `mcp install` registers it with your coding agents.
    #[command(args_conflicts_with_subcommands = true)]
    Mcp(McpArgs),
    /// Connect stdio to the MCP port of a running `run --mcp-port`, a line each way.
    #[command(name = "mcp-bridge")]
    McpBridge(McpBridgeArgs),
    /// One bot driven over a loopback JSON-lines control channel.
    Drive(DriveArgs),
    /// Print (or write) the TypeScript types for scripts.
    Types {
        #[arg(short, long)]
        output: Option<PathBuf>,
    },
    /// Client assets for the renderer.
    Assets {
        #[command(subcommand)]
        action: AssetsAction,
    },
    /// Replace this binary with the latest release (or --version), checked against the release's SHA256SUMS.
    Update(UpdateArgs),
}

#[derive(clap::Args, Debug)]
pub struct UpdateArgs {
    /// Only say whether a newer release is out.
    #[arg(long)]
    pub check: bool,
    /// Install this release (e.g. 0.2.0 or v0.2.0) instead of the latest, even an older one.
    #[arg(long)]
    pub version: Option<String>,
    /// Reinstall even when this is already the latest release.
    #[arg(long)]
    pub force: bool,
}

pub const RUN_EXAMPLES: &str = "\
Examples:
  azaleajs run smoke                                  a scenario (azaleajs list shows them)
  azaleajs run wanderer:3,miner:2 --duration 2m       an ad hoc crowd
  azaleajs run --mix wanderer:3,explorer:1,miner:1 --count 500 --join-rate 20 --threads 8
  azaleajs run ./my-scenario.js --server play.example.net
  azaleajs run survival:50 --rejoin 10s --prometheus-port 9400 --mcp-port 7777
  azaleajs run --mix idle:9,wanderer:1 -n 300 --ramp 25:2m --hold 10m   25 more bots every 2 minutes

Durations are 90s, 2m, 1h, 500ms or plain seconds. Exit status: 0 when the run passed, 1 when it failed or broke,
2 for a command line error.";

/// `--duration 90s`: `ms`, `s`, `m` or `h`, or plain seconds.
pub fn parse_duration(text: &str) -> Result<Duration, String> {
    let text = text.trim();
    let split = text.find(|c: char| c.is_ascii_alphabetic()).unwrap_or(text.len());
    let (number, unit) = text.split_at(split);
    let value: f64 =
        number.trim().parse().map_err(|_| format!("not a duration: {text} (90s, 2m, 1h, 500ms or seconds)"))?;
    if !value.is_finite() || value < 0.0 {
        return Err(format!("not a duration: {text}"));
    }
    let seconds = match unit {
        "" | "s" => value,
        "ms" => value / 1000.0,
        "m" => value * 60.0,
        "h" => value * 3600.0,
        _ => return Err(format!("not a duration: {text} (90s, 2m, 1h, 500ms or seconds)")),
    };
    Ok(Duration::from_secs_f64(seconds))
}

/// `--ramp 25:2m`: bots, then a duration as `--duration` takes it.
pub fn parse_ramp(text: &str) -> Result<azaleajs_js::ramp::Ramp, String> {
    azaleajs_js::ramp::Ramp::parse(text, parse_duration)
}

#[derive(Subcommand)]
pub enum AssetsAction {
    /// Download the client jar (sha1-checked) and extract its assets.
    Fetch {
        #[arg(long)]
        version: Option<String>,
        #[arg(long)]
        dest: Option<PathBuf>,
    },
}

#[derive(Clone, Copy, Debug, Default, ValueEnum)]
pub enum AuthKind {
    #[default]
    Offline,
    Microsoft,
}

/// How each engine runs its ECS systems (`run --ecs`).
#[derive(Clone, Copy, Debug, Default, ValueEnum, PartialEq, Eq)]
pub enum EcsExecutor {
    /// Spread over one compute pool the whole process shares: for a few engines of many bots each.
    #[default]
    Multi,
    /// One after another on the engine's own thread: for many engines of a few bots each (--threads near --count).
    Single,
}

#[derive(Clone, Copy, Debug, Default, ValueEnum, PartialEq, Eq)]
pub enum Edition {
    #[default]
    Java,
    Bedrock,
}

/// How to reach the server and get in.
#[derive(Args, Clone, Debug, Default)]
pub struct ConnectArgs {
    /// Java (azalea) or a headless Bedrock player (offline loopback BDS).
    #[arg(long, value_enum, default_value_t=Edition::Java)]
    pub edition: Edition,
    /// Server address. Java defaults to localhost:25565. Bedrock defaults to 127.0.0.1:19132.
    #[arg(long, env = "AZALEAJS_SERVER", value_name = "HOST[:PORT]")]
    pub server: Option<String>,
    /// How the bots log in: offline (any name, on an offline-mode server) or microsoft (--email).
    #[arg(long, value_enum, default_value_t = AuthKind::Offline)]
    pub auth: AuthKind,
    /// The Microsoft account for --auth microsoft (device-code login, cached).
    #[arg(long)]
    pub email: Option<String>,
    /// Render distance sent to the server, in chunks.
    #[arg(long, default_value_t = 4)]
    pub view_distance: u8,
}

#[derive(Args, Clone, Debug, Default)]
pub struct RunArgs {
    /// A scenario name, an ad hoc crowd `archetype[:count],...`, or a .js/.ts file (a scenario, an archetype class,
    /// or a script that creates its own bots).
    pub spec: Option<String>,

    #[command(flatten)]
    pub connect: ConnectArgs,

    /// A weighted mix `archetype[:weight],...` of --count bots (instead of a spec).
    #[arg(long, value_name = "ARCHETYPE:WEIGHT,...")]
    pub mix: Option<String>,
    /// Bots to run: with --mix the crowd size; with an archetype file or a crowd item without a count, how many run it.
    #[arg(short = 'n', long)]
    pub count: Option<usize>,
    /// Runtime threads; each hosts its share of the bots on an engine of its own.
    #[arg(long, default_value_t = 4)]
    pub threads: usize,
    /// How long the bots play once the last one started joining [default: the scenario's, else 60s]. With a ramp: the
    /// longest the whole run may take from the first join, the ramp stopping where it got to [default: the scenario's,
    /// else no limit].
    #[arg(long, value_parser = parse_duration)]
    pub duration: Option<Duration>,
    /// Join in steps: BOTS more bots every EVERY (25:2m) until the crowd (--count) is in. Step k starts k x EVERY after
    /// the first join; within a step the join gap and --max-logins pace the logins. A crowd's groups are interleaved so
    /// each step has the crowd's shares [default: the scenario's ramp, else all at once].
    #[arg(long, value_name = "BOTS:EVERY", value_parser = parse_ramp)]
    pub ramp: Option<azaleajs_js::ramp::Ramp>,
    /// With a ramp: how long the full crowd plays once the last bot started joining [default: the scenario's, else
    /// one step, EVERY].
    #[arg(long, value_parser = parse_duration)]
    pub hold: Option<Duration>,
    /// Tick as fast as the server's lockstep lets the bots instead of every 50 ms (a server with a ticksync lockstep plugin):
    /// every time in the run is virtual, 50 ms a game tick (--duration, the ramp, the joins, the curve, the scripts'
    /// clocks). Fails at once against a server that does not lockstep [default: the scenario's sprint].
    #[arg(long)]
    pub sprint: bool,
    /// A sample of the curve (players, TPS, ping, kicks by reason, client load) every this long, into the report's
    /// `curve` and a CSV beside it (0: none).
    #[arg(long, value_parser = parse_duration, default_value = "5s")]
    pub curve_every: Duration,
    /// Logins a second [default: the scenario's join gap, else 10].
    #[arg(long, value_name = "PER_SECOND")]
    pub join_rate: Option<f64>,
    /// At most this many logins under way at once; the join gap stretches (x3, x8) while the logins' p99 passes 4 s
    /// (8 s).
    #[arg(long, value_name = "N")]
    pub max_logins: Option<usize>,
    /// Name prefix: the bots are <prefix><index> from 0 [default: the scenario's, else bot_].
    #[arg(long, value_name = "PREFIX")]
    pub name: Option<String>,
    /// Seed for the bots' randomness: each bot gets its own stream, the same from run to run (else Math.random).
    #[arg(long)]
    pub seed: Option<u64>,
    /// Sessions: a bot plays about this long (log-normal), leaves, and comes back after --rejoin.
    #[arg(long, value_parser = parse_duration)]
    pub session: Option<Duration>,
    /// A bot that drops (or fails to join) comes back after about this long; drops are counted, not problems.
    #[arg(long, value_parser = parse_duration)]
    pub rejoin: Option<Duration>,
    /// Any archetype option, as key=value (the value parsed as JSON when it can be), e.g. -o chatEvery=30.
    #[arg(short = 'o', long = "option", value_name = "KEY=VALUE")]
    pub options: Vec<String>,
    /// Folders searched before the bundled scripts (archetypes/, scenarios/, azaleajs/<module> overrides).
    #[arg(long, value_name = "DIR")]
    pub scripts: Vec<PathBuf>,
    /// Reload an edited script in a --scripts folder into the running GOAP brains.
    #[arg(long)]
    pub watch: bool,

    /// Where to write the JSON report [default: .azaleajs/reports/<run>-<time>.json].
    #[arg(long)]
    pub report: Option<PathBuf>,
    /// Print the report as JSON on stdout instead of the summary table.
    #[arg(long)]
    pub json: bool,
    /// No progress line.
    #[arg(long)]
    pub quiet: bool,
    /// How often the progress line is printed.
    #[arg(long, value_parser = parse_duration, default_value = "5s")]
    pub progress_every: Duration,
    /// How often each bot pings the server for rtt (0: never).
    #[arg(long, value_parser = parse_duration, default_value = "5s")]
    pub ping_every: Duration,
    /// SO_RCVBUF for each bot's socket, in bytes [default: the system's].
    #[arg(long, value_name = "BYTES")]
    pub rcvbuf: Option<u32>,
    /// Where each engine runs its ECS systems: `multi` on one compute pool the process shares, `single` on the engine's
    /// own thread. With an engine per bot or two (--threads near --count), `single` saves most of the CPU: `multi` hands
    /// every engine's systems to the shared pool 60 times a second.
    #[arg(long, value_enum, default_value_t = EcsExecutor::Multi)]
    pub ecs: EcsExecutor,
    /// Serve the run's metrics for Prometheus at http://0.0.0.0:<port>/metrics.
    #[arg(long, value_name = "PORT")]
    pub prometheus_port: Option<u16>,
    /// Serve the MCP tools on this run over TCP (newline-delimited JSON-RPC; `azaleajs mcp-bridge` connects stdio).
    #[arg(long, value_name = "PORT")]
    pub mcp_port: Option<u16>,

    /// Open a window that follows the bots (Tab cycles them).
    #[arg(long)]
    pub render: bool,
    /// Save the first Bedrock gameplay frame to a PNG. With Java --render, save a frame and close the window.
    #[arg(long)]
    pub screenshot: Option<PathBuf>,
    /// With --render: close the window after this many frames.
    #[arg(long)]
    pub exit_after_frames: Option<u32>,
    /// Client assets folder [default: ~/.cache/azaleajs/assets, fetched on first use].
    #[arg(long)]
    pub assets: Option<PathBuf>,
}

#[derive(Args, Clone, Debug, Default)]
pub struct ListArgs {
    #[arg(long, value_name = "DIR")]
    pub scripts: Vec<PathBuf>,
    #[arg(long)]
    pub json: bool,
}

#[derive(Subcommand, Clone, Debug)]
pub enum McpAction {
    /// Register `azaleajs mcp` with the coding agents installed here: Claude Code, Codex, opencode, Cursor, Claude
    /// Desktop.
    Install(McpInstallArgs),
    /// Take `azaleajs mcp` out of the agents it was registered with.
    Uninstall(McpUninstallArgs),
}

#[derive(Args, Clone, Debug, Default)]
pub struct McpInstallArgs {
    /// Only these agents, installed or not [default: every one found here].
    #[arg(long, value_enum, value_delimiter = ',', value_name = "AGENT,...")]
    pub agent: Vec<crate::agents::Agent>,
    /// Say what would be run and written, and change nothing.
    #[arg(long)]
    pub dry_run: bool,
    /// Arguments the agents start `azaleajs mcp` with, after `--`: -- --server play.example.net --scripts ./bots
    #[arg(last = true, value_name = "MCP_ARGS")]
    pub mcp_args: Vec<String>,
}

#[derive(Args, Clone, Debug, Default)]
pub struct McpUninstallArgs {
    /// Only these agents [default: every one found here].
    #[arg(long, value_enum, value_delimiter = ',', value_name = "AGENT,...")]
    pub agent: Vec<crate::agents::Agent>,
    /// Say what would be run and written, and change nothing.
    #[arg(long)]
    pub dry_run: bool,
}

#[derive(Args, Clone, Debug, Default)]
pub struct McpArgs {
    #[command(subcommand)]
    pub action: Option<McpAction>,
    #[command(flatten)]
    pub connect: ConnectArgs,
    /// The folder scripts are written to and read from (script_* tools); created at the first tool call when missing.
    #[arg(long, default_value = "scripts")]
    pub scripts: PathBuf,
    #[arg(long, default_value_t = 4)]
    pub threads: usize,
    /// Do not reload an edited script into the running GOAP brains.
    #[arg(long)]
    pub no_watch: bool,
    /// A folder of resource packs (zips, or an unpacked pack) mc_screenshot lays over vanilla's textures.
    #[arg(long, value_name = "DIR")]
    pub resource_packs: Option<PathBuf>,
}

#[derive(Args, Clone, Debug)]
pub struct McpBridgeArgs {
    /// The host of the run's MCP port.
    #[arg(long, default_value = "127.0.0.1")]
    pub host: String,
    /// The run's MCP port (`run --mcp-port`).
    #[arg(long)]
    pub port: u16,
}

#[derive(Args, Clone, Debug, Default)]
pub struct DriveArgs {
    #[command(flatten)]
    pub connect: ConnectArgs,
    /// The driven player's name.
    #[arg(long, default_value = "driven")]
    pub name: String,
    /// Loopback port for the JSON-lines control channel (0 picks one and prints it).
    #[arg(long, default_value_t = 0)]
    pub listen: u16,
    /// A folder of resource packs the screenshot lays over vanilla's textures.
    #[arg(long, value_name = "DIR")]
    pub resource_packs: Option<PathBuf>,
}
