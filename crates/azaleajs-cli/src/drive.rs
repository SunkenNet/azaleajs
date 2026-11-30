//! `azaleajs drive`: DrivenPlayer over a loopback JSON-lines control channel.
//!
//! It joins one player (`--name`), listens on 127.0.0.1 (`--listen`, or a free port printed on stdout as
//! `listening 127.0.0.1:<port>`), and answers each line a client sends:
//!
//!   {"id": 1, "tool": "mc_key", "input": {"key": "W", "action": "press"}}
//!   -> {"id": 1, "ok": true, "result": {...}}            (or "ok": false, "error": "...")
//!
//! Every mc_* tool of the MCP works (the `player` input is filled in). Short forms: {"op": "key", ...},
//! {"op": "look", ...}, {"op": "goto", ...}, {"op": "chat", "message": ...}, {"op": "state"}, {"op": "screenshot"}
//! (the PNG comes back base64 in result.pngs), {"op": "quit"} closes the player and the channel.

use std::io::{BufRead, BufReader, Write};
use std::net::{TcpListener, TcpStream};
use std::time::Duration;

use anyhow::{Result, anyhow};
use azaleajs_js::Host;
use serde_json::{Value, json};

use crate::common;
use crate::options::DriveArgs;

const CALL_TIMEOUT: Duration = Duration::from_secs(150);

fn answer(host: &Host, player: &str, message: &Value) -> (Value, bool) {
    let id = message.get("id").cloned().unwrap_or(Value::Null);
    let mut tool = message.get("tool").and_then(Value::as_str).map(str::to_owned);
    if tool.is_none()
        && let Some(op) = message.get("op").and_then(Value::as_str)
    {
        if op == "quit" {
            let _ = host.call(
                0,
                "__azaleajs_mc",
                json!({ "tool": "mc_close", "input": { "player": player } }),
                CALL_TIMEOUT,
            );
            return (json!({ "id": id, "ok": true, "result": "bye" }), true);
        }
        tool = Some(format!("mc_{op}"));
    }
    let Some(tool) = tool else {
        return (json!({ "id": id, "ok": false, "error": "a line needs `tool` (an mc_* name) or `op`" }), false);
    };
    let mut input = message.get("input").cloned().unwrap_or_else(|| message.clone());
    if let Value::Object(map) = &mut input {
        map.remove("op");
        map.remove("id");
        map.insert("player".to_owned(), json!(player));
    }
    match host.call(0, "__azaleajs_mc", json!({ "tool": tool, "input": input }), CALL_TIMEOUT) {
        Ok(result) => (json!({ "id": id, "ok": true, "result": result }), false),
        Err(error) => (json!({ "id": id, "ok": false, "error": format!("{error:#}") }), false),
    }
}

fn serve(host: &Host, player: &str, stream: TcpStream) -> Result<bool> {
    let reader = BufReader::new(stream.try_clone()?);
    let mut writer = stream;
    for line in reader.lines() {
        let line = line?;
        if line.trim().is_empty() {
            continue;
        }
        let (reply, quit) = match serde_json::from_str::<Value>(&line) {
            Ok(message) => answer(host, player, &message),
            Err(error) => (json!({ "ok": false, "error": format!("not JSON: {error}") }), false),
        };
        writeln!(writer, "{reply}")?;
        writer.flush()?;
        if quit {
            return Ok(true);
        }
    }
    Ok(false)
}

pub fn drive_command(args: DriveArgs) -> Result<i32> {
    azaleajs_engine::textures::set_sources(None, args.resource_packs.clone());
    let started = common::start(1, Vec::new(), std::env::current_dir()?, None)?;
    let host = started.host;
    *host.shared.connection.write() = common::connection(&args.connect)?;
    *host.shared.settings.write() = common::settings(None, false);
    host.call(0, "__azaleajs_import", json!({ "specifier": "azaleajs:mc" }), CALL_TIMEOUT)?;
    let launched = host
        .call(0, "__azaleajs_mc", json!({ "tool": "mc_launch", "input": { "player": args.name } }), CALL_TIMEOUT)
        .map_err(|error| anyhow!("{} could not join: {error:#}", args.name))?;
    eprintln!("joined: {launched}");
    let listener = TcpListener::bind(("127.0.0.1", args.listen))?;
    println!("listening {}", listener.local_addr()?);
    std::io::stdout().flush()?;
    for stream in listener.incoming() {
        let stream = stream?;
        match serve(&host, &args.name, stream) {
            Ok(true) => break,
            Ok(false) => continue,
            Err(error) => eprintln!("drive: {error:#}"),
        }
    }
    Ok(0)
}
