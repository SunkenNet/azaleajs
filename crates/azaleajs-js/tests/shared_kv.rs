//! The store every bot of a process shares (`player.sharedGet/sharedSet/sharedSetIfAbsent`), across runtimes. A squad
//! builder claims a blueprint step with sharedSetIfAbsent and gives it back with sharedSet(key, null) when it has no
//! blocks or the place failed; a step given back must be claimable again, or the squad never builds it (and calls
//! the blueprint complete with the step still empty).

use std::time::Duration;

use azaleajs_engine::Engine;
use azaleajs_js::{Host, HostConfig};
use serde_json::json;

fn eval(host: &Host, runtime: usize, code: &str) -> serde_json::Value {
    let code = format!("const {{ native }} = await import('azaleajs:runtime'); {code}");
    host.call(runtime, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(20)).unwrap()
}

#[test]
fn a_claim_given_back_with_null_can_be_taken_again() {
    let engine = Engine::start(None).expect("engine starts");
    let cwd = std::env::temp_dir();
    let host =
        Host::start(engine, HostConfig { threads: 2, script_dirs: Vec::new(), cwd, scenario: "test".to_owned() })
            .unwrap();
    let claim = |runtime: usize, who: &str| {
        eval(
            &host,
            runtime,
            &format!("return JSON.parse(native.kvSetIfAbsent('squad.0.claim.3', JSON.stringify('{who}')));"),
        )
    };
    assert_eq!(claim(0, "builder_a"), json!("builder_a"));
    assert_eq!(claim(1, "builder_b"), json!("builder_a"), "taken: the other builder gets the holder's name");
    // builder_a has no blocks and gives the step back (squad.js `build`).
    eval(&host, 0, "native.kvSet('squad.0.claim.3', JSON.stringify(null)); return null;");
    assert_eq!(claim(1, "builder_b"), json!("builder_b"), "a step given back is free again");
    assert_eq!(claim(0, "builder_a"), json!("builder_b"));
    // Any other value, false and 0 included, is a value.
    eval(&host, 0, "native.kvSet('squad.0.flag', JSON.stringify(false)); return null;");
    assert_eq!(
        eval(&host, 1, "return JSON.parse(native.kvSetIfAbsent('squad.0.flag', JSON.stringify(true)));"),
        json!(false)
    );
}
