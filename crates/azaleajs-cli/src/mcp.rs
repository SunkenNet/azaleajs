//! `azaleajs mcp`: an MCP server over stdio (newline-delimited JSON-RPC 2.0).
//!
//! What an agent does with it:
//! - drive players by hand (`mc_*`, DrivenPlayer: keys, mouse, look, chat, windows, dialogs, a CPU screenshot);
//! - work with scripts: list and read the bundled ones (worked examples of common use cases), copy one into its own
//!   scripts folder, change it, write new ones, delete them (`script_*`); every run loads them fresh;
//! - start bots that run an archetype, a mix, a scenario or its own script against a server, watch them
//!   (`bots_status`, `bots_logs`), read the report, stop them (`bots_*`);
//! - look into a run: its metrics, the path finder, and the GOAP brains (`metrics_snapshot`, `pathfinder_stats`,
//!   `goap_scripts`, `bot_*`).
//!
//! Every answer is a text content block (JSON for structured answers); a failure is a tool error with the message. An
//! unknown tool is JSON-RPC error -32602. The players and runs connect to `--server` (else AZALEAJS_SERVER, else
//! localhost:25565).
//! `run --mcp-port N` serves the same tools over TCP on the live run (`serve_tcp`), and the scripts folder is
//! watched: an edited script reloads into the running GOAP brains (watch.rs) unless `--no-watch`.
//!
//! The stdio server sleeps until the first `tools/call`: `initialize` and `tools/list` make no scripts folder and start
//! no watcher or engine, since an agent it is registered with (`mcp install`, agents.rs) starts one every session.

use std::collections::BTreeMap;
use std::io::{BufRead, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::Ordering;
use std::sync::{Arc, Weak};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use anyhow::{Context, Result, anyhow, bail};
use azaleajs_engine::metrics::Metrics;
use azaleajs_js::Host;
use azaleajs_js::run::{self, RunOutcome, RunSpec};
use serde_json::{Value, json};

use crate::common;
use crate::options::{ConnectArgs, Edition, McpArgs};

const PROTOCOL_VERSION: &str = "2024-11-05";
const TOOL_TIMEOUT: Duration = Duration::from_secs(150);
fn edition_schema() -> Value {
    json!({"type":"string","enum":["java","bedrock"],"description":"Bedrock uses a headless client for local offline BDS. Defaults to the MCP server's edition."})
}

fn tool_connection(default: &ConnectArgs, input: &Value) -> Result<ConnectArgs> {
    let mut connect = default.clone();
    if let Some(edition) = input.get("edition") {
        connect.edition = match edition.as_str() {
            Some("java") => Edition::Java,
            Some("bedrock") => Edition::Bedrock,
            _ => bail!("expected java or bedrock"),
        };
        if connect.edition != default.edition {
            connect.server = None;
        }
    }
    if let Some(server) = input["server"].as_str() {
        connect.server = Some(server.to_owned());
    }
    Ok(connect)
}

/// bots_run's and bots_play's longest run, in seconds.
const RUN_SECONDS_MAX: f64 = 3600.0;

/// The runs going on, for the script watcher to reload into.
type LiveHosts = Arc<parking_lot::Mutex<Vec<Weak<Host>>>>;

struct RunHandle {
    host: Arc<Host>,
    thread: Option<JoinHandle<Result<RunOutcome>>>,
    outcome: Option<std::result::Result<RunOutcome, String>>,
    started: Instant,
    description: String,
}

struct Server {
    connect: ConnectArgs,
    scripts: PathBuf,
    threads: usize,
    driver: Option<Host>,
    runs: BTreeMap<u32, RunHandle>,
    next_run: u32,
    live: LiveHosts,
    /// Until the first tool call: `scripts` is as it was given, and nothing was made or started for it.
    asleep: bool,
    /// Whether waking starts the scripts watcher.
    watch: bool,
    watcher: Option<crate::watch::Watcher>,
}

fn tool(name: &str, description: &str, properties: Value, required: &[&str]) -> Value {
    json!({
        "name": name,
        "description": description,
        "inputSchema": { "type": "object", "properties": properties, "required": required },
    })
}

fn player() -> Value {
    json!({ "type": "string", "description": "the player name, as given to mc_launch" })
}

/// bots_run's and bots_play's ramp: `ramp`, `hold_seconds`, and what `seconds` means with one.
fn with_ramp(mut properties: Value) -> Value {
    properties["edition"] = edition_schema();
    properties["seconds"] = json!({ "type": "number", "minimum": 1, "maximum": RUN_SECONDS_MAX, "description": format!(
        "how long the bots play once the last one started joining (default: the scenario's, else 60); with a ramp (ramp, or the scenario's), the longest the whole run may take from the first join (default: the scenario's, else {RUN_SECONDS_MAX}). Never more than {RUN_SECONDS_MAX}."
    ) });
    properties["ramp"] = json!({ "type": "string", "description": "join in steps 'BOTS:EVERY' (e.g. '10:2m': 10 more bots every 2 minutes until the crowd is in); the report gets a curve (players, TPS, ping, kicks by reason, client load every 5 s) and bots_play writes it as a CSV beside the report" });
    properties["hold_seconds"] = json!({ "type": "number", "minimum": 0, "description": "with ramp: how long the full crowd plays once the last bot started joining (default: one step)" });
    properties["sprint"] = json!({ "type": "boolean", "description": "tick as fast as the server's lockstep lets the bots (a server with a ticksync lockstep plugin) instead of every 50 ms; seconds, the ramp and every script clock are then game time (50 ms a tick), the hour's cap stays wall time; fails at once against a server that does not lockstep (default: the scenario's)" });
    properties
}

fn tools() -> Vec<Value> {
    let keys = "Movement: W A S D, SPACE (jump), SHIFT (sneak), CTRL (sprint); Q drops the held stack; 1 to 9 pick a hotbar slot.";
    let run_id = json!({ "type": "integer", "description": "the run id bots_run returned (default: the newest run)" });
    let username = json!({ "type": "string", "description": "a bot of the run" });
    vec![
        tool(
            "mc_launch",
            "Join as a Java or Bedrock test player. Returns once it has spawned. server (host:port) picks the server, else the one the MCP was started for.",
            json!({ "player": player(), "edition":edition_schema(), "server": { "type": "string" }, "handshake_host": { "type": "string", "description": "the host the handshake names instead of the server's, for a proxy that reads a login ticket from it" } }),
            &["player"],
        ),
        tool("mc_close", "Disconnect a player.", json!({ "player": player() }), &["player"]),
        tool("mc_players", "List the players this MCP has on the server, with their positions.", json!({}), &[]),
        tool(
            "mc_state",
            "Position, rotation, dimension, game mode, health, food, held item and hotbar slot, the block in reach under the crosshair, loaded chunks and entity count.",
            json!({ "player": player() }),
            &["player"],
        ),
        tool(
            "mc_particles",
            "Read live Bedrock particle emitters, sample world positions and draw counts.",
            json!({"player":player()}),
            &["player"],
        ),
        tool(
            "mc_record_start",
            "Record this Bedrock view in .azaleajs/media using FFmpeg.",
            json!({"player":player(),"fps":{"type":"integer","minimum":1,"maximum":60}}),
            &["player"],
        ),
        tool("mc_record_stop", "Finish recording and return the MP4 path.", json!({"player":player()}), &["player"]),
        tool(
            "mc_screenshot",
            "Bedrock returns the CPU-rendered PNG of blocks, client entity models from the server's resource packs (geometry, textures, animation controllers; the collision box when a model does not resolve) and pack particles, and a line listing each actor's drawn pixels and visible bones. Java is drawn from the blocks and entities its client knows (block models and textures, --resource-packs laid over vanilla; no GUI or HUD: mc_window reads an open menu, mc_hud the HUD): a PNG, plus where it stands and what it looks at.",
            json!({ "player": player(), "width": { "type": "integer", "minimum": 64, "maximum": 1280, "default": 640 }, "height": { "type": "integer", "minimum": 64, "maximum": 720, "default": 360 } }),
            &["player"],
        ),
        tool(
            "mc_goto",
            "Walk to a position with the path finder, until within a block of it or a minute passes.",
            json!({ "player": player(), "x": { "type": "number" }, "y": { "type": "number" }, "z": { "type": "number" } }),
            &["player", "x", "z"],
        ),
        tool("mc_stop", "Stop walking and release every held key.", json!({ "player": player() }), &["player"]),
        tool(
            "mc_chat",
            "Send a chat message; a leading / runs it as a command. Read the answer with mc_chat_log.",
            json!({ "player": player(), "message": { "type": "string" } }),
            &["player", "message"],
        ),
        tool(
            "mc_chat_log",
            "Chat and system messages shown to the player, oldest first.",
            json!({ "player": player(), "limit": { "type": "integer", "minimum": 1, "maximum": 200, "default": 30 } }),
            &["player"],
        ),
        tool(
            "mc_key",
            &format!("Press, release or tap a key. {keys}"),
            json!({ "player": player(), "key": { "type": "string" }, "action": { "type": "string", "enum": ["press", "release", "tap"], "default": "tap" } }),
            &["player", "key"],
        ),
        tool(
            "mc_mouse",
            "Right-click uses an entity, block or held item. Left-click swings on Bedrock and hits or breaks on Java. windowOpened gives the title of a window the click opened.",
            json!({ "player": player(), "button": { "type": "string", "enum": ["left", "right"] } }),
            &["player", "button"],
        ),
        tool(
            "mc_look",
            "Turn the view. Absolute by default (yaw 0 = south/+z, 90 = west/-x, 180 = north, -90 = east; pitch 90 = down, -90 = up); relative adds to the current angles.",
            json!({ "player": player(), "yaw": { "type": "number" }, "pitch": { "type": "number", "default": 0 }, "relative": { "type": "boolean", "default": false } }),
            &["player", "yaw"],
        ),
        tool(
            "mc_scroll",
            "Pick a hotbar slot (0 to 8).",
            json!({ "player": player(), "slot": { "type": "integer", "minimum": 0, "maximum": 8 } }),
            &["player", "slot"],
        ),
        tool(
            "mc_block",
            "The block state at a position as this player's client knows it.",
            json!({ "player": player(), "x": { "type": "number" }, "y": { "type": "number" }, "z": { "type": "number" } }),
            &["player", "x", "y", "z"],
        ),
        tool(
            "mc_window",
            "The open window: title, type, size and its filled slots (slot, name, label, lore, count), the cursor, or { open: false }. inventory: true adds the player's own slots.",
            json!({ "player": player(), "inventory": { "type": "boolean", "default": false } }),
            &["player"],
        ),
        tool(
            "mc_click_slot",
            "Click a slot of the open window (or the inventory): left, right, or shift. Waits up to a second for the server's answer and returns it, the window afterwards and new chat.",
            json!({ "player": player(), "slot": { "type": "integer", "minimum": 0 }, "button": { "type": "string", "enum": ["left", "right"], "default": "left" }, "shift": { "type": "boolean", "default": false } }),
            &["player", "slot"],
        ),
        tool("mc_close_window", "Close the open window, as Escape does.", json!({ "player": player() }), &["player"]),
        tool(
            "mc_hud",
            "The HUD as text: sidebar, tab list, last title/subtitle/action bar, boss bars.",
            json!({ "player": player() }),
            &["player"],
        ),
        tool(
            "mc_dialog",
            "The open dialog as text: title, body, inputs and buttons with what each does; or { open: false }.",
            json!({ "player": player() }),
            &["player"],
        ),
        tool(
            "mc_dialog_click",
            "Press a dialog button (number or label) after setting inputs by key. Returns what the click did, the dialog afterwards and new chat.",
            json!({ "player": player(), "button": { "type": ["integer", "string"] }, "values": { "type": "object", "default": {} } }),
            &["player", "button"],
        ),
        tool("mc_dialog_close", "Close the open dialog as Escape does.", json!({ "player": player() }), &["player"]),
        tool(
            "mc_wait_for",
            "Wait until a chat line matches chat (case-insensitive regex), a window opens, a dialog is shown, or the player comes near a point; at most seconds.",
            json!({ "player": player(), "chat": { "type": "string" }, "window": { "type": "boolean", "default": false }, "dialog": { "type": "boolean", "default": false }, "near": { "type": "object", "properties": { "x": { "type": "number" }, "y": { "type": "number" }, "z": { "type": "number" }, "distance": { "type": "number", "default": 2 } } }, "seconds": { "type": "number", "minimum": 1, "maximum": 60, "default": 10 } }),
            &["player"],
        ),
        tool(
            "mc_entities",
            "Entities near the player, nearest first: id, type, name and position. On Bedrock also the synced variant and properties and the client model: animation controller states, landmarks (bone pivots in world coordinates) and resolution problems.",
            json!({ "player": player(), "limit": { "type": "integer", "minimum": 1, "maximum": 200, "default": 20 } }),
            &["player"],
        ),
        tool(
            "bots_list",
            "The archetypes and scenarios a run can use: the bundled ones (worked examples you can read with script_read and copy with script_copy) and your scripts folder's.",
            json!({}),
            &[],
        ),
        tool(
            "bots_run",
            "Start bots in the background and return a run id at once. bots is a scenario name, an ad hoc crowd 'archetype[:count],...', or a script file (e.g. one you wrote with script_write: 'archetypes/my-miner.js' resolves in your scripts folder); or give mix 'archetype:weight,...' with count. Watch with bots_status / bots_logs, stop with bots_stop, read bots_report.",
            with_ramp(
                json!({ "bots": { "type": "string" }, "mix": { "type": "string" }, "count": { "type": "integer", "minimum": 1 }, "seconds": { "type": "number", "minimum": 1, "maximum": RUN_SECONDS_MAX, "default": 60 }, "server": { "type": "string" }, "threads": { "type": "integer", "minimum": 1, "maximum": 64 }, "join_rate": { "type": "number", "exclusiveMinimum": 0, "description": "logins a second (default: the scenario's, else 10)" }, "options": { "type": "object", "description": "archetype options for every bot (e.g. { \"radius\": 8 })" } }),
            ),
            &[],
        ),
        tool(
            "bots_play",
            "Like bots_run, but wait for the end: returns passed, the summary table (every problem a player should never see) and the JSON report's path (.azaleajs/reports/).",
            with_ramp(
                json!({ "bots": { "type": "string" }, "mix": { "type": "string" }, "count": { "type": "integer", "minimum": 1 }, "seconds": { "type": "number", "minimum": 1, "maximum": RUN_SECONDS_MAX, "default": 60 }, "server": { "type": "string" }, "threads": { "type": "integer", "minimum": 1, "maximum": 64 }, "join_rate": { "type": "number", "exclusiveMinimum": 0 }, "options": { "type": "object" } }),
            ),
            &[],
        ),
        tool(
            "bots_status",
            "A run's state (running, passed, failed or broken), each bot's archetype, current step, position, health and whether it is online, and the counters so far.",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool(
            "bots_logs",
            "A run's log lines after `since` (chat the bots saw, joins, problems, errors), newest last; filter by bot or kind (chat, problem, error, join, ended).",
            json!({ "run": run_id.clone(), "since": { "type": "integer", "default": 0 }, "limit": { "type": "integer", "default": 100 }, "bot": { "type": "string" }, "kind": { "type": "string" } }),
            &[],
        ),
        tool(
            "bots_report",
            "The run's report (JSON and the summary table); while it runs, the report so far.",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool(
            "bots_stop",
            "Stop a run's bots (their teardown runs) and wait for the report.",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool("bots_runs", "Every run this MCP has, newest last.", json!({}), &[]),
        tool("script_list", "The files in your scripts folder, by path.", json!({}), &[]),
        tool(
            "script_bundled",
            "Bundled scripts (azaleajs:... specifiers: the library modules, every archetype and scenario, examples), each with what it is about.",
            json!({}),
            &[],
        ),
        tool(
            "script_read",
            "A script's source as text: a file in your scripts folder by relative path, or a bundled one by specifier (azaleajs:archetypes/miner, azaleajs:player).",
            json!({ "name": { "type": "string" } }),
            &["name"],
        ),
        tool(
            "script_write",
            "Write (or replace) a file in your scripts folder (a name with no extension gets .ts). archetypes/<x>.js holds archetype classes, scenarios/<x>.js scenarios, goals/<facet>/<x>.js goals, reactions/<x>.js reactions, classes/<x>.js class rules (a later id wins), azaleajs/<x>.js overrides the bundled azaleajs:<x>. The next bots_run loads it; running GOAP brains reload it.",
            json!({ "name": { "type": "string" }, "content": { "type": "string" } }),
            &["name", "content"],
        ),
        tool(
            "script_copy",
            "Copy a bundled script into your scripts folder to change it (default: the same relative path, which overrides the bundled one; give `to` for a new name).",
            json!({ "from": { "type": "string" }, "to": { "type": "string" } }),
            &["from"],
        ),
        tool(
            "script_delete",
            "Delete a file from your scripts folder.",
            json!({ "name": { "type": "string" } }),
            &["name"],
        ),
        tool(
            "script_check",
            "Load a script (bundled or yours) and report what it exports, or the syntax / import error.",
            json!({ "name": { "type": "string" } }),
            &["name"],
        ),
        tool("types_snapshot", "The TypeScript declarations of the script API (azaleajs.d.ts).", json!({}), &[]),
        tool(
            "metrics_snapshot",
            "A run's metrics: bots in play, connects, logins, spawns, disconnects, kicks, errors, packets, path and plan searches, login, path and plan latencies, kicks by reason, client ticks given up, memory, and over the last 10 to 20 s the server TPS, rtt and ack p50/p99, client tick p99 and CPU.",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool(
            "pathfinder_stats",
            "A run's path finder: searches under way and the totals (requests, successes, failures, cancels).",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool(
            "goap_scripts",
            "The GOAP goals, actions, sensors and controllers your scripts registered (azaleajs:goap).",
            json!({ "run": run_id.clone() }),
            &[],
        ),
        tool(
            "bot_facts",
            "A GOAP bot's blackboard: the predicates that hold and the facts, what the planner sees.",
            json!({ "run": run_id.clone(), "username": username.clone() }),
            &["username"],
        ),
        tool(
            "bot_goals",
            "A bot's goals: a GOAP bot's with their insistence and whether each is satisfied; a goal-pursuing bot's (survival) with weight, params, score now and whether done.",
            json!({ "run": run_id.clone(), "username": username.clone() }),
            &["username"],
        ),
        tool(
            "bot_actions",
            "A GOAP bot's actions with whether their preconditions hold and their cost.",
            json!({ "run": run_id.clone(), "username": username.clone() }),
            &["username"],
        ),
        tool(
            "bot_current",
            "A bot's current goal, plan and step (a survival bot's also its need-tree, progress and recent log).",
            json!({ "run": run_id.clone(), "username": username.clone() }),
            &["username"],
        ),
        tool(
            "bot_set_goal",
            "Force a bot's goal; a goal-pursuing bot (survival) takes `params`, e.g. {\"item\": \"iron_pickaxe\"} for obtain or {\"class\": \"hostile\", \"tier\": [1, 4]} for hunt.",
            json!({ "run": run_id.clone(), "username": username.clone(), "goal_id": { "type": "string" }, "params": { "type": "object" } }),
            &["username", "goal_id"],
        ),
        tool(
            "bot_clear_goal",
            "Clear a forced goal.",
            json!({ "run": run_id.clone(), "username": username.clone() }),
            &["username"],
        ),
        tool(
            "bot_path_to",
            "Send a GOAP bot to x, z.",
            json!({ "run": run_id.clone(), "username": username.clone(), "x": { "type": "number" }, "z": { "type": "number" }, "arrival_radius": { "type": "number", "default": 1.5 } }),
            &["username", "x", "z"],
        ),
        tool(
            "bot_cancel",
            "Stop a GOAP bot's walk and plan.",
            json!({ "run": run_id.clone(), "username": username }),
            &["username"],
        ),
        tool("bot_predicates", "The GOAP predicate names.", json!({ "run": run_id }), &[]),
    ]
}

fn text_result(value: &Value) -> Value {
    let text = match value {
        Value::String(text) => text.clone(),
        other => serde_json::to_string_pretty(other).unwrap_or_default(),
    };
    json!({ "content": [{ "type": "text", "text": text }], "isError": false })
}

fn error_result(message: &str) -> Value {
    json!({ "content": [{ "type": "text", "text": message }], "isError": true })
}

/// A tool name this server does not have (JSON-RPC error -32602).
#[derive(Debug)]
struct UnknownTool(String);

impl std::fmt::Display for UnknownTool {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "unknown tool: {}", self.0)
    }
}

impl std::error::Error for UnknownTool {}

fn known_tool(name: &str) -> bool {
    tools().iter().any(|tool| tool["name"] == name)
}

impl Server {
    fn new(connect: ConnectArgs, scripts: PathBuf, threads: usize) -> Server {
        Server {
            connect,
            scripts,
            threads,
            driver: None,
            runs: BTreeMap::new(),
            next_run: 1,
            live: Default::default(),
            asleep: false,
            watch: false,
            watcher: None,
        }
    }

    /// A server that has done nothing yet: an agent starts one with every session and most never call a tool. The
    /// first tool call wakes it.
    fn asleep(connect: ConnectArgs, scripts: PathBuf, threads: usize, watch: bool) -> Server {
        Server { asleep: true, watch, ..Server::new(connect, scripts, threads) }
    }

    /// The scripts folder made and resolved, and its watcher started. Once.
    fn wake(&mut self) -> Result<()> {
        if !self.asleep {
            return Ok(());
        }
        std::fs::create_dir_all(&self.scripts)
            .with_context(|| format!("creating the scripts folder {}", self.scripts.display()))?;
        self.scripts = std::fs::canonicalize(&self.scripts)?;
        if self.watch {
            let live = self.live.clone();
            self.watcher =
                Some(crate::watch::watch(vec![self.scripts.clone()], move |changes| reload_live(&live, changes))?);
        }
        self.asleep = false;
        Ok(())
    }

    fn driver(&mut self) -> Result<&Host> {
        if self.driver.is_none() {
            let started = common::start(1, vec![self.scripts.clone()], self.scripts.clone(), None)?;
            started.host.shared.capture_console.store(true, Ordering::Relaxed);
            let host = started.host;
            *host.shared.connection.write() = common::connection(&self.connect)?;
            *host.shared.settings.write() = common::settings(None, false);
            host.call(0, "__azaleajs_import", json!({ "specifier": "azaleajs:mc" }), TOOL_TIMEOUT)?;
            self.driver = Some(host);
        }
        Ok(self.driver.as_ref().expect("driver started"))
    }

    /// The name resolved in the scripts folder and normalized; one that ends up outside it (`../x`, an absolute path
    /// elsewhere) is `path escapes scripts directory: <name>`.
    fn scripts_path(&self, name: &str) -> Result<PathBuf> {
        let mut resolved = self.scripts.clone();
        for part in Path::new(name).components() {
            match part {
                std::path::Component::RootDir | std::path::Component::Prefix(_) => resolved = PathBuf::from("/"),
                std::path::Component::ParentDir => {
                    resolved.pop();
                }
                std::path::Component::CurDir => {}
                std::path::Component::Normal(part) => resolved.push(part),
            }
        }
        if !resolved.starts_with(&self.scripts) || resolved == self.scripts {
            bail!("path escapes scripts directory: {name}");
        }
        Ok(resolved)
    }

    /// The run a tool names (`run`), else the newest.
    fn run_id(&self, input: &Value) -> Result<u32> {
        match input.get("run") {
            None | Some(Value::Null) => {
                self.runs.keys().last().copied().ok_or_else(|| anyhow!("no run yet; start one with bots_run"))
            }
            Some(given) => given
                .as_u64()
                .and_then(|id| u32::try_from(id).ok())
                .filter(|id| self.runs.contains_key(id))
                .ok_or_else(|| anyhow!("no run {given}")),
        }
    }

    fn run_entry(&mut self, input: &Value) -> Result<(u32, &mut RunHandle)> {
        let id = self.run_id(input)?;
        let handle = self.runs.get_mut(&id).ok_or_else(|| anyhow!("no run {id}"))?;
        Ok((id, handle))
    }

    fn start_run(&mut self, input: &Value) -> Result<u32> {
        let seconds = input.get("seconds").and_then(Value::as_f64);
        if seconds.is_some_and(|seconds| !(1.0..=RUN_SECONDS_MAX).contains(&seconds)) {
            bail!("seconds is 1 to {RUN_SECONDS_MAX}");
        }
        let ramp = match input.get("ramp").and_then(Value::as_str) {
            Some(text) => Some(crate::options::parse_ramp(text).map_err(|error| anyhow!(error))?),
            None => None,
        };
        let hold = input.get("hold_seconds").and_then(Value::as_f64);
        if hold.is_some_and(|hold| !(0.0..=RUN_SECONDS_MAX).contains(&hold)) {
            bail!("hold_seconds is 0 to {RUN_SECONDS_MAX}");
        }
        let mix = input.get("mix").and_then(Value::as_str).map(str::to_owned);
        let bots = input.get("bots").and_then(Value::as_str).map(str::to_owned);
        if mix.is_none() && bots.is_none() {
            bail!("give bots (a scenario, an archetype crowd or a script) or mix");
        }
        let connect = tool_connection(&self.connect, input)?;
        let threads =
            input.get("threads").and_then(Value::as_u64).map(|threads| threads as usize).unwrap_or(self.threads);
        let started = common::start(
            threads.clamp(1, common::THREADS_MAX),
            vec![self.scripts.clone()],
            self.scripts.clone(),
            None,
        )?;
        started.host.shared.capture_console.store(true, Ordering::Relaxed);
        let host = Arc::new(started.host);
        *host.shared.connection.write() = common::connection(&connect)?;
        let mut settings = common::settings(None, false);
        if let Some(options) = input.get("options").and_then(Value::as_object) {
            for (key, value) in options {
                settings["options"][key] = value.clone();
            }
        }
        *host.shared.settings.write() = settings;
        let spec = RunSpec {
            spec: bots.clone(),
            count: input.get("count").and_then(Value::as_u64).map(|count| count as usize).or(mix.as_ref().map(|_| 1)),
            mix: mix.clone(),
            // Without seconds: the scenario's duration, else 60 s of play; with a ramp (this one or the scenario's)
            // the scenario's limit, else none but the hour.
            duration: seconds.map(Duration::from_secs_f64),
            ramp,
            hold: hold.map(Duration::from_secs_f64),
            limit: Some(Duration::from_secs_f64(RUN_SECONDS_MAX)),
            join_rate: input.get("join_rate").and_then(Value::as_f64).filter(|rate| *rate > 0.0),
            sprint: input.get("sprint").and_then(Value::as_bool),
            progress: false,
            ..Default::default()
        };
        let description = bots.or(mix).unwrap_or_default();
        self.live.lock().push(Arc::downgrade(&host));
        let worker_host = host.clone();
        let thread = std::thread::Builder::new()
            .name("azaleajs-mcp-run".to_owned())
            .spawn(move || run::run(&worker_host, &spec, |line| worker_host.shared.log("", "run", line)))?;
        let id = self.next_run;
        self.next_run += 1;
        self.runs
            .insert(id, RunHandle { host, thread: Some(thread), outcome: None, started: Instant::now(), description });
        Ok(id)
    }

    fn settle(handle: &mut RunHandle) {
        if handle.outcome.is_none()
            && let Some(thread) = &handle.thread
            && thread.is_finished()
        {
            let thread = handle.thread.take().expect("thread present");
            handle.outcome = Some(match thread.join() {
                Ok(Ok(outcome)) => Ok(outcome),
                Ok(Err(error)) => Err(format!("{error:#}")),
                Err(_) => Err("the run panicked".to_owned()),
            });
        }
    }

    fn run_state(handle: &mut RunHandle) -> &'static str {
        Self::settle(handle);
        match &handle.outcome {
            // A run served by `run --mcp-port` has no thread here: it runs until it stops.
            None if handle.thread.is_some() || !handle.host.shared.stopping.load(Ordering::Relaxed) => "running",
            None => "stopped",
            Some(Ok(outcome)) if outcome.passed => "passed",
            Some(Ok(_)) => "failed",
            Some(Err(_)) => "broken",
        }
    }

    fn bot_statuses(host: &Host) -> Vec<Value> {
        let mut out = Vec::new();
        for index in 0..host.runtimes.len() {
            if let Ok(Value::Array(list)) = host.call(index, "__azaleajs_botStatus", json!({}), Duration::from_secs(10))
            {
                out.extend(list);
            }
        }
        out
    }

    /// A GOAP tool, answered by the runtime whose brain has the bot (azaleajs:goap's `__azaleajs_goapTool`; null from
    /// a runtime without it).
    fn goap_call(&mut self, tool: &str, input: &Value) -> Result<Value> {
        let id = self.run_id(input)?;
        let host = self.runs[&id].host.clone();
        let timeout = Duration::from_secs(10);
        let tool = if tool == "goap_scripts" { "script_goals" } else { tool };
        for index in 0..host.runtimes.len() {
            // A run without GOAP bots has not loaded azaleajs:goap; loading it (once, cached) lets it answer anyway.
            host.call(index, "__azaleajs_import", json!({ "specifier": "azaleajs:goap" }), timeout)?;
            match host.call(index, "__azaleajs_goapTool", json!({ "tool": tool, "input": input }), timeout)? {
                Value::Null => continue,
                value => return Ok(value),
            }
        }
        let username = input.get("username").and_then(Value::as_str).unwrap_or_default();
        bail!("no GOAP bot {username} in run {id}")
    }

    fn call(&mut self, name: &str, input: &Value) -> Result<Value> {
        if !known_tool(name) {
            return Err(anyhow::Error::new(UnknownTool(name.to_owned())));
        }
        self.wake()?;
        let value = self.call_tool(name, input)?;
        if value.get("content").is_some() && value.get("isError").is_some() {
            return Ok(value);
        }
        Ok(text_result(&value))
    }

    fn call_tool(&mut self, name: &str, input: &Value) -> Result<Value> {
        if name.starts_with("mc_") {
            let mut args = input.clone();
            if name == "mc_record_start" {
                let stamp = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)?.as_nanos();
                args["path"] = json!(format!(".azaleajs/media/bedrock-{stamp}.mp4"));
            }
            let connect = if name == "mc_launch" {
                Some(common::connection(&tool_connection(&self.connect, input)?)?)
            } else {
                None
            };
            let driver = self.driver()?;
            // Only spawning reads the route. Existing players retain their own backend.
            let prior = connect.map(|c| std::mem::replace(&mut *driver.shared.connection.write(), c));
            let result = driver.call(0, "__azaleajs_mc", json!({"tool":name,"input":args}), TOOL_TIMEOUT);
            if let Some(prior) = prior {
                *driver.shared.connection.write() = prior;
            }
            let value = result?;
            if let Some(pngs) = value.get("pngs").and_then(Value::as_array) {
                let mut content = vec![
                    json!({ "type": "text", "text": value.get("text").and_then(Value::as_str).unwrap_or_default() }),
                ];
                for png in pngs {
                    content.push(json!({ "type": "image", "data": png, "mimeType": "image/png" }));
                }
                return Ok(json!({ "content": content, "isError": false }));
            }
            return Ok(value);
        }
        let value = match name {
            "bots_list" => {
                let started = common::start(1, vec![self.scripts.clone()], self.scripts.clone(), None)?;
                started.host.shared.capture_console.store(true, Ordering::Relaxed);
                *started.host.shared.settings.write() = common::settings(None, false);
                run::prepare(&started.host)?;
                started.host.call(0, "__azaleajs_catalog", json!({}), TOOL_TIMEOUT)?
            }
            "bots_run" => {
                let id = self.start_run(input)?;
                json!({ "run": id, "state": "running", "next": "bots_status / bots_logs to watch it, bots_stop to end it early, bots_report for the result" })
            }
            "bots_play" => self.play(input)?,
            "bots_status" => {
                let (id, handle) = self.run_entry(input)?;
                let state = Self::run_state(handle);
                let report = handle.host.shared.report.lock().to_json(&handle.host.shared.allow.read());
                let bots = if state == "running" { Self::bot_statuses(&handle.host) } else { Vec::new() };
                json!({
                    "run": id,
                    "bots": handle.description,
                    "state": state,
                    "seconds": handle.started.elapsed().as_secs(),
                    "online": handle.host.shared.engine.stats.online.load(Ordering::Relaxed),
                    "botStatus": bots,
                    "counters": report["counters"],
                    "problems": report["problems"],
                    "error": match &handle.outcome { Some(Err(error)) => json!(error), _ => Value::Null },
                })
            }
            "bots_logs" => {
                let (id, handle) = self.run_entry(input)?;
                let since = input.get("since").and_then(Value::as_u64).unwrap_or(0);
                let limit = input.get("limit").and_then(Value::as_u64).unwrap_or(100) as usize;
                let bot = input.get("bot").and_then(Value::as_str);
                let kind = input.get("kind").and_then(Value::as_str);
                let lines = handle.host.shared.log_since(since, limit, bot, kind);
                let next = lines.last().map(|line| line.seq).unwrap_or(since);
                json!({ "run": id, "lines": lines, "next": next })
            }
            "bots_report" => {
                let (id, _) = self.run_entry(input)?;
                self.report(id)?
            }
            "bots_stop" => {
                let (id, handle) = self.run_entry(input)?;
                handle.host.shared.stopping.store(true, Ordering::Relaxed);
                let limit = Instant::now() + Duration::from_secs(90);
                while handle.thread.is_some() && Self::run_state(handle) == "running" && Instant::now() < limit {
                    std::thread::sleep(Duration::from_millis(200));
                }
                self.report(id)?
            }
            "bots_runs" => {
                let mut list = Vec::new();
                for (id, handle) in self.runs.iter_mut() {
                    let state = Self::run_state(handle);
                    list.push(json!({ "run": id, "bots": handle.description, "state": state, "seconds": handle.started.elapsed().as_secs() }));
                }
                json!(list)
            }
            "script_list" => {
                if !self.scripts.is_dir() {
                    bail!("scripts folder does not exist: {}", self.scripts.display());
                }
                let mut files = Vec::new();
                list_files(&self.scripts, &self.scripts, &mut files);
                let mut names: Vec<String> =
                    files.iter().filter_map(|file| file["name"].as_str().map(str::to_owned)).collect();
                names.sort();
                json!(names)
            }
            "script_bundled" => {
                let mut bundled = Vec::new();
                for folder in
                    ["azaleajs", "archetypes", "scenarios", "goals", "reactions", "classes", "examples", "types"]
                {
                    for (path, source) in azaleajs_js::modules::bundled_folder(folder) {
                        let specifier = match folder {
                            "azaleajs" => format!("azaleajs:{}", path.trim_start_matches("azaleajs/")),
                            _ => format!("azaleajs:{path}"),
                        };
                        let summary = source
                            .lines()
                            .take_while(|line| line.starts_with("//"))
                            .map(|line| line.trim_start_matches("//").trim())
                            .collect::<Vec<_>>()
                            .join(" ");
                        bundled
                            .push(json!({ "name": specifier, "about": summary.chars().take(240).collect::<String>() }));
                    }
                }
                json!(bundled)
            }
            // The source as text, or `script not found: <name>`.
            "script_read" => {
                let name = input.get("name").and_then(Value::as_str).unwrap_or_default();
                if name.starts_with("azaleajs:") {
                    match azaleajs_js::modules::bundled_path(name)
                        .and_then(|path| azaleajs_js::modules::bundled_source(&path))
                    {
                        Some((_, source)) => json!(source),
                        None => json!(format!("script not found: {name}")),
                    }
                } else {
                    let path = self.scripts_path(name)?;
                    match std::fs::read_to_string(&path) {
                        Ok(source) => json!(source),
                        Err(_) => json!(format!("script not found: {name}")),
                    }
                }
            }
            // A name without a script extension gets `.ts`; written to `<file>.tmp` and moved over.
            "script_write" => {
                let mut name = input.get("name").and_then(Value::as_str).unwrap_or_default().to_owned();
                let content = input.get("content").and_then(Value::as_str).unwrap_or_default();
                let has_extension =
                    [".ts", ".mts", ".js", ".mjs", ".json"].iter().any(|extension| name.ends_with(extension));
                if !has_extension {
                    name.push_str(".ts");
                }
                let path = self.scripts_path(&name)?;
                if let Some(parent) = path.parent() {
                    std::fs::create_dir_all(parent)?;
                }
                let mut temporary = path.clone().into_os_string();
                temporary.push(".tmp");
                std::fs::write(&temporary, content)?;
                std::fs::rename(&temporary, &path)?;
                json!(format!("wrote {name} ({} chars)", content.encode_utf16().count()))
            }
            "script_copy" => {
                let from = input.get("from").and_then(Value::as_str).context("from")?;
                let path = azaleajs_js::modules::bundled_path(from)
                    .ok_or_else(|| anyhow!("from is an azaleajs: specifier"))?;
                let (file, source) =
                    azaleajs_js::modules::bundled_source(&path).ok_or_else(|| anyhow!("no bundled {from}"))?;
                let target = match input.get("to").and_then(Value::as_str) {
                    Some(to) => to.to_owned(),
                    None => file.clone(),
                };
                let destination = self.scripts_path(&target)?;
                if let Some(parent) = destination.parent() {
                    std::fs::create_dir_all(parent)?;
                }
                std::fs::write(&destination, &source)?;
                let note = if input.get("to").is_none() {
                    format!("this file now overrides {from} in every run")
                } else {
                    "change its static id so it does not replace the bundled archetype, unless that is what you want"
                        .to_owned()
                };
                json!({ "copied": from, "to": destination, "note": note })
            }
            // `deleted <name>` or `not found: <name>`.
            "script_delete" => {
                let name = input.get("name").and_then(Value::as_str).unwrap_or_default();
                let path = self.scripts_path(name)?;
                match std::fs::remove_file(&path) {
                    Ok(()) => json!(format!("deleted {name}")),
                    Err(_) => json!(format!("not found: {name}")),
                }
            }
            "script_check" => {
                let name = input.get("name").and_then(Value::as_str).context("name")?;
                let specifier = if name.starts_with("azaleajs:") {
                    name.to_owned()
                } else {
                    self.scripts_path(name)?.to_string_lossy().to_string()
                };
                let started = common::start(1, vec![self.scripts.clone()], self.scripts.clone(), None)?;
                started.host.shared.capture_console.store(true, Ordering::Relaxed);
                *started.host.shared.connection.write() = common::connection(&self.connect)?;
                match started.host.call(0, "__azaleajs_import", json!({ "specifier": specifier }), TOOL_TIMEOUT) {
                    Ok(exports) => json!({ "ok": true, "exports": exports }),
                    Err(error) => json!({ "ok": false, "error": format!("{error:#}") }),
                }
            }
            "types_snapshot" => {
                let (_, text) = azaleajs_js::modules::bundled_source("types/azaleajs.d.ts")
                    .ok_or_else(|| anyhow!("no bundled types"))?;
                json!(text)
            }
            "metrics_snapshot" => {
                let id = self.run_id(input)?;
                let metrics = Metrics::of(&self.runs[&id].host.shared.engine.stats);
                let latency = |times: &azaleajs_engine::stats::JoinTimes| json!({ "p99": times.p99_ms, "avg": times.avg_ms, "max": times.max_ms });
                json!({
                    "run": id,
                    "in_play": metrics.in_play,
                    "connect_attempts": metrics.connect_attempts,
                    "logins": metrics.logins_completed,
                    "spawns": metrics.spawns,
                    "disconnects": metrics.disconnects,
                    "reconnects": metrics.reconnects,
                    "kicks": metrics.kicks,
                    "errors": metrics.errors,
                    "position_packets": metrics.position_packets_sent,
                    "pathfinder": { "searches": metrics.pathfinder_invocations, "failures": metrics.pathfinder_failures },
                    "planner": { "searches": metrics.planner_invocations, "failures": metrics.planner_failures },
                    "place_attempts": metrics.place_attempts,
                    "break_attempts": metrics.break_attempts,
                    "login_ms": latency(&metrics.login),
                    "path_ms": latency(&metrics.path),
                    "plan_ms": latency(&metrics.plan),
                    "kicks_by_reason": { "timeout": metrics.kicks_timeout, "refused": metrics.kicks_refused, "other": metrics.kicks_other },
                    "ticks_given_up": metrics.ticks_given_up,
                    "recent": {
                        "server_tps": metrics.server_tps,
                        "rtt_ms": { "p50": metrics.rtt_p50_ms, "p99": metrics.rtt_p99_ms },
                        "ack_ms": { "p50": metrics.ack_p50_ms, "p99": metrics.ack_p99_ms },
                        "client_tick_p99_ms": metrics.client_tick_p99_ms,
                        "cpu_percent": metrics.cpu_percent,
                    },
                    "rss_mb": metrics.rss_mb,
                })
            }
            "pathfinder_stats" => {
                let id = self.run_id(input)?;
                pathfinder_stats(&self.runs[&id].host)
            }
            "goap_scripts" | "bot_facts" | "bot_goals" | "bot_actions" | "bot_current" | "bot_set_goal"
            | "bot_clear_goal" | "bot_path_to" | "bot_cancel" | "bot_predicates" => self.goap_call(name, input)?,
            other => return Err(anyhow::Error::new(UnknownTool(other.to_owned()))),
        };
        Ok(value)
    }

    /// A run that is waited for: answers `{ passed, summary, report }` (the report's path, under .azaleajs/reports/),
    /// and `curve`, the curve's CSV beside it.
    fn play(&mut self, input: &Value) -> Result<Value> {
        // The run is at most the hour (after the last join started, or with a ramp in all), and the joins on top.
        let seconds = input.get("seconds").and_then(Value::as_f64).unwrap_or(RUN_SECONDS_MAX);
        let id = self.start_run(input)?;
        let handle = self.runs.get_mut(&id).expect("run exists");
        let until = Instant::now() + Duration::from_secs_f64(seconds + 120.0);
        while Self::run_state(handle) == "running" && Instant::now() < until {
            std::thread::sleep(Duration::from_millis(200));
        }
        match &handle.outcome {
            Some(Ok(outcome)) => {
                let name = outcome.plan["name"].as_str().unwrap_or("run");
                let path = std::env::current_dir()?.join(common::report_path(&Default::default(), name));
                common::write_report(&path, &outcome.report)?;
                let curve = common::write_curve(&path, &outcome.curve)?;
                Ok(
                    json!({ "run": id, "passed": outcome.passed, "summary": outcome.summary, "report": path, "curve": curve }),
                )
            }
            Some(Err(error)) => bail!("{error}"),
            None => bail!("run {id} is still going; stop it with bots_stop"),
        }
    }

    fn report(&mut self, id: u32) -> Result<Value> {
        let handle = self.runs.get_mut(&id).ok_or_else(|| anyhow!("no run {id}"))?;
        let state = Self::run_state(handle);
        Ok(match &handle.outcome {
            Some(Ok(outcome)) => {
                json!({ "run": id, "state": state, "summary": outcome.summary, "report": outcome.report })
            }
            Some(Err(error)) => json!({ "run": id, "state": state, "error": error }),
            None => {
                let allow = handle.host.shared.allow.read().clone();
                let report = handle.host.shared.report.lock();
                json!({ "run": id, "state": state, "summary": report.summary(&allow), "report": report.to_json(&allow) })
            }
        })
    }
}

fn list_files(root: &Path, folder: &Path, out: &mut Vec<Value>) {
    let Ok(entries) = std::fs::read_dir(folder) else {
        return;
    };
    let mut entries: Vec<_> = entries.flatten().collect();
    entries.sort_by_key(|entry| entry.file_name());
    for entry in entries {
        let path = entry.path();
        if path.is_dir() {
            list_files(root, &path, out);
        } else {
            // Names are the same on every platform: the components joined with `/`, as scripts import them.
            let relative = path
                .strip_prefix(root)
                .unwrap_or(&path)
                .components()
                .map(|component| component.as_os_str().to_string_lossy())
                .collect::<Vec<_>>()
                .join("/");
            let size = entry.metadata().map(|metadata| metadata.len()).unwrap_or(0);
            out.push(json!({ "name": relative, "bytes": size }));
        }
    }
}

/// Handles one JSON-RPC message; returns the response (None for notifications).
fn handle(server: &mut Server, message: &Value) -> Option<Value> {
    let id = message.get("id").cloned();
    let method = message.get("method").and_then(Value::as_str).unwrap_or_default();
    let params = message.get("params").cloned().unwrap_or(Value::Null);
    let result = match method {
        "initialize" => Ok(json!({
            "protocolVersion": PROTOCOL_VERSION,
            "capabilities": { "tools": { "listChanged": false } },
            "serverInfo": { "name": "azaleajs", "version": env!("CARGO_PKG_VERSION") },
            "instructions": "JavaScript bots for Java and local offline Bedrock. Use edition bedrock on mc_launch, bots_run or bots_play for a headless player. Use mc_particles and mc_screenshot for resource pack tests. Use mc_entities and right-click with mc_mouse for behavior pack tests. Bedrock supports basic actions and direct movement only. Java supports two uses. (1) Capacity stress tests: crowds of broad archetypes whose goals the gamemode defines; the default, survival, plays from nothing on a stock server (home, wood, stone and iron tools, food, a furnace, a shelter and a bed, the night under cover, with reflexes and a small weight on every other goal) (bots_list, then bots_run or bots_play with a crowd or mix such as survival:200). (2) Feature tests and A/B tests: write a script for exactly what you changed, run it against each build and compare the reports. Read the bundled scripts (script_bundled, script_read) as worked examples, copy one (script_copy) or write your own (script_write) into your scripts folder, start bots with bots_run (or bots_play to wait for the result), watch with bots_status/bots_logs, stop with bots_stop, read bots_report. Drive a single player by hand with the mc_* tools.",
        })),
        "ping" => Ok(json!({})),
        "tools/list" => Ok(json!({ "tools": tools() })),
        "tools/call" => {
            let name = params.get("name").and_then(Value::as_str).unwrap_or_default().to_owned();
            let arguments = params.get("arguments").cloned().unwrap_or(json!({}));
            match server.call(&name, &arguments) {
                Ok(value) => Ok(value),
                Err(error) if error.downcast_ref::<UnknownTool>().is_some() => {
                    Err(json!({ "code": -32602, "message": format!("unknown tool: {name}") }))
                }
                Err(error) => Ok(error_result(&format!("{error:#}"))),
            }
        }
        _ if id.is_none() => return None,
        other => Err(json!({ "code": -32601, "message": format!("unknown method: {other}") })),
    };
    let id = id?;
    Some(match result {
        Ok(value) => json!({ "jsonrpc": "2.0", "id": id, "result": value }),
        Err(error) => json!({ "jsonrpc": "2.0", "id": id, "error": error }),
    })
}

/// The path finder's searches under way and its totals.
fn pathfinder_stats(host: &Host) -> Value {
    let stats = &host.shared.engine.stats;
    let load = |counter: &std::sync::atomic::AtomicU64| counter.load(Ordering::Relaxed);
    let in_flight: u64 =
        host.shared.engines.iter().map(|engine| azaleajs_engine::measure::paths_in_flight(&engine.ecs)).sum();
    json!({
        "in_flight": in_flight,
        "total_requests": load(&stats.path_requests),
        "total_successes": load(&stats.paths_found) + load(&stats.paths_partial),
        "total_failures": load(&stats.paths_none),
        "total_cancels": load(&stats.path_cancels),
    })
}

/// Answers newline-delimited JSON-RPC from `reader` on `writer` until the reader ends.
fn serve_lines(server: &parking_lot::Mutex<Server>, reader: impl BufRead, mut writer: impl Write) -> Result<()> {
    for line in reader.lines() {
        let line = line?;
        if line.trim().is_empty() {
            continue;
        }
        let answer = match serde_json::from_str::<Value>(&line) {
            Ok(message) => handle(&mut server.lock(), &message),
            Err(error) => Some(
                json!({ "jsonrpc": "2.0", "id": Value::Null, "error": { "code": -32700, "message": format!("parse error: {error}") } }),
            ),
        };
        if let Some(answer) = answer {
            writeln!(writer, "{answer}")?;
            writer.flush()?;
        }
    }
    Ok(())
}

/// Reloads changed scripts into every run that is still going.
fn reload_live(live: &LiveHosts, changes: &crate::watch::Changes) {
    let hosts: Vec<Arc<Host>> = live.lock().iter().filter_map(Weak::upgrade).collect();
    live.lock().retain(|host| host.strong_count() > 0);
    for host in hosts {
        if host.shared.stopping.load(Ordering::Relaxed) {
            continue;
        }
        match crate::watch::reload_into(&host, changes) {
            Ok(brains) => eprintln!("{}", crate::watch::applied_line(changes, brains)),
            Err(error) => eprintln!("scripts: reload failed: {error:#}"),
        }
    }
}

pub fn mcp_command(args: McpArgs) -> Result<i32> {
    // Refuse a missing --email now, not at the first tool call.
    common::connection(&args.connect)?;
    azaleajs_engine::textures::set_sources(None, args.resource_packs.clone());
    // The folder is resolved against the directory the server was started in, whenever it wakes.
    let scripts = std::path::absolute(&args.scripts)?;
    let threads = args.threads.clamp(1, common::THREADS_MAX);
    let server = parking_lot::Mutex::new(Server::asleep(args.connect.clone(), scripts, threads, !args.no_watch));
    serve_lines(&server, std::io::stdin().lock(), std::io::stdout())?;
    for handle in server.lock().runs.values() {
        handle.host.shared.stopping.store(true, Ordering::Relaxed);
    }
    Ok(0)
}

/// The MCP over TCP for `run --mcp-port`: newline-delimited JSON-RPC on `port` of every interface, a client per
/// connection, every tool, with the live run as run 1. It stops when dropped.
pub struct TcpServer {
    pub port: u16,
    stop: Arc<std::sync::atomic::AtomicBool>,
    thread: Option<JoinHandle<()>>,
}

impl Drop for TcpServer {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

/// Serves the tools for `host` (the live run) on `port`.
pub fn serve_tcp(
    port: u16,
    host: Arc<Host>,
    connect: ConnectArgs,
    scripts: PathBuf,
    description: String,
) -> Result<TcpServer> {
    let listener = std::net::TcpListener::bind(("0.0.0.0", port))?;
    listener.set_nonblocking(true)?;
    let port = listener.local_addr()?.port();
    let mut server = Server::new(connect, scripts, 1);
    server.runs.insert(1, RunHandle { host, thread: None, outcome: None, started: Instant::now(), description });
    server.next_run = 2;
    let server = Arc::new(parking_lot::Mutex::new(server));
    let stop = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let stopping = stop.clone();
    let thread = std::thread::Builder::new().name("azaleajs-mcp-accept".to_owned()).spawn(move || {
        while !stopping.load(Ordering::Relaxed) {
            match listener.accept() {
                Ok((stream, _)) => {
                    let _ = stream.set_nonblocking(false);
                    let _ = stream.set_nodelay(true);
                    let server = server.clone();
                    let _ = std::thread::Builder::new().name("azaleajs-mcp-client".to_owned()).spawn(move || {
                        let Ok(reader) = stream.try_clone() else {
                            return;
                        };
                        let _ = serve_lines(&server, std::io::BufReader::new(reader), stream);
                    });
                }
                Err(_) => std::thread::sleep(Duration::from_millis(100)),
            }
        }
    })?;
    Ok(TcpServer { port, stop, thread: Some(thread) })
}

/// `azaleajs mcp-bridge`: stdin's lines to a run's MCP port and its lines to stdout, until stdin ends (then the socket
/// is closed). A port that cannot be reached is an error.
pub fn bridge_command(args: &crate::options::McpBridgeArgs) -> Result<i32> {
    bridge(&args.host, args.port, std::io::stdin().lock(), std::io::stdout())?;
    Ok(0)
}

fn bridge(host: &str, port: u16, input: impl BufRead, output: impl Write + Send + 'static) -> Result<()> {
    let stream = std::net::TcpStream::connect((host, port)).with_context(|| format!("cannot reach {host}:{port}"))?;
    let _ = stream.set_nodelay(true);
    let reader = stream.try_clone()?;
    let receive = std::thread::Builder::new().name("azaleajs-mcp-bridge".to_owned()).spawn(move || {
        let mut output = output;
        for line in std::io::BufReader::new(reader).lines() {
            let Ok(line) = line else { return };
            if writeln!(output, "{line}").and_then(|()| output.flush()).is_err() {
                return;
            }
        }
    })?;
    let mut writer = &stream;
    for line in input.lines() {
        let Ok(line) = line else { break };
        // A run that went away does not stop the reading: what is written after goes nowhere.
        let _ = writeln!(writer, "{line}");
        let _ = writer.flush();
    }
    let _ = stream.shutdown(std::net::Shutdown::Both);
    let _ = receive.join();
    Ok(())
}

#[cfg(test)]
#[path = "mcp_tests.rs"]
mod tests;
