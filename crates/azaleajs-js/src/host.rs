//! Runtime threads: each owns one QuickJS runtime and hosts many bots.
//!
//! A QuickJS runtime can't move between threads, so each lives on its own thread with its own event loop: it
//! waits on its control channel, its bots' engine messages and its earliest timer, runs what arrived, then runs
//! the promise jobs until there are none. Everything a script does to a bot goes through `__azaleajs.op`, which calls
//! [`azaleajs_engine::ops`] on the bot's `Client` right there (a short ECS lock, never held across an `await`).
//! Ops that take time (digging, walking a path) come back as a pending id, settled from the bot's tick messages.

use std::cell::RefCell;
use std::cmp::Reverse;
use std::collections::{BTreeMap, BinaryHeap, HashMap, HashSet, VecDeque};
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicI32, AtomicU64, Ordering};
use std::thread::JoinHandle;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use crate::backend::{Backend, OpResult, Pending};
use anyhow::{Result, anyhow};
use azaleajs_engine::ops::BotCtl;
use azaleajs_engine::{Auth, BotId, BotMsg, BotSpec, Engine};
use crossbeam_channel::{Receiver, Sender, select, unbounded};
use parking_lot::{Mutex, RwLock};
use rquickjs::{CatchResultExt, CaughtError, Context, Ctx, Function, Object, Runtime, Value as JsValue};
use serde_json::{Value, json};

use crate::clock::{ScriptClock, VirtualTimers};
use crate::modules::{ScriptDirs, ScriptLoader, ScriptResolver};
use crate::report::Report;

/// One line of what happened, kept for `status` and the MCP's log tail.
#[derive(Clone, Debug, serde::Serialize)]
pub struct LogLine {
    pub seq: u64,
    pub at: i64,
    pub bot: String,
    pub kind: String,
    pub text: String,
}

const LOG_KEPT: usize = 4000;

/// How a run reaches the server; set before bots start, read by every runtime.
#[derive(Clone, Debug)]
pub struct Connection {
    pub bedrock: bool,
    pub address: String,
    /// The address is the default (no `--server` or `AZALEAJS_SERVER`), so a scenario's `server` may replace it.
    pub default_address: bool,
    pub auth: Auth,
    pub view_distance: u8,
}

impl Default for Connection {
    fn default() -> Self {
        Connection {
            bedrock: false,
            address: "localhost:25565".to_owned(),
            default_address: false,
            auth: Auth::Offline,
            view_distance: 4,
        }
    }
}

impl Connection {
    /// The connection a scenario's run uses: its `server` when the command line named none.
    pub fn for_scenario(&self, server: Option<&str>) -> Connection {
        let mut connection = self.clone();
        if let Some(server) = server.map(str::trim).filter(|server| !server.is_empty())
            && self.default_address
        {
            connection.address = server.to_owned();
            connection.default_address = false;
        }
        connection
    }
}

/// State every runtime thread shares.
pub struct Shared {
    /// The first engine (its stats are every engine's stats).
    pub engine: Engine,
    /// Every engine; runtime `i` puts its bots on engine `i % engines.len()`.
    pub engines: Vec<Engine>,
    pub report: Mutex<Report>,
    pub stopping: AtomicBool,
    pub settings: RwLock<Value>,
    pub connection: RwLock<Connection>,
    pub bot_names: RwLock<Vec<String>>,
    pub allow: RwLock<Vec<String>>,
    pub hud: RwLock<BTreeMap<String, Value>>,
    pub log: Mutex<VecDeque<LogLine>>,
    /// Capture script output in the run log when stdout carries JSON-RPC.
    pub capture_console: AtomicBool,
    log_seq: AtomicU64,
    pub dirs: ScriptDirs,
    pub cwd: PathBuf,
    pub exit_code: AtomicI32,
    /// Bots between quitting and joining again (a rejoin): the run does not end for "everyone offline" meanwhile.
    pub rejoining: AtomicI32,
    /// What the bots typed lately (text, and the bot's name for chat), so a line that only echoes it isn't flagged.
    pub sent: Mutex<VecDeque<(String, Option<String>)>>,
    /// A small store every runtime shares (a crowd's rally point, a squad's blackboard).
    pub kv: RwLock<HashMap<String, Value>>,
    /// Bots alive per runtime, for placing new bots on the least busy one.
    pub load: Vec<AtomicU64>,
}

impl Shared {
    pub fn log(&self, bot: &str, kind: &str, text: &str) {
        let seq = self.log_seq.fetch_add(1, Ordering::Relaxed) + 1;
        let at = SystemTime::now().duration_since(UNIX_EPOCH).map(|elapsed| elapsed.as_millis() as i64).unwrap_or(0);
        let mut log = self.log.lock();
        if log.len() >= LOG_KEPT {
            log.pop_front();
        }
        log.push_back(LogLine { seq, at, bot: bot.to_owned(), kind: kind.to_owned(), text: text.to_owned() });
    }

    /// Log lines after `since`, at most `limit`, optionally for one bot or one kind.
    pub fn log_since(&self, since: u64, limit: usize, bot: Option<&str>, kind: Option<&str>) -> Vec<LogLine> {
        let log = self.log.lock();
        let mut out: Vec<LogLine> = log
            .iter()
            .filter(|line| line.seq > since)
            .filter(|line| bot.is_none_or(|bot| line.bot == bot))
            .filter(|line| kind.is_none_or(|kind| line.kind == kind))
            .cloned()
            .collect();
        if out.len() > limit {
            out.drain(..out.len() - limit);
        }
        out
    }
}

/// A message to a runtime thread.
pub enum RtMsg {
    /// Calls `globalThis[function](argument, replyId)`; the script answers with `__azaleajs.reply`.
    Call {
        function: String,
        argument: Value,
        reply: Option<Sender<Result<Value, String>>>,
    },
    Stop,
}

pub struct RuntimeHandle {
    pub tx: Sender<RtMsg>,
    join: Option<JoinHandle<()>>,
}

/// The pool of runtime threads.
pub struct Host {
    pub shared: Arc<Shared>,
    pub runtimes: Vec<RuntimeHandle>,
}

pub struct HostConfig {
    pub threads: usize,
    pub script_dirs: Vec<PathBuf>,
    pub cwd: PathBuf,
    pub scenario: String,
}

impl Host {
    pub fn start(engine: Engine, config: HostConfig) -> Result<Host> {
        Self::start_with(vec![engine], config)
    }

    /// A host over several engines (one ECS each); runtime `i` uses engine `i % engines.len()`.
    pub fn start_with(engines: Vec<Engine>, config: HostConfig) -> Result<Host> {
        let engine = engines.first().cloned().ok_or_else(|| anyhow!("a host needs an engine"))?;
        let threads = config.threads.max(1);
        let mut load = Vec::with_capacity(threads);
        for _ in 0..threads {
            load.push(AtomicU64::new(0));
        }
        let shared = Arc::new(Shared {
            engine,
            engines,
            report: Mutex::new(Report::new(&config.scenario)),
            stopping: AtomicBool::new(false),
            settings: RwLock::new(json!({})),
            connection: RwLock::new(Connection::default()),
            bot_names: RwLock::new(Vec::new()),
            allow: RwLock::new(Vec::new()),
            hud: RwLock::new(BTreeMap::new()),
            log: Mutex::new(VecDeque::new()),
            capture_console: AtomicBool::new(false),
            log_seq: AtomicU64::new(0),
            dirs: ScriptDirs(Arc::new(RwLock::new(config.script_dirs.clone()))),
            cwd: config.cwd.clone(),
            exit_code: AtomicI32::new(-1),
            rejoining: AtomicI32::new(0),
            sent: Mutex::new(VecDeque::new()),
            kv: RwLock::new(HashMap::new()),
            load,
        });
        let mut runtimes = Vec::with_capacity(threads);
        let mut ready = Vec::new();
        for index in 0..threads {
            let (tx, rx) = unbounded::<RtMsg>();
            let (ready_tx, ready_rx) = unbounded::<Result<(), String>>();
            let thread_shared = shared.clone();
            let join = std::thread::Builder::new()
                .name(format!("azaleajs-js-{index}"))
                .stack_size(16 * 1024 * 1024)
                .spawn(move || runtime_main(index, thread_shared, rx, ready_tx))?;
            runtimes.push(RuntimeHandle { tx, join: Some(join) });
            ready.push(ready_rx);
        }
        for (index, ready_rx) in ready.into_iter().enumerate() {
            match ready_rx.recv_timeout(Duration::from_secs(30)) {
                Ok(Ok(())) => {}
                Ok(Err(error)) => return Err(anyhow!("runtime {index} did not start: {error}")),
                Err(_) => return Err(anyhow!("runtime {index} did not start within 30 s")),
            }
        }
        Ok(Host { shared, runtimes })
    }

    /// Calls a global function on one runtime and waits for its answer.
    pub fn call(&self, runtime: usize, function: &str, argument: Value, timeout: Duration) -> Result<Value> {
        let receiver = self.call_async(runtime, function, argument)?;
        match receiver.recv_timeout(timeout) {
            Ok(Ok(value)) => Ok(value),
            Ok(Err(error)) => Err(anyhow!(error)),
            Err(_) => Err(anyhow!("{function} did not answer within {} s", timeout.as_secs())),
        }
    }

    /// Calls a global function on one runtime; the answer arrives on the returned channel.
    pub fn call_async(
        &self,
        runtime: usize,
        function: &str,
        argument: Value,
    ) -> Result<Receiver<Result<Value, String>>> {
        let handle = self.runtimes.get(runtime).ok_or_else(|| anyhow!("no runtime {runtime}"))?;
        let (reply_tx, reply_rx) = unbounded();
        handle
            .tx
            .send(RtMsg::Call { function: function.to_owned(), argument, reply: Some(reply_tx) })
            .map_err(|_| anyhow!("runtime {runtime} has stopped"))?;
        Ok(reply_rx)
    }

    /// The runtime with the fewest live bots.
    pub fn least_loaded(&self) -> usize {
        let mut best = 0;
        let mut best_load = u64::MAX;
        for (index, load) in self.shared.load.iter().enumerate() {
            let value = load.load(Ordering::Relaxed);
            if value < best_load {
                best = index;
                best_load = value;
            }
        }
        best
    }

    /// Sprint on or off for a run (`run --sprint`, azaleajs_engine::sprint): every engine's gate, the stats, and every
    /// runtime's script clock (virtual: 50 ms a game tick of its engine, `Date` and timers with it).
    pub fn set_sprint(&self, on: bool) -> Result<()> {
        for engine in &self.shared.engines {
            engine.sprint.set_on(on);
        }
        self.shared.engine.stats.sprinting.store(on, Ordering::Relaxed);
        for index in 0..self.runtimes.len() {
            self.call(index, "__azaleajs_setSprint", json!({ "on": on }), Duration::from_secs(30))?;
        }
        Ok(())
    }

    pub fn stop(&mut self) {
        for runtime in &self.runtimes {
            let _ = runtime.tx.send(RtMsg::Stop);
        }
        for runtime in &mut self.runtimes {
            if let Some(join) = runtime.join.take() {
                let _ = join.join();
            }
        }
    }
}

impl Drop for Host {
    fn drop(&mut self) {
        self.stop();
    }
}

struct RtState {
    index: usize,
    ctls: HashMap<BotId, Box<dyn Backend>>,
    names: HashMap<BotId, String>,
    pendings: Vec<(u64, BotId, Pending)>,
    /// Timers on the wall clock (every timer in real time; in a sprinted run the ones that must stay on it).
    timers: BinaryHeap<Reverse<(Instant, u64)>>,
    /// Timers on the virtual clock (a sprinted run).
    virtual_timers: VirtualTimers,
    cancelled: HashSet<u64>,
    /// Bots their script let go of (a join that timed out) before the engine had their client: the connection is
    /// closed as soon as it starts, else it would play on with nobody holding it.
    quit_before_start: HashSet<BotId>,
    next_id: u64,
    replies: HashMap<u64, Sender<Result<Value, String>>>,
    clock: ScriptClock,
    /// The last game tick of the engine this runtime has handled everything for (sprint's gate, see
    /// `azaleajs_engine::sprint::Sprint::register_script`).
    caught_up: Arc<AtomicU64>,
}

impl RtState {
    fn next(&mut self) -> u64 {
        self.next_id += 1;
        self.next_id
    }
}

fn runtime_main(index: usize, shared: Arc<Shared>, rx: Receiver<RtMsg>, ready: Sender<Result<(), String>>) {
    let runtime = match Runtime::new() {
        Ok(runtime) => runtime,
        Err(error) => {
            let _ = ready.send(Err(error.to_string()));
            return;
        }
    };
    runtime.set_max_stack_size(8 * 1024 * 1024);
    runtime.set_loader(ScriptResolver { dirs: shared.dirs.clone(), cwd: shared.cwd.clone() }, ScriptLoader);
    let context = match Context::full(&runtime) {
        Ok(context) => context,
        Err(error) => {
            let _ = ready.send(Err(error.to_string()));
            return;
        }
    };
    let sprint = shared.engines[index % shared.engines.len()].sprint.clone();
    let caught_up = sprint.register_script();
    let state = Rc::new(RefCell::new(RtState {
        index,
        ctls: HashMap::new(),
        names: HashMap::new(),
        pendings: Vec::new(),
        timers: BinaryHeap::new(),
        virtual_timers: VirtualTimers::default(),
        cancelled: HashSet::new(),
        quit_before_start: HashSet::new(),
        next_id: 0,
        replies: HashMap::new(),
        clock: ScriptClock::new(sprint),
        caught_up,
    }));
    let (bot_tx, bot_rx) = unbounded::<BotMsg>();
    let installed = context.with(|ctx| install(&ctx, state.clone(), shared.clone(), bot_tx.clone()));
    if let Err(error) = installed {
        let _ = ready.send(Err(format!("could not install natives: {error}")));
        return;
    }
    // Load the runtime module, which defines the globals the rest of this loop calls.
    let boot = context.with(|ctx| -> std::result::Result<(), String> {
        let source = "import 'azaleajs:runtime';";
        let promise =
            rquickjs::Module::evaluate(ctx.clone(), "<boot>", source).catch(&ctx).map_err(|error| describe(&error))?;
        promise.finish::<()>().catch(&ctx).map_err(|error| describe(&error))?;
        Ok(())
    });
    run_jobs(&runtime, &context);
    if let Err(error) = boot {
        let _ = ready.send(Err(error));
        return;
    }
    let _ = ready.send(Ok(()));
    let diag = {
        let queue = bot_rx.clone();
        azaleajs_engine::diag::RuntimeDiag::register(Box::new(move || queue.len()))
    };
    let diagnosing = azaleajs_engine::diag::enabled();

    loop {
        let busy_from = Instant::now();
        run_jobs(&runtime, &context);
        let mut timeout = {
            let state = state.borrow();
            match state.timers.peek() {
                Some(Reverse((due, _))) => due.saturating_duration_since(Instant::now()),
                None => Duration::from_millis(250),
            }
        };
        if state.borrow().clock.is_virtual() {
            timeout = timeout.min(catch_up(&state.borrow(), bot_rx.is_empty()));
        }
        let mut stop = false;
        diag.busy(busy_from.elapsed());
        let busy_from = Instant::now();
        select! {
            recv(rx) -> message => match message {
                Ok(RtMsg::Call { function, argument, reply }) => {
                    let reply_id = match reply {
                        Some(sender) => {
                            let mut state = state.borrow_mut();
                            let id = state.next();
                            state.replies.insert(id, sender);
                            id
                        }
                        None => 0,
                    };
                    context.with(|ctx| {
                        let argument_json = argument.to_string();
                        let result = (|| -> rquickjs::Result<()> {
                            let function_value: Function = ctx.globals().get(function.as_str())?;
                            let parsed = ctx.json_parse(argument_json)?;
                            function_value.call::<_, ()>((parsed, reply_id))
                        })()
                        .catch(&ctx);
                        if let Err(error) = result {
                            let message = describe(&error);
                            if let Some(sender) = state.borrow_mut().replies.remove(&reply_id) {
                                let _ = sender.send(Err(message));
                            } else {
                                shared.log("", "error", &message);
                                eprintln!("[runtime {index}] {function}: {message}");
                            }
                        }
                    });
                }
                Ok(RtMsg::Stop) | Err(_) => stop = true,
            },
            recv(bot_rx) -> message => {
                if let Ok(message) = message {
                    let busy_from = Instant::now();
                    handle_timed(&context, &state, &shared, message, &diag, diagnosing);
                    // Drain whatever else is queued for bots before running jobs, to keep up under load.
                    let mut drained = 0;
                    while drained < 512 {
                        let Ok(next) = bot_rx.try_recv() else { break };
                        handle_timed(&context, &state, &shared, next, &diag, diagnosing);
                        drained += 1;
                        if drained % 32 == 0 {
                            run_jobs(&runtime, &context);
                        }
                    }
                    diag.busy(busy_from.elapsed());
                }
            },
            default(timeout) => {},
        }
        let _ = busy_from;
        let timers_from = Instant::now();
        fire_timers(&context, &state);
        diag.busy(timers_from.elapsed());
        if stop {
            break;
        }
    }
    // Disconnect whatever this runtime still has.
    for ctl in state.borrow().ctls.values() {
        ctl.disconnect();
    }
}

fn op_stats_enabled() -> bool {
    static ENABLED: std::sync::OnceLock<bool> = std::sync::OnceLock::new();
    *ENABLED.get_or_init(|| std::env::var_os("AZALEAJS_OP_STATS").is_some())
}

/// Per op: calls, total time and the slowest call (AZALEAJS_OP_STATS=1 prints them when the process ends).
/// Per op: calls, total time, longest call.
type OpTimes = HashMap<String, (u64, Duration, Duration)>;
static OP_STATS: std::sync::LazyLock<Mutex<OpTimes>> = std::sync::LazyLock::new(Default::default);

fn record_op(name: &str, spent: Duration) {
    let mut stats = OP_STATS.lock();
    let entry = stats.entry(name.to_owned()).or_insert((0, Duration::ZERO, Duration::ZERO));
    entry.0 += 1;
    entry.1 += spent;
    entry.2 = entry.2.max(spent);
}

/// Prints the op timings, slowest total first (only when AZALEAJS_OP_STATS is set).
pub fn print_op_stats() {
    if !op_stats_enabled() {
        return;
    }
    let stats = OP_STATS.lock();
    let mut rows: Vec<_> = stats.iter().collect();
    rows.sort_by_key(|row| std::cmp::Reverse(row.1.1));
    eprintln!("op stats (calls, total ms, avg us, max ms):");
    for (name, (calls, total, max)) in rows {
        eprintln!(
            "  {name:<20} {calls:>9} {:>10.1} {:>9.1} {:>9.2}",
            total.as_secs_f64() * 1000.0,
            total.as_secs_f64() * 1e6 / (*calls).max(1) as f64,
            max.as_secs_f64() * 1000.0
        );
    }
}

fn describe(error: &CaughtError<'_>) -> String {
    match error {
        CaughtError::Exception(exception) => {
            let message = exception.message().unwrap_or_default();
            let stack = exception.stack().unwrap_or_default();
            if stack.is_empty() { message } else { format!("{message}\n{stack}") }
        }
        CaughtError::Value(value) => {
            let ctx = value.ctx().clone();
            ctx.json_stringify(value.clone())
                .ok()
                .flatten()
                .and_then(|text| text.to_string().ok())
                .unwrap_or_else(|| format!("{value:?}"))
        }
        CaughtError::Error(error) => error.to_string(),
    }
}

fn run_jobs(runtime: &Runtime, context: &Context) {
    let mut ran = 0;
    loop {
        match runtime.execute_pending_job() {
            Ok(true) => {
                ran += 1;
                if ran > 100_000 {
                    break;
                }
            }
            Ok(false) => break,
            Err(job_error) => {
                context.with(|ctx| {
                    let value = ctx.catch();
                    let text = ctx
                        .json_stringify(value.clone())
                        .ok()
                        .flatten()
                        .and_then(|text| text.to_string().ok())
                        .unwrap_or_default();
                    let message =
                        value.as_object().and_then(|object| object.get::<_, String>("stack").ok()).unwrap_or(text);
                    eprintln!("[js] unhandled error in a job: {message}");
                });
                let _ = job_error;
            }
        }
    }
}

fn call_global<'js>(
    ctx: &Ctx<'js>,
    name: &str,
    arguments: impl rquickjs::function::IntoArgs<'js>,
) -> std::result::Result<(), String> {
    let result = (|| -> rquickjs::Result<()> {
        let function: Function = ctx.globals().get(name)?;
        function.call::<_, ()>(arguments)
    })()
    .catch(ctx);
    result.map_err(|error| describe(&error))
}

fn handle_timed(
    context: &Context,
    state: &Rc<RefCell<RtState>>,
    shared: &Arc<Shared>,
    message: BotMsg,
    diag: &azaleajs_engine::diag::RuntimeDiag,
    diagnosing: bool,
) {
    if !diagnosing {
        handle_bot_message(context, state, shared, message);
        return;
    }
    let kind = match &message {
        BotMsg::Started { .. } => "started",
        BotMsg::Event { name, .. } => name,
        BotMsg::Tick { .. } => "tick",
        BotMsg::Ended { .. } => "ended",
    };
    let started = Instant::now();
    handle_bot_message(context, state, shared, message);
    diag.handled(kind, started.elapsed());
}

fn handle_bot_message(context: &Context, state: &Rc<RefCell<RtState>>, shared: &Arc<Shared>, message: BotMsg) {
    match message {
        BotMsg::Started { id, client } => {
            if state.borrow_mut().quit_before_start.remove(&id) {
                let index = state.borrow().index;
                let engine = &shared.engines[index % shared.engines.len()];
                engine.stats.quitting.lock().insert(client.entity.to_bits());
                client.disconnect();
                return;
            }
            let index = state.borrow().index;
            let engine = &shared.engines[index % shared.engines.len()];
            let mut ctl = BotCtl::new(client, engine.stats.clone());
            ctl.snapshots = Some(engine.snapshots.clone());
            state.borrow_mut().ctls.insert(id, Box::new(ctl));
            context.with(|ctx| report_error(shared, call_global(&ctx, "__azaleajs_started", (id as f64,))));
        }
        BotMsg::Event { id, name, data } => {
            if name == "bedrockReady" {
                context.with(|ctx| report_error(shared, call_global(&ctx, "__azaleajs_started", (id as f64,))));
                return;
            }
            if name == "spawn" && shared.connection.read().bedrock {
                let path = shared.settings.write()["bedrockScreenshot"].take();
                if path.is_string()
                    && let Some(ctl) = state.borrow_mut().ctls.get_mut(&id)
                    && let Err(error) = ctl.call("screenshot", &json!({"path":path}))
                {
                    shared.report.lock().problem("screenshot", "", &error.to_string());
                }
            }
            if name == "message" {
                let bot = state.borrow().names.get(&id).cloned().unwrap_or_default();
                let text = data.get("text").and_then(Value::as_str).unwrap_or_default();
                shared.log(&bot, "chat", text);
            }
            let json_text = data.to_string();
            context.with(|ctx| {
                report_error(shared, call_global(&ctx, "__azaleajs_dispatch", (id as f64, name, json_text)))
            });
        }
        BotMsg::Tick { id, ticks } => {
            let count = ticks.swap(0, Ordering::AcqRel).max(1);
            settle_pendings(context, state, id);
            context.with(|ctx| report_error(shared, call_global(&ctx, "__azaleajs_tick", (id as f64, count as f64))));
        }
        BotMsg::Ended { id, reason } => {
            let (pending_ids, name) = {
                let mut state = state.borrow_mut();
                state.ctls.remove(&id);
                let mut ids = Vec::new();
                state.pendings.retain(|(pending_id, bot, _)| {
                    if *bot == id {
                        ids.push(*pending_id);
                        false
                    } else {
                        true
                    }
                });
                (ids, state.names.remove(&id).unwrap_or_default())
            };
            shared.log(&name, "ended", &reason);
            let index = state.borrow().index;
            shared.load[index].fetch_sub(1, Ordering::Relaxed);
            context.with(|ctx| {
                for pending_id in pending_ids {
                    let error = json!({ "message": format!("the bot left: {reason}") }).to_string();
                    report_error(shared, call_global(&ctx, "__azaleajs_resolve", (pending_id as f64, false, error)));
                }
                report_error(shared, call_global(&ctx, "__azaleajs_ended", (id as f64, reason.clone())));
            });
        }
    }
}

fn report_error(shared: &Shared, result: std::result::Result<(), String>) {
    if let Err(message) = result {
        shared.log("", "error", &message);
        eprintln!("[js] {message}");
    }
}

fn settle_pendings(context: &Context, state: &Rc<RefCell<RtState>>, bot: BotId) {
    let mut settled: Vec<(u64, Result<Value>)> = Vec::new();
    {
        let mut state = state.borrow_mut();
        let mut index = 0;
        while index < state.pendings.len() {
            if state.pendings[index].1 != bot {
                index += 1;
                continue;
            }
            if let Some(result) = (state.pendings[index].2)() {
                let (pending_id, _, _) = state.pendings.remove(index);
                settled.push((pending_id, result));
            } else {
                index += 1;
            }
        }
    }
    if settled.is_empty() {
        return;
    }
    context.with(|ctx| {
        for (pending_id, result) in settled {
            let (ok, text) = match result {
                Ok(value) => (true, value.to_string()),
                Err(error) => (false, json!({ "message": format!("{error:#}") }).to_string()),
            };
            if let Err(message) = call_global(&ctx, "__azaleajs_resolve", (pending_id as f64, ok, text)) {
                eprintln!("[js] {message}");
            }
        }
    });
}

/// A sprinting runtime between two turns of its loop: tells its engine which tick it has handled everything for, and
/// how long it may sleep. With its bots' messages all handled (`idle`), everything up to the tick its next virtual
/// timer falls due in (or any tick, with none); else only up to the tick before the engine's last. It sleeps until the
/// next timer is due, looking at the clock every millisecond.
fn catch_up(state: &RtState, idle: bool) -> Duration {
    let now = state.clock.engine_ticks();
    let next = state.virtual_timers.next_due();
    // A timer already due has not run yet: this tick is not handled until it has.
    let due_now = next.is_some_and(|due| due <= state.clock.millis());
    let through = if !idle || due_now {
        now.saturating_sub(1)
    } else {
        match next {
            None => azaleajs_engine::sprint::SCRIPT_IDLE,
            Some(due) => state.clock.tick_reaching(due).saturating_sub(1).max(now),
        }
    };
    state.caught_up.store(through, Ordering::Release);
    match next {
        Some(_) if due_now => Duration::ZERO,
        Some(_) => Duration::from_millis(1),
        None => Duration::from_millis(250),
    }
}

fn fire_timers(context: &Context, state: &Rc<RefCell<RtState>>) {
    let now = Instant::now();
    let mut due = Vec::new();
    {
        let mut state = state.borrow_mut();
        let now_millis = state.clock.millis();
        for id in state.virtual_timers.take_due(now_millis) {
            if !state.cancelled.remove(&id) {
                due.push(id);
            }
        }
        while let Some(Reverse((when, id))) = state.timers.peek().copied() {
            if when > now {
                break;
            }
            state.timers.pop();
            if !state.cancelled.remove(&id) {
                due.push(id);
            }
        }
    }
    if due.is_empty() {
        return;
    }
    context.with(|ctx| {
        for id in due {
            if let Err(message) = call_global(&ctx, "__azaleajs_timer", (id as f64,)) {
                eprintln!("[js] timer: {message}");
            }
        }
    });
}

fn js_error(ctx: &Ctx<'_>, message: impl std::fmt::Display) -> rquickjs::Error {
    let text = message.to_string();
    match rquickjs::Exception::from_message(ctx.clone(), &text) {
        Ok(exception) => ctx.throw(exception.into_value()),
        Err(error) => error,
    }
}

fn spec_from(shared: &Shared, options: &Value) -> std::result::Result<BotSpec, String> {
    let connection = shared.connection.read().clone();
    let username = options
        .get("username")
        .and_then(Value::as_str)
        .ok_or_else(|| "createBot needs a username".to_owned())?
        .to_owned();
    let mut address = connection.address.clone();
    if let Some(host) = options.get("host").and_then(Value::as_str)
        && (!connection.bedrock || connection.default_address)
    {
        address = host.to_owned();
        if let Some(port) = options.get("port").and_then(Value::as_u64)
            && (!host.contains(':') || host.ends_with(']'))
        {
            address = format!("{host}:{port}");
        }
    }
    let mut auth = connection.auth.clone();
    if options.get("auth").and_then(Value::as_str) == Some("microsoft") {
        let email = options.get("email").and_then(Value::as_str).unwrap_or(&username).to_owned();
        auth = Auth::Microsoft { email };
    }
    let view_distance = options
        .get("viewDistance")
        .and_then(Value::as_u64)
        .map(|distance| distance.min(u8::MAX as u64) as u8)
        .unwrap_or(connection.view_distance);
    let simulated = options.get("simulated").and_then(Value::as_bool).unwrap_or(false);
    let handshake_host = options.get("handshakeHost").and_then(Value::as_str).map(str::to_owned);
    Ok(BotSpec { username, address, auth, view_distance, simulated, handshake_host })
}

fn install<'js>(
    ctx: &Ctx<'js>,
    state: Rc<RefCell<RtState>>,
    shared: Arc<Shared>,
    bot_tx: Sender<BotMsg>,
) -> rquickjs::Result<()> {
    let native = Object::new(ctx.clone())?;
    let index = state.borrow().index;
    native.set("runtimeIndex", index as f64)?;

    {
        let state = state.clone();
        native.set(
            "op",
            Function::new(
                ctx.clone(),
                move |ctx: Ctx<'js>, bot: f64, name: String, args: String| -> rquickjs::Result<String> {
                    let bot = bot as BotId;
                    let args: Value = serde_json::from_str(&args).unwrap_or(Value::Null);
                    let mut borrowed = state.borrow_mut();
                    let Some(ctl) = borrowed.ctls.get_mut(&bot) else {
                        if name == "disconnect" {
                            borrowed.quit_before_start.insert(bot);
                            return Ok("null".to_owned());
                        }
                        return Err(js_error(&ctx, format!("bot {bot} is not connected (op {name})")));
                    };
                    let started = Instant::now();
                    let result = ctl.call(&name, &args);
                    if op_stats_enabled() {
                        record_op(&name, started.elapsed());
                    }
                    match result {
                        Ok(OpResult::Done(value)) => Ok(value.to_string()),
                        Ok(OpResult::Pending(pending)) => {
                            let id = borrowed.next();
                            borrowed.pendings.push((id, bot, pending));
                            Ok(json!({ "$pending": id }).to_string())
                        }
                        Err(error) => Err(js_error(&ctx, format!("{error:#}"))),
                    }
                },
            )?,
        )?;
    }
    {
        // The world scan (azaleajs_engine::classes): `params` [radius, down, up, perClass, rays, darkRange], the answer
        // written into the caller's Int32Array `out` (no JSON, nothing for the collector). Resolves how many values it
        // wrote, 0 when there is no class table yet or the bot is not in a world.
        let state = state.clone();
        let buffer = RefCell::new(Vec::<i32>::new());
        native.set(
            "scan",
            Function::new(
                ctx.clone(),
                move |ctx: Ctx<'js>, bot: f64, params: Object<'js>, out: Object<'js>| -> rquickjs::Result<f64> {
                    let number = |index: u32| params.get::<_, f64>(index).unwrap_or(0.0);
                    let params = azaleajs_engine::classes::ScanParams {
                        radius: number(0) as i32,
                        down: number(1) as i32,
                        up: number(2) as i32,
                        per_class: number(3) as usize,
                        rays: number(4) as usize,
                        dark_range: number(5) as i32,
                    };
                    let borrowed = state.borrow();
                    let Some(ctl) = borrowed.ctls.get(&(bot as BotId)) else {
                        return Ok(0.0);
                    };
                    let mut buffer = buffer.borrow_mut();
                    let started = Instant::now();
                    if !ctl.scan(params, &mut buffer) {
                        return Ok(0.0);
                    }
                    if op_stats_enabled() {
                        record_op("scan", started.elapsed());
                    }
                    let length: usize = out.get("length").unwrap_or(0);
                    if length < buffer.len() {
                        return Err(js_error(&ctx, format!("scan needs an Int32Array of {} values", buffer.len())));
                    }
                    for (index, value) in buffer.iter().enumerate() {
                        out.set(index as u32, *value)?;
                    }
                    Ok(buffer.len() as f64)
                },
            )?,
        )?;
    }
    {
        let state = state.clone();
        let shared = shared.clone();
        native.set(
            "spawn",
            Function::new(ctx.clone(), move |ctx: Ctx<'js>, options: String| -> rquickjs::Result<f64> {
                let options: Value = serde_json::from_str(&options).unwrap_or(Value::Null);
                let spec = spec_from(&shared, &options).map_err(|message| js_error(&ctx, message))?;
                let engine = &shared.engines[state.borrow().index % shared.engines.len()];
                let id = shared.engine.next_bot_id();
                let bedrock = shared.connection.read().bedrock;
                if bedrock {
                    let ctl = azaleajs_bedrock::Client::spawn(id, &spec, bot_tx.clone(), engine.stats.clone())
                        .map_err(|e| js_error(&ctx, format!("{e:#}")))?;
                    state.borrow_mut().ctls.insert(id, Box::new(ctl));
                }
                let index = {
                    let mut state = state.borrow_mut();
                    state.names.insert(id, spec.username.clone());
                    state.index
                };
                shared.load[index].fetch_add(1, Ordering::Relaxed);
                shared.log(&spec.username, "join", &spec.address);
                if !bedrock {
                    engine.spawn(id, spec, bot_tx.clone());
                }
                Ok(id as f64)
            })?,
        )?;
    }
    {
        let state = state.clone();
        // A timer on the script clock: virtual in a sprinted run (`setTimeout`, `sleep`).
        native.set(
            "timer",
            Function::new(ctx.clone(), move |millis: f64| -> f64 {
                let mut state = state.borrow_mut();
                let id = state.next();
                if state.clock.is_virtual() {
                    let due = state.clock.millis() + millis.max(0.0);
                    state.virtual_timers.push(due, id);
                } else {
                    let delay = Duration::from_micros((millis.max(0.0) * 1000.0) as u64);
                    state.timers.push(Reverse((Instant::now() + delay, id)));
                }
                id as f64
            })?,
        )?;
    }
    {
        let state = state.clone();
        // A timer on the wall clock whatever the run (a real server's join timeout, the stop grace).
        native.set(
            "wallTimer",
            Function::new(ctx.clone(), move |millis: f64| -> f64 {
                let mut state = state.borrow_mut();
                let id = state.next();
                let delay = Duration::from_micros((millis.max(0.0) * 1000.0) as u64);
                state.timers.push(Reverse((Instant::now() + delay, id)));
                id as f64
            })?,
        )?;
    }
    {
        let state = state.clone();
        native.set(
            "clearTimer",
            Function::new(ctx.clone(), move |id: f64| {
                state.borrow_mut().cancelled.insert(id as u64);
            })?,
        )?;
    }
    {
        // Milliseconds since the runtime started on the script clock (virtual in a sprinted run): what behaviour times.
        let state = state.clone();
        native.set("now", Function::new(ctx.clone(), move || -> f64 { state.borrow().clock.millis() })?)?;
    }
    {
        // The same on the machine's clock whatever the run: what measurements time (latencies, plan searches).
        let state = state.clone();
        native
            .set("machineNow", Function::new(ctx.clone(), move || -> f64 { state.borrow().clock.machine_millis() })?)?;
    }
    {
        // `Date.now()` in a sprinted run: the date the virtual clock has reached.
        let state = state.clone();
        native.set("dateNow", Function::new(ctx.clone(), move || -> f64 { state.borrow().clock.epoch_millis() })?)?;
    }
    {
        let state = state.clone();
        native.set("sprinting", Function::new(ctx.clone(), move || -> bool { state.borrow().clock.is_virtual() })?)?;
    }
    {
        // The script clock virtual from now on, or the wall's again (`Host::set_sprint`).
        let state = state.clone();
        native.set(
            "setSprint",
            Function::new(ctx.clone(), move |on: bool| {
                state.borrow_mut().clock.set_virtual(on);
            })?,
        )?;
    }
    native.set(
        "wallNow",
        Function::new(ctx.clone(), || -> f64 {
            SystemTime::now().duration_since(UNIX_EPOCH).map(|elapsed| elapsed.as_secs_f64() * 1000.0).unwrap_or(0.0)
        })?,
    )?;
    {
        let state = state.clone();
        native.set(
            "reply",
            Function::new(ctx.clone(), move |id: f64, ok: bool, text: String| {
                if let Some(sender) = state.borrow_mut().replies.remove(&(id as u64)) {
                    let value: Value = serde_json::from_str(&text).unwrap_or(Value::String(text));
                    let _ = sender.send(if ok {
                        Ok(value)
                    } else {
                        Err(value.as_str().map(str::to_owned).unwrap_or_else(|| value.to_string()))
                    });
                }
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "log",
            Function::new(ctx.clone(), move |bot: String, kind: String, text: String| {
                shared.log(&bot, &kind, &text);
            })?,
        )?;
    }
    let console = shared.clone();
    native.set(
        "print",
        Function::new(ctx.clone(), move |stream: String, text: String| {
            if console.capture_console.load(Ordering::Relaxed) {
                console.log("", if stream == "err" { "error" } else { "console" }, &text);
            } else if stream == "err" {
                eprintln!("{text}");
            } else {
                println!("{text}");
            }
        })?,
    )?;
    {
        let shared = shared.clone();
        native.set(
            "count",
            Function::new(ctx.clone(), move |name: String, amount: f64| {
                shared.report.lock().count(&name, amount);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "counter",
            Function::new(ctx.clone(), move |name: String| -> f64 { shared.report.lock().counter(&name) })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "time",
            Function::new(ctx.clone(), move |name: String, millis: f64| {
                shared.report.lock().time(&name, millis);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "problem",
            Function::new(ctx.clone(), move |kind: String, bot: String, detail: String| {
                shared.engine.stats.add_named("problems", 1);
                // A script's error counts as a bot error (the `errors` metric).
                if kind == "error" {
                    shared.engine.stats.add_named("errors", 1);
                }
                shared.log(&bot, "problem", &format!("{kind}: {detail}"));
                shared.report.lock().problem(&kind, &bot, &detail);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "addBot",
            Function::new(ctx.clone(), move |summary: String| {
                let value: Value = serde_json::from_str(&summary).unwrap_or(Value::Null);
                shared.report.lock().add_bot(value);
            })?,
        )?;
    }
    {
        // A section of its own in the report (the survival run's `facets`): a JSON value under `name`, replaced when
        // set again.
        let shared = shared.clone();
        native.set(
            "reportSection",
            Function::new(ctx.clone(), move |name: String, json: String| {
                let value: Value = serde_json::from_str(&json).unwrap_or(Value::Null);
                shared.report.lock().set_section(&name, value);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "report",
            Function::new(ctx.clone(), move || -> String {
                let allow = shared.allow.read().clone();
                shared.report.lock().to_json(&allow).to_string()
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native
            .set("settings", Function::new(ctx.clone(), move || -> String { shared.settings.read().to_string() })?)?;
    }
    {
        // Where the run's bots go and how they get in; the secret itself stays on this side.
        let shared = shared.clone();
        native.set(
            "connection",
            Function::new(ctx.clone(), move || -> String {
                let connection = shared.connection.read();
                json!({ "address": connection.address,"edition":if connection.bedrock{"bedrock"}else{"java"} })
                    .to_string()
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "stopping",
            Function::new(ctx.clone(), move || -> bool { shared.stopping.load(Ordering::Relaxed) })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "setStopping",
            Function::new(ctx.clone(), move |value: bool| shared.stopping.store(value, Ordering::Relaxed))?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "botNames",
            Function::new(ctx.clone(), move || -> String { json!(*shared.bot_names.read()).to_string() })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "addBotName",
            Function::new(ctx.clone(), move |name: String| {
                let mut names = shared.bot_names.write();
                if !names.contains(&name) {
                    names.push(name);
                }
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "stats",
            Function::new(ctx.clone(), move || -> String {
                let mut map = serde_json::Map::new();
                for (name, value) in shared.engine.stats.values() {
                    map.insert(name.to_owned(), json!(value));
                }
                Value::Object(map).to_string()
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "addStat",
            Function::new(ctx.clone(), move |name: String, amount: f64| {
                shared.engine.stats.add_named(&name, amount.max(0.0) as u64);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        // One GOAP plan search: how long it took (ms) and whether it found a plan (the planner metrics).
        native.set(
            "recordPlan",
            Function::new(ctx.clone(), move |millis: f64, found: bool| {
                shared.engine.stats.record_plan(millis.max(0.0) as u64, found);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "hud",
            Function::new(ctx.clone(), move |name: String, info: String| {
                let value: Value = serde_json::from_str(&info).unwrap_or(Value::Null);
                shared.hud.write().insert(name, value);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "exit",
            Function::new(ctx.clone(), move |code: f64| {
                shared.exit_code.store(code as i32, Ordering::Relaxed);
                shared.stopping.store(true, Ordering::Relaxed);
            })?,
        )?;
    }
    native.set("env", Function::new(ctx.clone(), |name: String| -> Option<String> { std::env::var(name).ok() })?)?;
    native.set(
        "readFile",
        Function::new(ctx.clone(), |path: String| -> Option<String> { std::fs::read_to_string(path).ok() })?,
    )?;
    native.set(
        "writeFile",
        Function::new(ctx.clone(), move |ctx: Ctx<'js>, path: String, text: String| -> rquickjs::Result<()> {
            let path = PathBuf::from(path);
            if let Some(parent) = path.parent() {
                let _ = std::fs::create_dir_all(parent);
            }
            std::fs::write(&path, text)
                .map_err(|error| js_error(&ctx, format!("could not write {}: {error}", path.display())))
        })?,
    )?;
    native.set(
        "listDir",
        Function::new(ctx.clone(), |path: String| -> String {
            let mut out = Vec::new();
            if let Ok(entries) = std::fs::read_dir(&path) {
                for entry in entries.flatten() {
                    let file_type = entry.file_type().ok();
                    out.push(json!({
                        "name": entry.file_name().to_string_lossy(),
                        "dir": file_type.map(|kind| kind.is_dir()).unwrap_or(false),
                    }));
                }
            }
            Value::Array(out).to_string()
        })?,
    )?;
    {
        let shared = shared.clone();
        native
            .set("cwd", Function::new(ctx.clone(), move || -> String { shared.cwd.to_string_lossy().to_string() })?)?;
    }
    {
        let shared = shared.clone();
        native.set(
            "scriptDirs",
            Function::new(ctx.clone(), move || -> String {
                let dirs: Vec<String> =
                    shared.dirs.0.read().iter().map(|dir| dir.to_string_lossy().to_string()).collect();
                json!(dirs).to_string()
            })?,
        )?;
    }
    native.set(
        "bundled",
        Function::new(ctx.clone(), |folder: String| -> String {
            let list: Vec<Value> =
                crate::modules::bundled_folder(&folder).into_iter().map(|(path, _)| json!(path)).collect();
            Value::Array(list).to_string()
        })?,
    )?;
    native.set(
        "bundledText",
        Function::new(ctx.clone(), |path: String| -> Option<String> { crate::modules::bundled_text(&path) })?,
    )?;
    native.set(
        "stripTypes",
        Function::new(ctx.clone(), move |ctx: Ctx<'js>, path: String, source: String| -> rquickjs::Result<String> {
            crate::ts::strip_types(&path, &source).map_err(|error| js_error(&ctx, format!("{error:#}")))
        })?,
    )?;
    {
        let shared = shared.clone();
        native.set(
            "rememberSent",
            Function::new(ctx.clone(), move |text: String, name: Option<String>| {
                if text.trim().chars().count() < 3 {
                    return;
                }
                let mut sent = shared.sent.lock();
                sent.push_back((text, name));
                if sent.len() > 300 {
                    sent.pop_front();
                }
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "echoesBots",
            Function::new(ctx.clone(), move |text: String| -> bool {
                let sent = shared.sent.lock();
                for (typed, name) in sent.iter() {
                    if !text.contains(typed.as_str()) {
                        continue;
                    }
                    match name {
                        None => return true,
                        Some(name) if text.contains(name.as_str()) => return true,
                        Some(_) => {}
                    }
                }
                false
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "kvGet",
            Function::new(ctx.clone(), move |key: String| -> String {
                shared.kv.read().get(&key).cloned().unwrap_or(Value::Null).to_string()
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "kvSet",
            Function::new(ctx.clone(), move |key: String, value: String| {
                let value: Value = serde_json::from_str(&value).unwrap_or(Value::Null);
                shared.kv.write().insert(key, value);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "kvSetIfAbsent",
            Function::new(ctx.clone(), move |key: String, value: String| -> String {
                let value: Value = serde_json::from_str(&value).unwrap_or(Value::Null);
                let mut store = shared.kv.write();
                // A key set to null is absent: a squad builder gives a claimed step back with sharedSet(key, null).
                let held = store.entry(key).or_insert(Value::Null);
                if held.is_null() {
                    *held = value;
                }
                held.to_string()
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "rejoining",
            Function::new(ctx.clone(), move |delta: i32| {
                shared.rejoining.fetch_add(delta, Ordering::Relaxed);
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "kvIncrement",
            Function::new(ctx.clone(), move |key: String| -> f64 {
                let mut store = shared.kv.write();
                let next = store.get(&key).and_then(Value::as_f64).unwrap_or(0.0) + 1.0;
                store.insert(key, json!(next));
                next
            })?,
        )?;
    }
    {
        let shared = shared.clone();
        native.set(
            "snapshotTick",
            Function::new(ctx.clone(), move || -> f64 {
                shared.engines[index % shared.engines.len()].snapshots.tick() as f64
            })?,
        )?;
    }
    native.set(
        "stateInfo",
        Function::new(ctx.clone(), |id: f64| -> String {
            match azalea::block::BlockState::try_from(id as u32) {
                Ok(state) => azaleajs_engine::ops::block_json(azalea::BlockPos::new(0, 0, 0), state).to_string(),
                Err(_) => "null".to_owned(),
            }
        })?,
    )?;
    {
        let shared = shared.clone();
        native.set(
            "recordAck",
            Function::new(ctx.clone(), move |millis: f64| {
                shared.engine.stats.ack.record_micros((millis.max(0.0) * 1000.0) as u64);
            })?,
        )?;
    }
    native.set(
        "registry",
        Function::new(ctx.clone(), || -> String { azaleajs_engine::registry::registry_json().to_owned() })?,
    )?;
    native.set(
        "mining",
        Function::new(ctx.clone(), |block: String| -> String {
            azaleajs_engine::registry::mining_json(&block).unwrap_or(Value::Null).to_string()
        })?,
    )?;
    // The shared class table (azaleajs_engine::classes): set by the first runtime that builds it from the rules
    // (azaleajs:classes), read by the others, so every bot of the process sees one table.
    native.set(
        "classTableSet",
        Function::new(ctx.clone(), |ctx: Ctx<'js>, json: String| -> rquickjs::Result<f64> {
            let value: Value = serde_json::from_str(&json).unwrap_or(Value::Null);
            let list = |key: &str| -> Vec<u16> {
                value[key]
                    .as_array()
                    .map(|list| list.iter().map(|record| record.as_u64().unwrap_or(0) as u16).collect())
                    .unwrap_or_default()
            };
            azaleajs_engine::classes::set(list("blocks"), list("items"), list("entities"))
                .map(|generation| generation as f64)
                .map_err(|error| js_error(&ctx, format!("{error:#}")))
        })?,
    )?;
    native.set(
        "classTableGet",
        Function::new(ctx.clone(), || -> String {
            match azaleajs_engine::classes::get() {
                Some(table) => json!({ "generation": table.generation, "blocks": table.blocks, "items": table.items,
                    "entities": table.entities })
                .to_string(),
                None => "null".to_owned(),
            }
        })?,
    )?;
    // The server jar's game data (azaleajs_engine::gamedata), loaded on the first call.
    native.set(
        "gameData",
        Function::new(ctx.clone(), |ctx: Ctx<'js>, what: String, args: String| -> rquickjs::Result<String> {
            let args: Value = serde_json::from_str(&args).unwrap_or(Value::Null);
            azaleajs_engine::gamedata::query(&what, &args)
                .map(|value| value.to_string())
                .map_err(|error| js_error(&ctx, format!("{error:#}")))
        })?,
    )?;
    let _ = JsValue::new_undefined(ctx.clone());
    ctx.globals().set("__azaleajs", native)?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_scenario_server_applies_when_the_command_line_gave_none() {
        let base = Connection { address: "localhost:25565".to_owned(), default_address: true, ..Default::default() };
        let run = base.for_scenario(Some("play.example:25570"));
        assert_eq!(run.address, "play.example:25570");
        // The base stays as it was for the next run.
        assert_eq!(base.address, "localhost:25565");
        let given = Connection { address: "127.0.0.1:25610".to_owned(), default_address: false, ..Default::default() };
        assert_eq!(given.for_scenario(Some("play.example")).address, "127.0.0.1:25610");
    }
}
