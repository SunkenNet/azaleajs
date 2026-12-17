//! One headless Bedrock player per bot. Only the session thread touches its
//! control socket. QuickJS reads snapshots and sends actions through a channel.
mod control;
mod snapshot;

use std::net::{IpAddr, SocketAddr};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering::*};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use anyhow::{Context, Result, bail, ensure};
use azaleajs_engine::{Auth, BotId, BotMsg, BotSpec, Stats};
use crossbeam_channel::{Receiver, Sender, bounded};
use parking_lot::RwLock;
use serde_json::{Value, json};

use control::Control;
pub use control::binary;
use snapshot::Snapshot;

pub const DEFAULT_SERVER: &str = "127.0.0.1:19132";

pub fn address(server: &str) -> Result<SocketAddr> {
    let server = server.trim();
    let normalized = if server == "localhost" || server.starts_with("localhost:") {
        server.replacen("localhost", "127.0.0.1", 1)
    } else {
        server.to_owned()
    };
    let addr = match normalized.parse::<IpAddr>() {
        Ok(ip) => SocketAddr::new(ip, 19132),
        Err(_) => normalized.parse().context("Bedrock needs localhost or a loopback IP and optional port")?,
    };
    ensure!(addr.ip().is_loopback() && addr.port() != 0, "Bedrock tests require a loopback server with a nonzero port");
    Ok(addr)
}

struct Request {
    command: Value,
    result: Sender<Result<Value>>,
}

pub struct Client {
    tx: Sender<Request>,
    stop: Arc<AtomicBool>,
    thread: Option<JoinHandle<()>>,
    snapshot: Arc<RwLock<Snapshot>>,
    stats: Arc<Stats>,
}

impl Drop for Client {
    fn drop(&mut self) {
        self.disconnect();
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

impl Client {
    pub fn spawn(id: BotId, spec: &BotSpec, sink: Sender<BotMsg>, stats: Arc<Stats>) -> Result<Self> {
        ensure!(
            matches!(spec.auth, Auth::Offline) && !spec.simulated && spec.handshake_host.is_none(),
            "Bedrock needs offline auth without simulated or handshakeHost"
        );
        let binary = binary()?;
        let addr = address(&spec.address)?.to_string();
        let name = spec.username.clone();
        let (tx, rx) = bounded(8);
        let snapshot = Arc::new(RwLock::new(Snapshot::default()));
        let stop = Arc::new(AtomicBool::new(false));
        let mut session = Session {
            id,
            sink,
            stats: stats.clone(),
            stop: stop.clone(),
            rx,
            snapshot: snapshot.clone(),
            ticks: Default::default(),
            online: false,
            goal: None,
        };
        stats.connect_attempts.fetch_add(1, Relaxed);
        let thread = thread::Builder::new().name(format!("bedrock-{id}")).spawn(move || {
            let result = Control::launch(&binary, &name, &addr, &session.stop)
                .and_then(|mut control| session.run(&mut control, &name));
            let quit = session.stop.load(Relaxed);
            let reason = if quit {
                "quit".to_owned()
            } else {
                result.err().map(|e| format!("{e:#}")).unwrap_or_else(|| "disconnected".into())
            };
            if session.online {
                session.stats.online.fetch_sub(1, Relaxed);
                session.stats.disconnects.fetch_add(1, Relaxed);
                if !quit {
                    session.stats.lost.fetch_add(1, Relaxed);
                    session.stats.record_disconnected(&name, "play", &reason);
                }
            } else if !quit {
                session.stats.record_failed_connect(&name, &reason);
                session.stats.errors.fetch_add(1, Relaxed);
            }
            let _ = session.sink.send(BotMsg::Ended { id, reason });
        })?;
        Ok(Self { tx, stop, thread: Some(thread), snapshot, stats })
    }

    pub fn disconnect(&self) {
        self.stop.store(true, Relaxed);
    }

    fn request(&self, command: Value) -> Result<Receiver<Result<Value>>> {
        let (result, rx) = bounded(1);
        self.tx.try_send(Request { command, result }).map_err(|_| anyhow::anyhow!("Bedrock player unavailable"))?;
        Ok(rx)
    }

    pub fn goto(&self, args: &Value) -> Result<Receiver<Result<Value>>> {
        self.request(json!({"cmd":"goto","goal":args["goal"]}))
    }

    pub fn call(&self, op: &str, args: &Value) -> Result<Value> {
        if op == "disconnect" {
            self.disconnect();
            return Ok(Value::Null);
        }
        let mut command = match op {
            "chat" | "sendCommand" => {
                let text = if op == "chat" {
                    args["text"].as_str().unwrap_or_default().to_owned()
                } else {
                    format!("/{}", args["command"].as_str().unwrap_or_default().trim_start_matches('/'))
                };
                self.stats.add_named(if text.starts_with('/') { "commands" } else { "chats" }, 1);
                json!({"cmd":"chat","text":text})
            }
            "walk" | "sprint" => movement(args["direction"].as_str().unwrap_or("none"), op == "sprint")?,
            "setDirection" => json!({"cmd":"input","look":{"yaw":args["yRot"],"pitch":args["xRot"]}}),
            "lookAt" => self.snapshot.read().look_at(args)?,
            "entityInteract" => json!({"cmd":"entityInteract","target":args["id"]}),
            "swingArm" => json!({"cmd":"input","press":["MouseLeft"]}),
            "startUseItem" => json!({"cmd":"input","press":["MouseRight"]}),
            "jump" => json!({"cmd":"input","press":["key.jump"]}),
            "setJumping" => json!({"cmd":"input","jump":args["jumping"]}),
            "setCrouching" => json!({"cmd":"input","sneak":args["crouching"]}),
            "setSelectedHotbarSlot" => {
                json!({"cmd":"input","hotbar":args["slot"].as_u64().context("slot required")?+1})
            }
            "startGoto" => json!({"cmd":"startGoto","goal":args["goal"]}),
            "stopPathfinding" => json!({"cmd":"stopPathfinding"}),
            "screenshot" => json!({"cmd":"screenshot","options":args}),
            "recordStart" => {
                json!({"cmd":"record_start","path":media_path(args)?,"fps":args["fps"].as_u64().unwrap_or(30),"audio":false,"fixed_clock":false})
            }
            "recordStop" => json!({"cmd":"record_stop"}),
            "traceStart" => json!({"cmd":"trace_start","path":trace_path(args)?}),
            "traceStop" => json!({"cmd":"trace_stop"}),
            "loadedColumns" | "column" => json!({"cmd":op,"x":args["x"],"z":args["z"]}),
            "lineOfSight" => json!({"cmd":op,"pairs":args["pairs"],"targets":args["targets"],
                "from":[args["x"],args["y"],args["z"]]}),
            "blockAt" | "raycast" => json!({"cmd":op, "from":[args["x"],args["y"],args["z"]],
                "to":[args["tx"],args["ty"],args["tz"]]}),
            "bedrockInput" => args.clone(),
            _ => return self.snapshot.read().query(op, args),
        };
        if op == "bedrockInput" {
            ensure!(command.is_object(), "input must be an object");
            command["cmd"] = json!("input");
        }
        self.request(command)?
            .recv_timeout(Duration::from_secs(35))
            .with_context(|| format!("Bedrock op {op} did not answer"))?
    }
}

fn media_path(args: &Value) -> Result<std::path::PathBuf> {
    let path = std::path::absolute(args["path"].as_str().context("recording needs a path")?)?;
    ensure!(path.extension().is_some_and(|ext| ext == "mp4"), "expected a .mp4 path");
    std::fs::create_dir_all(path.parent().context("missing recording directory")?)?;
    Ok(path)
}

fn trace_path(args: &Value) -> Result<std::path::PathBuf> {
    let path = std::path::absolute(args["path"].as_str().context("a movie trace needs a path")?)?;
    ensure!(path.to_string_lossy().ends_with(".gob.gz"), "expected a .gob.gz path");
    std::fs::create_dir_all(path.parent().context("missing trace directory")?)?;
    Ok(path)
}

fn movement(direction: &str, sprint: bool) -> Result<Value> {
    let (forward, strafe) = match direction {
        "forward" => (1, 0),
        "backward" => (-1, 0),
        "left" => (0, -1),
        "right" => (0, 1),
        "forwardLeft" => (1, -1),
        "forwardRight" => (1, 1),
        "backwardLeft" => (-1, -1),
        "backwardRight" => (-1, 1),
        "none" => (0, 0),
        _ => bail!("unknown walk direction {direction}"),
    };
    Ok(json!({"cmd":"input","move":{"forward":forward,"strafe":strafe},"sprint":sprint}))
}

struct Session {
    id: BotId,
    sink: Sender<BotMsg>,
    stats: Arc<Stats>,
    stop: Arc<AtomicBool>,
    rx: Receiver<Request>,
    snapshot: Arc<RwLock<Snapshot>>,
    ticks: Arc<AtomicU32>,
    online: bool,
    goal: Option<Goal>,
}

struct Goal {
    point: Value,
    reply: Option<Sender<Result<Value>>>,
    deadline: Instant,
}

impl Session {
    fn event(&self, name: &'static str, data: Value) {
        let _ = self.sink.send(BotMsg::Event { id: self.id, name, data });
    }

    fn run(&mut self, control: &mut Control, name: &str) -> Result<()> {
        let start = Instant::now();
        let mut next = start;
        while !self.stop.load(Relaxed) {
            // Serve queued actions even if rendering the last frame took >50 ms.
            match self.rx.recv_deadline(next) {
                Ok(request) => {
                    self.action(control, request)?;
                    if Instant::now() < next {
                        continue;
                    }
                }
                Err(crossbeam_channel::RecvTimeoutError::Disconnected) => break,
                Err(crossbeam_channel::RecvTimeoutError::Timeout) => {}
            }
            next = Instant::now() + Duration::from_millis(50);
            let state = control.call(json!({"cmd":"state"}))?;
            if !self.online && !snapshot::ready(&state) {
                ensure!(start.elapsed() < Duration::from_secs(90), "BDS spawn timed out ({})", state["menu"]["screen"]);
                continue;
            }
            ensure!(state["in_world"] == true, "left BDS ({})", state["menu"]["screen"]);
            let events = self.snapshot.write().update(state, self.id);
            if !self.online {
                self.online = true;
                let elapsed = start.elapsed().as_millis() as u64;
                self.stats.connected.fetch_add(1, Relaxed);
                self.stats.logins.fetch_add(1, Relaxed);
                self.stats.login_times.record(elapsed);
                self.stats.record_join(elapsed);
                self.stats.record_in_play(name);
                self.stats.sessions.fetch_add(1, Relaxed);
                self.stats.online.fetch_add(1, Relaxed);
                self.event("bedrockReady", Value::Null);
                self.event("login", Value::Null);
                self.event("spawn", Value::Null);
            }
            for (event, data) in events {
                self.event(event, data);
            }
            self.step_goal(control)?;
            self.stats.ticks.fetch_add(1, Relaxed);
            if self.ticks.fetch_add(1, AcqRel) == 0 {
                self.sink.send(BotMsg::Tick { id: self.id, ticks: self.ticks.clone() })?;
            }
        }
        Ok(())
    }

    fn action(&mut self, control: &mut Control, request: Request) -> Result<()> {
        let Request { command, result } = request;
        let answer = match command["cmd"].as_str().unwrap_or_default() {
            "screenshot" => control.screenshot(&command["options"]),
            "startGoto" | "goto" => {
                let point = &command["goal"];
                if !matches!(point["type"].as_str(), Some("near" | "nearXZ" | "block" | "xz")) {
                    let _ = result.send(Err(anyhow::anyhow!("unsupported Bedrock goal {}", point["type"])));
                    return Ok(());
                }
                self.end_goal(false);
                let wait = command["cmd"] == "goto";
                self.goal = Some(Goal {
                    point: point.clone(),
                    reply: wait.then(|| result.clone()),
                    deadline: Instant::now() + Duration::from_secs(15),
                });
                self.snapshot.write().walking = true;
                self.stats.path_requests.fetch_add(1, Relaxed);
                if wait {
                    return Ok(());
                }
                Ok(Value::Null)
            }
            "stopPathfinding" => {
                self.end_goal(false);
                control.call(movement("none", false)?)
            }
            _ => control.call(command),
        };
        let _ = result.send(answer);
        Ok(())
    }

    fn end_goal(&mut self, reached: bool) {
        if let Some(goal) = self.goal.take() {
            self.snapshot.write().walking = false;
            if let Some(reply) = goal.reply {
                let _ = reply.send(Ok(json!({"reached":reached,"position":self.snapshot.read().state["position"]})));
            }
        }
    }

    // Direct steering for follow scripts. The client applies collision and gravity.
    fn step_goal(&mut self, control: &mut Control) -> Result<()> {
        let Some(goal) = &self.goal else { return Ok(()) };
        let (dx, mut dy, dz) = self.snapshot.read().delta(&goal.point)?;
        if matches!(goal.point["type"].as_str(), Some("nearXZ" | "xz")) {
            dy = 0.;
        }
        let reached = dx.hypot(dz).hypot(dy) <= goal.point["range"].as_f64().unwrap_or(0.65);
        if reached || Instant::now() >= goal.deadline {
            self.end_goal(reached);
            control.call(movement("none", false)?)?;
        } else {
            let mut command = movement("forward", false)?;
            command["look"] = json!({"yaw":-dx.atan2(dz).to_degrees(),"pitch":0});
            control.call(command)?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn only_local_offline_servers() {
        assert_eq!(address("localhost").unwrap().to_string(), DEFAULT_SERVER);
        assert_eq!(address("localhost:1234").unwrap().port(), 1234);
        assert!(address("[::1]:19132").is_ok());
        for invalid in ["127.0.0.1:0", "example.org", "192.0.2.1:19132", "localhost.example.org"] {
            assert!(address(invalid).is_err());
        }
    }
}
