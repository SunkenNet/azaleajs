use super::*;

fn server() -> Server {
    Server::new(ConnectArgs::default(), std::env::temp_dir(), 1)
}

fn rpc(server: &mut Server, name: &str, arguments: Value) -> Value {
    handle(server, &json!({ "jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": { "name": name, "arguments": arguments } })).unwrap()
}

fn text_of(answer: &Value) -> String {
    answer["result"]["content"][0]["text"].as_str().unwrap_or_default().to_owned()
}

/// A scripts folder under the repository's run/ (not /tmp), empty.
fn scripts_folder(label: &str) -> PathBuf {
    let folder = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../run/test-mcp")
        .join(format!("{label}-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&folder);
    std::fs::create_dir_all(&folder).unwrap();
    std::fs::canonicalize(&folder).unwrap()
}

fn host() -> Arc<Host> {
    let engine = azaleajs_engine::Engine::start(None).unwrap();
    let config = azaleajs_js::HostConfig {
        threads: 1,
        script_dirs: vec![],
        cwd: std::env::temp_dir(),
        scenario: "mcp".to_owned(),
    };
    Arc::new(Host::start(engine, config).unwrap())
}

#[test]
fn json_rpc_over_lines() {
    let server = parking_lot::Mutex::new(server());
    let input = "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\"}\n{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\nnot json\n";
    let mut output = Vec::new();
    serve_lines(&server, input.as_bytes(), &mut output).unwrap();
    let lines: Vec<Value> =
        String::from_utf8(output).unwrap().lines().map(|line| serde_json::from_str(line).unwrap()).collect();
    assert_eq!(lines.len(), 2);
    assert_eq!(lines[0]["result"]["protocolVersion"], PROTOCOL_VERSION);
    assert_eq!(lines[0]["result"]["serverInfo"]["name"], "azaleajs");
    assert_eq!(lines[1]["error"]["code"], -32700);
}

#[test]
fn tool_names_are_mcp_names_and_unknown_ones_are_rpc_errors() {
    for tool in tools() {
        let name = tool["name"].as_str().unwrap();
        assert!(name.chars().all(|c| c.is_ascii_alphanumeric() || c == '_'), "{name}");
    }
    let mut stdio = server();
    let answer = rpc(&mut stdio, "nope", json!({}));
    assert_eq!(answer["error"], json!({ "code": -32602, "message": "unknown tool: nope" }), "{answer}");
    let unknown_method = handle(&mut stdio, &json!({ "jsonrpc": "2.0", "id": 1, "method": "frob" })).unwrap();
    assert_eq!(unknown_method["error"], json!({ "code": -32601, "message": "unknown method: frob" }));
}

#[test]
fn script_tools() {
    let folder = scripts_folder("scripts");
    let mut stdio = Server::new(ConnectArgs::default(), folder.clone(), 1);
    assert_eq!(
        text_of(&rpc(&mut stdio, "script_write", json!({ "name": "greeter", "content": "// héllo\n" }))),
        "wrote greeter.ts (9 chars)"
    );
    assert_eq!(
        text_of(&rpc(&mut stdio, "script_write", json!({ "name": "archetypes/pacer.js", "content": "a" }))),
        "wrote archetypes/pacer.js (1 chars)"
    );
    let listed: Value = serde_json::from_str(&text_of(&rpc(&mut stdio, "script_list", json!({})))).unwrap();
    assert_eq!(listed, json!(["archetypes/pacer.js", "greeter.ts"]));
    assert_eq!(text_of(&rpc(&mut stdio, "script_read", json!({ "name": "greeter.ts" }))), "// héllo\n");
    assert_eq!(
        text_of(&rpc(&mut stdio, "script_read", json!({ "name": "missing.ts" }))),
        "script not found: missing.ts"
    );
    assert!(
        text_of(&rpc(&mut stdio, "script_read", json!({ "name": "azaleajs:archetypes/wanderer" })))
            .contains("class Wanderer")
    );
    let bundled = text_of(&rpc(&mut stdio, "script_bundled", json!({})));
    assert!(bundled.contains("azaleajs:archetypes/wanderer") && bundled.contains("azaleajs:player"), "{bundled}");
    assert_eq!(text_of(&rpc(&mut stdio, "script_delete", json!({ "name": "greeter.ts" }))), "deleted greeter.ts");
    assert_eq!(text_of(&rpc(&mut stdio, "script_delete", json!({ "name": "greeter.ts" }))), "not found: greeter.ts");
    let escaped = rpc(&mut stdio, "script_read", json!({ "name": "../../etc/passwd" }));
    assert_eq!(escaped["result"]["isError"], true);
    assert_eq!(text_of(&escaped), "path escapes scripts directory: ../../etc/passwd");
    std::fs::remove_dir_all(&folder).unwrap();
}

#[test]
fn runs_are_named_by_id_else_the_newest() {
    let mut stdio = server();
    let answer = rpc(&mut stdio, "bots_report", json!({}));
    assert_eq!(
        (answer["result"]["isError"].clone(), text_of(&answer)),
        (json!(true), "no run yet; start one with bots_run".to_owned())
    );
    stdio.runs.insert(
        1,
        RunHandle {
            host: host(),
            thread: None,
            outcome: None,
            started: Instant::now(),
            description: "idle:1".to_owned(),
        },
    );
    assert_eq!(stdio.run_id(&json!({ "run": 1 })).unwrap(), 1);
    assert_eq!(stdio.run_id(&json!({})).unwrap(), 1, "no run given: the newest");
    assert_eq!(stdio.run_id(&json!({ "run": 2 })).unwrap_err().to_string(), "no run 2");
    for seconds in [json!(0.5), json!(3601)] {
        let answer = rpc(&mut stdio, "bots_run", json!({ "bots": "idle:1", "seconds": seconds }));
        assert!(text_of(&answer).contains("seconds is 1 to 3600"), "{seconds}: {answer}");
    }
    let answer = rpc(&mut stdio, "bots_run", json!({}));
    assert!(text_of(&answer).starts_with("give bots"), "{answer}");
}

// `run --mcp-port`: newline-delimited JSON-RPC on a TCP port, every tool, the live run as run 1.
#[test]
fn mcp_port_serves_the_run_over_tcp() {
    use std::io::{BufRead, BufReader, Write};
    let live = host();
    live.shared.bot_names.write().extend(["bot_0".to_owned(), "bot_1".to_owned()]);
    let server = serve_tcp(0, live, ConnectArgs::default(), std::env::temp_dir(), "survival:2".to_owned()).unwrap();
    let stream = std::net::TcpStream::connect(("127.0.0.1", server.port)).unwrap();
    let mut reader = BufReader::new(stream.try_clone().unwrap());
    let mut writer = stream;
    let mut ask = |request: Value| -> Value {
        writeln!(writer, "{request}").unwrap();
        let mut line = String::new();
        reader.read_line(&mut line).unwrap();
        serde_json::from_str(&line).unwrap()
    };
    let init = ask(json!({ "jsonrpc": "2.0", "id": 1, "method": "initialize" }));
    assert_eq!(init["result"]["serverInfo"]["name"], "azaleajs");
    let listed = ask(json!({ "jsonrpc": "2.0", "id": 2, "method": "tools/list" }));
    assert_eq!(listed["result"]["tools"].as_array().unwrap().len(), tools().len());
    let call = |name: &str| json!({ "jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": { "name": name, "arguments": {} } });
    let metrics: Value =
        serde_json::from_str(ask(call("metrics_snapshot"))["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!((metrics["run"].clone(), metrics["in_play"].clone()), (json!(1), json!(0)));
    let paths: Value =
        serde_json::from_str(ask(call("pathfinder_stats"))["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
    let keys: Vec<&str> = paths.as_object().unwrap().keys().map(String::as_str).collect();
    assert_eq!(keys, ["in_flight", "total_requests", "total_successes", "total_failures", "total_cancels"]);
    let runs: Value =
        serde_json::from_str(ask(call("bots_runs"))["result"]["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(runs[0]["state"], "running");
}

// An agent starts the registered server with every session: until a tool is called it leaves nothing behind.
#[test]
fn the_server_sleeps_until_the_first_tool_call() {
    let folder = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../run/test-mcp")
        .join(format!("asleep-{}", std::process::id()))
        .join("scripts");
    let _ = std::fs::remove_dir_all(&folder);
    let mut stdio = Server::asleep(ConnectArgs::default(), folder.clone(), 1, true);
    let init = handle(&mut stdio, &json!({ "jsonrpc": "2.0", "id": 1, "method": "initialize" })).unwrap();
    assert!(init["result"]["instructions"].as_str().unwrap().contains("stress"));
    let listed = handle(&mut stdio, &json!({ "jsonrpc": "2.0", "id": 2, "method": "tools/list" })).unwrap();
    assert_eq!(listed["result"]["tools"].as_array().unwrap().len(), tools().len());
    assert!(handle(&mut stdio, &json!({ "jsonrpc": "2.0", "method": "notifications/initialized" })).is_none());
    handle(&mut stdio, &json!({ "jsonrpc": "2.0", "id": 3, "method": "ping" })).unwrap();
    rpc(&mut stdio, "nope", json!({}));
    assert!(stdio.asleep && stdio.watcher.is_none() && stdio.driver.is_none());
    assert!(!folder.exists(), "a sleeping server made {}", folder.display());

    assert_eq!(text_of(&rpc(&mut stdio, "script_list", json!({}))), "[]");
    assert!(!stdio.asleep && stdio.watcher.is_some());
    assert!(folder.is_dir());
    assert_eq!(stdio.scripts, std::fs::canonicalize(&folder).unwrap());
    drop(stdio);
    std::fs::remove_dir_all(folder.parent().unwrap()).unwrap();
}

// bots_run and bots_play take sprint (a boolean), next to the ramp.
#[test]
fn the_runs_take_sprint() {
    let tools = tools();
    for name in ["bots_run", "bots_play"] {
        let tool = tools.iter().find(|tool| tool["name"] == name).expect(name);
        assert_eq!(tool["inputSchema"]["properties"]["sprint"]["type"], "boolean", "{name}");
    }
}

#[test]
fn edition_selects_a_local_bds_without_changing_the_java_default() {
    let default = ConnectArgs::default();
    assert_eq!(common::connection(&default).unwrap().address, "localhost:25565");
    let options = tool_connection(&default, &json!({"edition":"bedrock"})).unwrap();
    let bds = common::connection(&options).unwrap();
    assert!(bds.bedrock);
    assert_eq!(bds.address, "127.0.0.1:19132");
    let other = tool_connection(&options, &json!({"server":"localhost:19200"})).unwrap();
    assert_eq!(common::connection(&other).unwrap().address, "127.0.0.1:19200");
    let remote = tool_connection(&options, &json!({"server":"192.0.2.1"})).unwrap();
    assert!(common::connection(&remote).is_err());
    let online =
        ConnectArgs { auth: crate::options::AuthKind::Microsoft, email: Some("test@example.org".into()), ..options };
    assert!(common::connection(&online).is_err());
    assert!(tool_connection(&default, &json!({"edition":"other"})).is_err());
    for name in ["mc_launch", "bots_run", "bots_play"] {
        let tool = tools().into_iter().find(|tool| tool["name"] == name).unwrap();
        assert_eq!(tool["inputSchema"]["properties"]["edition"]["enum"], json!(["java", "bedrock"]));
    }
}

#[test]
fn full_view_only_for_manual_java_players() {
    let mut options = ConnectArgs::default();
    let defaults = json!({});
    assert_eq!(manual_connection(&options, &defaults).unwrap().view_distance, Some(32));
    assert_eq!(tool_connection(&options, &defaults).unwrap().view_distance, None);
    assert_eq!(manual_connection(&options, &json!({"edition":"bedrock"})).unwrap().view_distance, None);
    options.view_distance = Some(4);
    assert_eq!(manual_connection(&options, &defaults).unwrap().view_distance, Some(4));
}
