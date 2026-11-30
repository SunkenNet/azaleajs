//! A bot its script lets go of before the engine has its client (a join that timed out against a slow server) is
//! disconnected as soon as its client starts. Before, `disconnect()` failed quietly on a bot with no client yet, and
//! the connection went on joining and playing with nobody holding it: the 2,100-bot scale run had about 1,200 such
//! bots online that the report counted as failed joins.

use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use azaleajs_engine::Engine;
use azaleajs_js::{Host, HostConfig};
use serde_json::json;

#[test]
fn a_bot_let_go_before_it_started_is_disconnected_when_it_does() {
    let engine = Engine::start_simulated().expect("engine");
    let host = Host::start(
        engine.clone(),
        HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "early-quit".to_owned() },
    )
    .expect("host");
    // Join and let go in one call: the runtime cannot have handled the bot's start in between.
    let result = host
        .call(
            0,
            "__azaleajs_eval",
            json!({ "code": r#"
                const { Client } = await import('azaleajs:client');
                const client = Client.join({ username: 'early_quit', simulated: true });
                client.disconnect();
                return { id: client._id, ended: client._ended };
            "# }),
            Duration::from_secs(30),
        )
        .expect("eval");
    assert_eq!(result["ended"], true, "{result}");
    let id = result["id"].as_u64().expect("bot id");
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    let entity = bot.entity.to_bits();
    // The client is disconnected as a quit: marked quitting, and once the disconnect is through, not counted as lost.
    // A fast engine can get through both between two polls, so either outcome counts.
    let until = Instant::now() + Duration::from_secs(10);
    loop {
        if engine.stats.disconnects.load(Ordering::Relaxed) > 0 {
            assert_eq!(engine.stats.lost.load(Ordering::Relaxed), 0, "the bot was let go, not lost");
            break;
        }
        if engine.stats.quitting.lock().contains(&entity) {
            break;
        }
        assert!(Instant::now() < until, "the connection was not closed when its client started");
        std::thread::sleep(Duration::from_millis(5));
    }
}
