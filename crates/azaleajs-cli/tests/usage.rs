//! The command line: usage errors exit 2 before anything starts, a failed run or another error exits 1, and the
//! outputs go where they should (lines on stderr, the summary or JSON on stdout).

use std::io::{BufRead, BufReader, Write};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

fn azaleajs(args: &[&str]) -> (i32, String, String) {
    let output = Command::new(env!("CARGO_BIN_EXE_azaleajs"))
        .args(args)
        .env_remove("AZALEAJS_SERVER")
        .env_remove("AZALEAJS_HANDSHAKE_SECRET")
        .output()
        .expect("the binary runs");
    (
        output.status.code().unwrap_or(-1),
        String::from_utf8_lossy(&output.stdout).into_owned(),
        String::from_utf8_lossy(&output.stderr).into_owned(),
    )
}

/// A port nobody listens on.
fn closed_port() -> u16 {
    std::net::TcpListener::bind("127.0.0.1:0").unwrap().local_addr().unwrap().port()
}

#[test]
fn usage_errors_exit_2() {
    for (args, message) in [
        (&["run"][..], "nothing to run"),
        (&["run", "idle", "--mix", "idle:1"][..], "give a spec or --mix, not both"),
        (&["run", "idle", "--count", "20001"][..], "--count is 1 to 20000"),
        (&["run", "idle", "--threads", "65"][..], "--threads is 1 to 64"),
        (&["run", "idle", "--name", "a_long_prefix"][..], "--name is at most 11"),
        (&["run", "idle", "--session", "60s"][..], "--session needs --rejoin"),
        (&["run", "--mix", "wanderer:1.5"][..], "--mix is ARCHETYPE[:WEIGHT],..."),
        (&["run", "idle", "--watch"][..], "--watch needs a --scripts folder"),
        (&["run", "idle", "-o", "radius"][..], "-o radius: give key=value"),
        (
            &["run", "idle", "--handshake-secret", "not hex!"][..],
            "--handshake-secret: handshake secret is neither hex nor base64",
        ),
        (&["run", "idle", "--auth", "microsoft"][..], "--auth microsoft needs --email"),
    ] {
        let (code, _, stderr) = azaleajs(args);
        assert_eq!(code, 2, "{args:?}: {stderr}");
        assert!(stderr.contains(&format!("azaleajs: {message}")), "{args:?}: {stderr}");
    }
    // clap's own errors exit 2 too: an unknown flag, a bad duration, a missing value.
    for args in [&["run", "idle", "--frobnicate"][..], &["run", "idle", "--duration", "soon"], &["mcp-bridge"]] {
        let (code, _, stderr) = azaleajs(args);
        assert_eq!(code, 2, "{args:?}: {stderr}");
    }
}

#[test]
fn errors_and_failed_runs_exit_1() {
    let server = format!("127.0.0.1:{}", closed_port());
    let (code, _, stderr) =
        azaleajs(&["run", "nosuch-archetype:1", "--server", &server, "--duration", "1s", "--report", "/dev/null"]);
    assert_eq!(code, 1, "{stderr}");
    assert!(stderr.contains("no archetype \"nosuch-archetype\""), "{stderr}");
    let (code, _, stderr) = azaleajs(&["run", "idle", "--scripts", "/no/such/folder"]);
    assert_eq!(code, 1, "{stderr}");
    assert!(stderr.contains("no scripts folder /no/such/folder"), "{stderr}");
}

// A connection the server refuses ends the bot at once with the error, not after the 30 s join timeout: the failure
// can come before the bot's event channel exists (azaleajs-engine's EarlyConnectionFailures hands it over). The run
// fails: the start line and the connection line on stderr, the summary table and the report's path on stdout.
#[test]
fn a_refused_join_fails_the_run_at_once() {
    let server = format!("127.0.0.1:{}", closed_port());
    let started = Instant::now();
    let (code, stdout, stderr) =
        azaleajs(&["run", "idle:1", "--server", &server, "--duration", "20s", "--report", "/dev/null"]);
    let took = started.elapsed();
    assert_eq!(code, 1, "{stdout}{stderr}");
    assert!(took < Duration::from_secs(10), "took {took:?}: {stdout}{stderr}");
    assert!(stderr.contains(&format!("idle-1: 1 bot to {server} for 20s, 4 threads")), "{stderr}");
    assert!(stderr.contains("bot_0: connect failed: "), "{stderr}");
    assert!(stdout.starts_with("scenario idle-1: FAILED after "), "{stdout}");
    assert!(stdout.contains("join-failed x1"), "{stdout}");
    assert!(stdout.trim_end().ends_with("report: /dev/null"), "{stdout}");
}

// --json prints the report instead of the table; it carries the run's totals.
#[test]
fn json_prints_the_report() {
    let server = format!("127.0.0.1:{}", closed_port());
    let (code, stdout, stderr) = azaleajs(&[
        "run",
        "--mix",
        "idle:1",
        "--count",
        "2",
        "--server",
        &server,
        "--duration",
        "1s",
        "--json",
        "--report",
        "/dev/null",
    ]);
    assert_eq!(code, 1, "{stderr}");
    let report: serde_json::Value = serde_json::from_str(&stdout).expect("JSON on stdout");
    assert_eq!(report["passed"], false);
    assert_eq!(report["bots"].as_array().unwrap().len(), 2);
    assert_eq!(report["bots"][1]["name"], "bot_1");
    assert!(report["totals"]["counters"]["failed_connect"].as_u64().unwrap() >= 1, "{report}");
}

#[test]
fn list_prints_the_catalogue() {
    let (code, stdout, stderr) = azaleajs(&["list"]);
    assert_eq!(code, 0, "{stderr}");
    assert!(stdout.starts_with("archetypes:\n  "), "{stdout}");
    assert!(stdout.contains("\n\nscenarios:\n  "), "{stdout}");
    assert!(stdout.contains("  wanderer "), "{stdout}");
    let (code, stdout, _) = azaleajs(&["list", "--json"]);
    assert_eq!(code, 0);
    let catalog: serde_json::Value = serde_json::from_str(&stdout).unwrap();
    assert!(catalog["archetypes"].as_array().unwrap().iter().any(|archetype| archetype["id"] == "miner"));
}

// mcp-bridge: stdin's lines to a run's MCP port and its answers to stdout; stdin's end ends it, exit 0. A port it
// cannot reach is an error.
#[test]
fn mcp_bridge_pipes_stdio_to_the_port() {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let port = listener.local_addr().unwrap().port();
    let peer = std::thread::spawn(move || {
        let (stream, _) = listener.accept().unwrap();
        let mut reader = BufReader::new(stream.try_clone().unwrap());
        let mut writer = stream;
        let mut seen = Vec::new();
        let mut line = String::new();
        while reader.read_line(&mut line).unwrap() > 0 {
            seen.push(line.trim_end().to_owned());
            writeln!(writer, "{{\"echo\":{}}}", line.trim_end()).unwrap();
            line.clear();
        }
        seen
    });
    let mut child = Command::new(env!("CARGO_BIN_EXE_azaleajs"))
        .args(["mcp-bridge", "--port", &port.to_string()])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()
        .unwrap();
    let mut stdin = child.stdin.take().unwrap();
    let mut stdout = BufReader::new(child.stdout.take().unwrap());
    writeln!(stdin, "{{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}}").unwrap();
    let mut answer = String::new();
    stdout.read_line(&mut answer).unwrap();
    assert_eq!(answer.trim_end(), r#"{"echo":{"jsonrpc":"2.0","id":1,"method":"ping"}}"#);
    drop(stdin);
    assert_eq!(child.wait().unwrap().code(), Some(0));
    assert_eq!(peer.join().unwrap(), [r#"{"jsonrpc":"2.0","id":1,"method":"ping"}"#]);
    let (code, _, stderr) = azaleajs(&["mcp-bridge", "--port", &closed_port().to_string()]);
    assert_eq!(code, 1, "{stderr}");
    assert!(stderr.contains("cannot reach 127.0.0.1:"), "{stderr}");
}

// A server that takes the connection and never answers: the bot stays connecting.
fn silent_server() -> (u16, std::thread::JoinHandle<()>) {
    let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let port = listener.local_addr().unwrap().port();
    let thread = std::thread::spawn(move || {
        let mut held = Vec::new();
        listener.set_nonblocking(true).unwrap();
        let until = Instant::now() + Duration::from_secs(30);
        while Instant::now() < until {
            if let Ok((stream, _)) = listener.accept() {
                held.push(stream);
            }
            std::thread::sleep(Duration::from_millis(20));
        }
    });
    (port, thread)
}

#[cfg(unix)]
fn signal(child: &std::process::Child, signal: i32) {
    // SAFETY: kill(2) on our own child.
    unsafe {
        libc::kill(child.id() as libc::pid_t, signal);
    }
}

// The first Ctrl-C stops the run gracefully and says so; it still reports (exit 1: the bot never played).
#[cfg(unix)]
#[test]
fn ctrl_c_stops_the_run_gracefully() {
    let (port, _server) = silent_server();
    let server = format!("127.0.0.1:{port}");
    let spawn = || {
        Command::new(env!("CARGO_BIN_EXE_azaleajs"))
            .args(["run", "idle:1", "--server", &server, "--duration", "20s", "--report", "/dev/null"])
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .unwrap()
    };
    let child = spawn();
    std::thread::sleep(Duration::from_secs(2));
    signal(&child, libc::SIGINT);
    let output = child.wait_with_output().unwrap();
    let stderr = String::from_utf8_lossy(&output.stderr);
    assert_eq!(output.status.code(), Some(1), "{stderr}");
    assert!(stderr.contains("stopping the bots (again to quit at once)"), "{stderr}");
    assert!(String::from_utf8_lossy(&output.stdout).contains("FAILED"), "the report still printed");
}
