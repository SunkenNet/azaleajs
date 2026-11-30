//! The miner's choice of block and the path finder's stop, under simulation (a bot with no server, on the stone
//! floor `join_world` lays at y = 63 with air below it).
//!
//! The miner picks blocks with an open face that a bare hand digs in time, not the nearest ore buried under the grass
//! (which no walk reaches), and a stop ends a search that found nothing
//! (patches/azalea/0006-stop-pathfinding-without-path.diff), so a walk to an unreachable block does not run until the
//! 15 s stall.

use std::time::{Duration, Instant};

use azalea::core::position::BlockPos;
use azalea::protocol::packets::game::ClientboundBlockUpdate;
use azalea::registry::builtin::BlockKind;
use azaleajs_engine::Engine;
use azaleajs_engine::sim::SimulatedBot;
use azaleajs_js::{Host, HostConfig};
use serde_json::{Value, json};

fn eval(host: &Host, code: &str) -> Value {
    host.call(0, "__azaleajs_eval", json!({ "code": code }), Duration::from_secs(30)).expect("eval")
}

fn wait_js(host: &Host, code: &str, timeout: Duration) -> Value {
    let until = Instant::now() + timeout;
    loop {
        let value = eval(host, code);
        if value != Value::Null && value != Value::Bool(false) {
            return value;
        }
        assert!(Instant::now() < until, "timed out waiting for: {code}");
        std::thread::sleep(Duration::from_millis(50));
    }
}

fn set_block(bot: &SimulatedBot, x: i32, y: i32, z: i32, kind: BlockKind) {
    bot.receive(ClientboundBlockUpdate { pos: BlockPos::new(x, y, z), block_state: kind.into() }).unwrap();
}

fn start() -> (Host, SimulatedBot) {
    let engine = Engine::start_simulated().expect("engine");
    let host = Host::start(
        engine.clone(),
        HostConfig { threads: 1, script_dirs: vec![], cwd: std::env::temp_dir(), scenario: "miner".to_owned() },
    )
    .expect("host");
    let id = eval(
        &host,
        r#"
        const { Client } = await import('azaleajs:client');
        const client = Client.join({ username: 'sim_miner', simulated: true });
        globalThis.client = client;
        globalThis.spawned = false;
        client.on('spawn', () => { globalThis.spawned = true; });
        return client._id;
        "#,
    );
    let id = id.as_u64().expect("bot id");
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    bot.join_world(0, 0).expect("join");
    wait_js(&host, "return globalThis.spawned;", Duration::from_secs(10));
    wait_js(&host, "return client.position().y < 64.1 && client.physics().onGround;", Duration::from_secs(10));
    (host, bot)
}

#[test]
fn miner_picks_open_blocks_and_a_stop_ends_a_hopeless_walk() {
    let (host, bot) = start();

    // A dirt block buried under the floor, stone on every side, nearer than a dirt block lying on the floor; and a
    // coal ore on the floor nearer still, which a bare hand takes 15 s on.
    set_block(&bot, 3, 62, 0, BlockKind::Dirt);
    for (x, y, z) in [(2, 62, 0), (4, 62, 0), (3, 62, 1), (3, 62, -1), (3, 61, 0)] {
        set_block(&bot, x, y, z, BlockKind::Stone);
    }
    set_block(&bot, 5, 64, 0, BlockKind::Dirt);
    set_block(&bot, 2, 64, 2, BlockKind::CoalOre);
    wait_js(
        &host,
        "return client.world().getBlockState({ x: 2, y: 64, z: 2 })?.kind === 'coal_ore';",
        Duration::from_secs(5),
    );

    let chosen = eval(
        &host,
        r#"
        const { Player } = await import('azaleajs:player');
        const { Miner } = await import('azaleajs:archetypes/miner');
        const player = new Player({ name: 'sim_miner' });
        player.client = client;
        const miner = new Miner(player, { report: null, options: {} });
        await miner.setup();
        const patient = new Miner(player, { report: null, options: { maxDigSeconds: 20 } });
        await patient.setup();
        const where = (block) => (block ? [block.kind, block.position.x, block.position.y, block.position.z] : null);
        const feet = client.position().floored();
        return {
          feet: [feet.x, feet.y, feet.z],
          nearestDirt: where(player.nearestBlock(['dirt'], 16)),
          dirt: where(miner.nearestOpenBlock(['dirt'], 16)),
          stone: where(miner.nearestOpenBlock(['stone'], 16)),
          oreOrDirt: where(miner.nearestOpenBlock(['coal_ore', 'dirt'], 16)),
          slowAllowed: where(patient.nearestOpenBlock(['coal_ore'], 16)),
        };
        "#,
    );
    // The plain nearest dirt is the buried one, which no walk reaches; the miner takes the one it can see.
    assert_eq!(chosen["nearestDirt"], json!(["dirt", 3, 62, 0]), "{chosen}");
    assert_eq!(chosen["dirt"], json!(["dirt", 5, 64, 0]), "{chosen}");
    // Stone: the floor, but not the block under its own feet.
    let stone = chosen["stone"].as_array().expect("a stone block");
    assert_eq!(stone[2], 63, "{chosen}");
    assert!(!(stone[1] == chosen["feet"][0] && stone[3] == chosen["feet"][2]), "under its feet: {chosen}");
    // Coal ore takes a bare hand 15 s: left alone (the limit is 8 s), unless the option allows it.
    assert_eq!(chosen["oreOrDirt"], json!(["dirt", 5, 64, 0]), "{chosen}");
    assert_eq!(chosen["slowAllowed"], json!(["coal_ore", 2, 64, 2]), "{chosen}");

    // A goal in the air over the floor: the search finds no step closer, so azalea holds no path. A stop must still
    // end the walk (it was ignored without a path, and the walk ran to the 15 s stall).
    let stopped = eval(
        &host,
        r#"
        const { BlockPosGoal } = await import('azaleajs:client');
        const started = Date.now();
        const walking = client.goto(new BlockPosGoal({ x: 0, y: 90, z: 0 }));
        // Stop once the path finder has the goal: a stop handled in the same frame as the goto it follows leaves that
        // goto running (patches/azalea/0009), which a starved test machine can make happen with any fixed delay.
        while (!client.pathfinderState().hasGoal && Date.now() - started < 4000) await client.waitTicks(1);
        await new Promise((resolve) => setTimeout(resolve, 1000));
        client.stopPathfinding(true);
        const result = await walking;
        await client.waitTicks(2);
        const state = client.pathfinderState();
        return { millis: Date.now() - started, reached: result.reached, stalled: result.stalled ?? false,
          hasGoal: state.hasGoal, calculating: state.calculating };
        "#,
    );
    assert!(stopped["millis"].as_u64().unwrap() < 5000, "the stop did not end the walk: {stopped}");
    assert_eq!(stopped["reached"], false, "{stopped}");
    assert_eq!(stopped["stalled"], false, "{stopped}");
    assert_eq!(stopped["hasGoal"], false, "{stopped}");
    assert_eq!(stopped["calculating"], false, "{stopped}");
}
