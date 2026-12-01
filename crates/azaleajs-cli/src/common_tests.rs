use std::time::Duration;

use clap::Parser;
use serde_json::json;

use super::*;
use crate::options::{Cli, Command, parse_duration};

fn run_args(argv: &[&str]) -> RunArgs {
    let mut full = vec!["azaleajs", "run"];
    full.extend_from_slice(argv);
    match Cli::try_parse_from(full).expect("parses").command {
        Some(Command::Run(args)) => *args,
        _ => unreachable!(),
    }
}

#[test]
fn durations() {
    assert_eq!(parse_duration("90s"), Ok(Duration::from_secs(90)));
    assert_eq!(parse_duration("2m"), Ok(Duration::from_secs(120)));
    assert_eq!(parse_duration("1h"), Ok(Duration::from_secs(3600)));
    assert_eq!(parse_duration("500ms"), Ok(Duration::from_millis(500)));
    assert_eq!(parse_duration("30"), Ok(Duration::from_secs(30)), "plain seconds");
    assert_eq!(parse_duration("1.5s"), Ok(Duration::from_millis(1500)));
    for bad in ["soon", "5 days", "-3s", "PT5M", ""] {
        assert!(parse_duration(bad).is_err(), "{bad}");
    }
}

#[test]
fn defaults() {
    let args = run_args(&["smoke"]);
    assert_eq!(args.threads, 4);
    assert_eq!(args.progress_every, Duration::from_secs(5));
    assert_eq!(args.ping_every, Duration::from_secs(5));
    assert_eq!(args.connect.view_distance, 4);
    let spec = run_spec(&args);
    assert_eq!(spec.spec.as_deref(), Some("smoke"));
    assert_eq!((spec.count, spec.duration, spec.join_rate, spec.max_logins), (None, None, None, None));
    // A mix is one bot unless --count says.
    let spec = run_spec(&run_args(&["--mix", "wanderer:3,miner:1"]));
    assert_eq!((spec.mix.as_deref(), spec.count), (Some("wanderer:3,miner:1"), Some(1)));
}

#[test]
fn the_server_defaults_to_localhost_and_a_scenario_may_replace_it() {
    let made = connection(&ConnectArgs::default()).unwrap();
    assert_eq!(made.address, DEFAULT_SERVER);
    assert!(made.default_address);
    assert!(matches!(made.admission, Admission::None));
    let given = ConnectArgs { server: Some("play.example.net".to_owned()), ..Default::default() };
    let made = connection(&given).unwrap();
    assert_eq!(made.address, "play.example.net");
    assert!(!made.default_address);
}

#[test]
fn a_handshake_secret_is_hex_or_base64() {
    for secret in ["00112233445566778899aabbccddeeff", "ABEiM0RVZneImaq7zN3u/w=="] {
        let given = ConnectArgs { handshake_secret: Some(secret.to_owned()), ..Default::default() };
        match connection(&given).unwrap().admission {
            Admission::Handshake { secret } => assert_eq!(secret.len(), 16),
            other => panic!("{other:?}"),
        }
    }
    let blank = ConnectArgs { handshake_secret: Some("  ".to_owned()), ..Default::default() };
    assert!(matches!(connection(&blank).unwrap().admission, Admission::None), "a blank secret is none");
    let bad = ConnectArgs { handshake_secret: Some("not a secret!".to_owned()), ..Default::default() };
    assert_eq!(exit_code_of(&connection(&bad).unwrap_err()), 2);
}

#[test]
fn settings_carry_the_options_seed_and_sessions() {
    let args = run_args(&[
        "idle",
        "-o",
        "radius=8",
        "-o",
        "blocks=[\"stone\"]",
        "-o",
        "name=plain text",
        "--seed",
        "7",
        "--session",
        "5m",
        "--rejoin",
        "10s",
    ]);
    check_usage(&args).unwrap();
    let value = settings(Some(&args), false);
    assert_eq!(value["options"], json!({ "seed": 7, "radius": 8, "blocks": ["stone"], "name": "plain text" }));
    assert_eq!(value["session"], json!({ "seconds": 300.0, "rejoinSeconds": 10.0 }));
    assert_eq!(value["joinTimeoutMillis"], JOIN_TIMEOUT_MILLIS);
    assert_eq!(settings(None, true)["session"], Value::Null);
}

#[test]
fn usage_checks() {
    assert!(check_usage(&run_args(&["wanderer:3"])).is_ok());
    assert!(check_usage(&run_args(&["--mix", "wanderer:3,miner", "--count", "20000"])).is_ok());
    assert!(check_usage(&run_args(&["--mix", "wanderer:0,miner:2"])).is_ok());
    for argv in [
        &[][..],
        &["--mix", "wanderer:0"],
        &["--mix", "wanderer:-1"],
        &["idle", "--count", "0"],
        &["idle", "--join-rate", "0"],
        &["idle", "--max-logins", "0"],
        &["idle", "--name", "no spaces"],
        &["idle", "--rejoin", "5s", "--session", "1m", "--name", "abcdefghijkl"],
    ] {
        let error = check_usage(&run_args(argv)).expect_err(&format!("{argv:?}"));
        assert_eq!(exit_code_of(&error), 2, "{argv:?}");
    }
}

#[test]
fn the_default_report_goes_under_dot_azaleajs() {
    let path = report_path(&run_args(&["smoke"]), "wanderer:3");
    assert_eq!(path.parent(), Some(PathBuf::from(".azaleajs").join("reports").as_path()), "{}", path.display());
    let file = path.file_name().unwrap().to_string_lossy();
    assert!(file.starts_with("wanderer-3-") && file.ends_with(".json") && !file.contains(':'), "{file}");
    let given = run_args(&["smoke", "--report", "out/r.json"]);
    assert_eq!(report_path(&given, "smoke"), PathBuf::from("out/r.json"));
}

#[test]
fn the_catalogue_text() {
    let catalog = json!({
        "archetypes": [{ "id": "idle", "description": "stands" }, { "id": "wanderer", "description": "walks about" }],
        "scenarios": [{ "name": "smoke", "description": "a quick check", "bots": 3 }, { "name": "bare", "description": "", "bots": 1 }],
    });
    assert_eq!(
        catalog_text(&catalog),
        "archetypes:\n  idle           stands\n  wanderer       walks about\n\nscenarios:\n  smoke          3 bot(s): a quick check\n  bare           1 bot(s)\n"
    );
    assert!(catalog_text(&json!({ "archetypes": [], "scenarios": [] })).ends_with("scenarios:\n  none\n"));
}
