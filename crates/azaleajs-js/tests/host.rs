//! The runtime host without a server: evaluation, timers, module resolution, TypeScript and overrides.

use std::time::Duration;

use azaleajs_engine::Engine;
use azaleajs_js::{Host, HostConfig};
use serde_json::json;

fn host(dirs: Vec<std::path::PathBuf>) -> Host {
    let engine = Engine::start(None).expect("engine starts");
    let cwd = std::env::temp_dir();
    Host::start(engine, HostConfig { threads: 2, script_dirs: dirs, cwd, scenario: "test".to_owned() })
        .expect("host starts")
}

fn eval(host: &Host, runtime: usize, code: &str) -> serde_json::Value {
    host.call(runtime, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(20)).unwrap()
}

#[test]
fn evaluates_and_runs_timers_on_every_runtime() {
    let host = host(Vec::new());
    assert_eq!(eval(&host, 0, "return 1 + 2;"), json!(3));
    let waited = eval(
        &host,
        1,
        "const t = performance.now(); await new Promise(r => setTimeout(r, 120)); return performance.now() - t;",
    );
    assert!(waited.as_f64().unwrap() >= 110.0, "{waited}");
    let interval = eval(
        &host,
        0,
        "let n = 0; await new Promise(r => { const h = setInterval(() => { n++; if (n === 3) { clearInterval(h); r(); } }, 10); }); return n;",
    );
    assert_eq!(interval, json!(3));
}

#[test]
fn path_resolve_starts_from_the_working_folder() {
    let host = host(Vec::new());
    let cwd = std::env::temp_dir().to_string_lossy().trim_end_matches('/').to_owned();
    let resolved = eval(
        &host,
        0,
        "const p = await import('azaleajs:path'); return [p.resolve('./a/b'), p.resolve('a', '../c'), p.resolve('/x', 'y'), p.resolve('/x', '/z'), p.resolve('')];",
    );
    assert_eq!(resolved, json!([format!("{cwd}/a/b"), format!("{cwd}/c"), "/x/y", "/z", cwd]));
}

#[test]
fn errors_come_back_with_their_message() {
    let host = host(Vec::new());
    let error = host
        .call(0, "__azaleajs_eval", json!({ "code": "throw new Error('boom');" }), Duration::from_secs(10))
        .unwrap_err();
    assert!(error.to_string().contains("boom"), "{error}");
}

#[test]
fn resolves_bundled_typescript_and_overrides() {
    let dir = std::env::temp_dir().join(format!("azaleajs-host-test-{}", std::process::id()));
    std::fs::create_dir_all(dir.join("azaleajs")).unwrap();
    std::fs::write(dir.join("azaleajs/override-check.js"), "export const who = 'override';").unwrap();
    std::fs::write(
        dir.join("typed.ts"),
        "interface P { x: number }\nexport function twice(p: P): number { return p.x * 2; }\n",
    )
    .unwrap();
    let host = host(vec![dir.clone()]);
    let code = format!(
        "const typed = await import('{}'); const o = await import('azaleajs:override-check'); const r = await import('azaleajs:runtime'); return [typed.twice({{ x: 21 }}), o.who, typeof r.op];",
        dir.join("typed.ts").display()
    );
    assert_eq!(eval(&host, 0, &code), json!([42, "override", "function"]));
    let missing = host
        .call(1, "__azaleajs_eval", json!({ "code": "await import('left-pad');" }), Duration::from_secs(10))
        .unwrap_err();
    assert!(missing.to_string().contains("left-pad"), "{missing}");
    std::fs::remove_dir_all(dir).unwrap();
}

/// The catalogue `list` prints (__azaleajs_catalog): every bundled archetype with a description, sorted by id; a
/// --scripts folder's archetype and scenario marked as the folder's; and each scenario's bot count.
#[test]
fn list_catalogue_has_the_bundled_and_scripts_archetypes() {
    let folder = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join(format!("../../run/test-catalog-{}", std::process::id()));
    std::fs::create_dir_all(folder.join("archetypes")).unwrap();
    std::fs::create_dir_all(folder.join("scenarios")).unwrap();
    std::fs::write(
        folder.join("archetypes/cafe.mjs"),
        "import { Archetype } from 'azaleajs:bots';\nexport class Regular extends Archetype {\n  static id = 'cafe-regular';\n  static description = 'orders a coffee';\n}\n",
    )
    .unwrap();
    std::fs::write(
        folder.join("scenarios/rush.scenario.mjs"),
        "export default { description: 'lunch rush', bots: [{ archetype: 'cafe-regular', count: 3 }, { archetype: 'wanderer' }] };\n",
    )
    .unwrap();
    let host = host(vec![std::fs::canonicalize(&folder).unwrap()]);
    eval(&host, 0, "await import('azaleajs:run'); return null;");
    let catalog = host.call(0, "__azaleajs_catalog", json!({}), Duration::from_secs(60)).expect("catalog");
    std::fs::remove_dir_all(&folder).unwrap();
    let archetypes = catalog["archetypes"].as_array().unwrap();
    let find = |id: &str| archetypes.iter().find(|archetype| archetype["id"] == id).cloned();
    for id in [
        "afk",
        "autonomous",
        "brawler",
        "builder",
        "casual",
        "chaos",
        "chatter",
        "clicker",
        "commander",
        "crowd",
        "drifter",
        "eat",
        "explorer",
        "fighter",
        "flee",
        "follower",
        "fuzzer",
        "gatherer",
        "goap",
        "hide",
        "hopper",
        "hunter",
        "idle",
        "idler",
        "investigate",
        "lumberjack",
        "miner",
        "random-walk",
        "roam",
        "scout",
        "socialite",
        "squad",
        "survival",
        "survivor",
        "wanderer",
    ] {
        let listed = find(id).unwrap_or_else(|| panic!("{id} is not listed: {catalog}"));
        assert!(!listed["description"].as_str().unwrap_or_default().is_empty(), "{id}: {listed}");
        assert_eq!(listed["source"], "bundled", "{id}");
    }
    let ids: Vec<&str> = archetypes.iter().map(|archetype| archetype["id"].as_str().unwrap()).collect();
    let mut sorted = ids.clone();
    sorted.sort();
    assert_eq!(ids, sorted, "listed by id");
    assert_eq!(find("cafe-regular").unwrap()["source"], "scripts");
    assert_eq!(find("cafe-regular").unwrap()["description"], "orders a coffee");
    let scenarios = catalog["scenarios"].as_array().unwrap();
    let rush = scenarios.iter().find(|scenario| scenario["name"] == "rush").unwrap_or_else(|| panic!("{catalog}"));
    assert_eq!(rush["bots"], 4, "3 + 1 (a group with no count is one bot): {rush}");
    assert_eq!(rush["description"], "lunch rush");
    assert_eq!(rush["source"], "scripts");
    let smoke = scenarios.iter().find(|scenario| scenario["name"] == "smoke").expect("the bundled smoke scenario");
    assert_eq!(smoke["source"], "bundled");
}

// A sprinted run's script clock (azaleajs_js::clock): `Date`, `performance.now()` and timers move 50 ms a game tick of
// the runtime's engine (here on its own clock: no bot in lockstep), timers fire in virtual order, the wall timers and
// `machineNow()` stay on the wall, and sprint off brings the wall clock back to `Date`.
#[test]
fn the_script_clock_is_virtual_in_a_sprinted_run() {
    let host = host(Vec::new());
    host.set_sprint(true).expect("sprint on");
    let result = eval(
        &host,
        0,
        r#"
        const { wallSleep, machineNow } = await import('azaleajs:runtime');
        const d0 = Date.now();
        const p0 = performance.now();
        const order = [];
        await new Promise((resolve) => {
          setTimeout(() => order.push('c'), 120);
          setTimeout(() => order.push('a'), 40);
          setTimeout(() => order.push('b'), 40);
          setTimeout(resolve, 200);
        });
        const slept = Date.now() - d0;
        const dated = new Date().getTime() - d0;
        const w0 = machineNow();
        await wallSleep(60);
        return { order, slept, dated, perf: performance.now() - p0, wall: machineNow() - w0 };
        "#,
    );
    assert_eq!(result["order"], json!(["a", "b", "c"]), "{result}");
    let slept = result["slept"].as_f64().unwrap();
    assert!(slept >= 200.0 && slept % 50.0 == 0.0, "virtual time moves a tick at a time: {result}");
    assert_eq!(result["dated"].as_f64().unwrap() % 50.0, 0.0, "new Date() is virtual too: {result}");
    // performance.now() counts from the runtime's start in fractions of a millisecond: the difference of two readings
    // is a whole number of ticks only to a rounding error (250.00000000000003 on a CI runner).
    let perf = result["perf"].as_f64().unwrap();
    assert!(perf >= 200.0 && (perf - (perf / 50.0).round() * 50.0).abs() < 1e-6, "performance.now() too: {result}");
    assert!(result["wall"].as_f64().unwrap() >= 55.0, "wallSleep is wall time: {result}");
    assert!(host.shared.engine.sprint.ticks() >= 4, "the engine counted its ticks");

    host.set_sprint(false).expect("sprint off");
    let real = eval(
        &host,
        0,
        "const { machineNow } = await import('azaleajs:runtime'); const d0 = Date.now(); const m = machineNow(); while (machineNow() - m < 30) {} return Date.now() - d0;",
    );
    assert!(real.as_f64().unwrap() >= 25.0, "the wall clock again: {real}");
}

// Real time untouched: without sprint `Date` is the built-in one and time passes inside a synchronous loop.
#[test]
fn the_script_clock_is_the_wall_without_sprint() {
    let host = host(Vec::new());
    let result = eval(
        &host,
        1,
        "const { machineNow } = await import('azaleajs:runtime'); const d0 = Date.now(); const p0 = performance.now(); const m = machineNow(); while (machineNow() - m < 30) {} return [Date.now() - d0, performance.now() - p0, typeof Date.now];",
    );
    assert!(result[0].as_f64().unwrap() >= 25.0 && result[1].as_f64().unwrap() >= 25.0, "{result}");
    assert_eq!(host.shared.engine.sprint.ticks(), 0);
}
