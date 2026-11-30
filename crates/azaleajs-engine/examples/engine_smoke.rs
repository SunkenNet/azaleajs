//! Joins two bots, walks one with the pathfinder and digs a block below the other.
//! usage: cargo run -p azaleajs-engine --example engine_smoke -- 127.0.0.1:25580
use std::time::{Duration, Instant};

use azaleajs_engine::ops::{self, BotCtl, OpResult};
use azaleajs_engine::{Admission, Auth, BotMsg, BotSpec, Engine};
use serde_json::json;

fn main() -> anyhow::Result<()> {
    let address = std::env::args().nth(1).unwrap_or_else(|| "127.0.0.1:25580".to_owned());
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
        .with_writer(std::io::stderr)
        .init();
    let engine = Engine::start(None)?;
    let (tx, rx) = crossbeam_channel::unbounded();
    for name in ["smoke_walker", "smoke_digger"] {
        let spec = BotSpec {
            username: name.to_owned(),
            address: address.clone(),
            handshake_host: None,
            admission: Admission::None,
            auth: Auth::Offline,
            view_distance: 4,
            simulated: false,
        };
        engine.spawn(engine.next_bot_id(), spec, tx.clone());
    }
    let mut ctls = std::collections::HashMap::new();
    let mut spawned = std::collections::HashSet::new();
    let mut pendings: Vec<(u64, &str, ops::Pending)> = Vec::new();
    let started = Instant::now();
    let mut ticks = 0u64;
    while started.elapsed() < Duration::from_secs(45) {
        let Ok(message) = rx.recv_timeout(Duration::from_millis(200)) else { continue };
        match message {
            BotMsg::Started { id, client } => {
                ctls.insert(id, BotCtl::new(client, engine.stats.clone()));
            }
            BotMsg::Event { id, name, data } => {
                if name != "chunkColumnLoad"
                    && name != "entitySpawn"
                    && name != "blockUpdate"
                    && name != "time"
                    && name != "setSlot"
                {
                    println!("bot {id} {name} {}", data.to_string().chars().take(160).collect::<String>());
                }
                if name == "spawn" && spawned.insert(id) {
                    let ctl = ctls.get_mut(&id).unwrap();
                    std::thread::sleep(Duration::from_millis(1500));
                    let state = ops::call(ctl, "state", &json!({})).unwrap();
                    let OpResult::Done(state) = state else { panic!() };
                    println!("state {state}");
                    let p = &state["position"];
                    let (x, y, z) = (p["x"].as_f64().unwrap(), p["y"].as_f64().unwrap(), p["z"].as_f64().unwrap());
                    if id == 1 {
                        let goal = json!({ "goal": { "type": "nearXZ", "x": x + 12.0, "z": z + 5.0, "range": 1.5 } });
                        if let OpResult::Pending(pending) = ops::call(ctl, "goto", &goal).unwrap() {
                            pendings.push((id, "goto", pending));
                        }
                    } else {
                        let below = json!({ "x": x, "y": y - 1.0, "z": z });
                        let OpResult::Done(block) = ops::call(ctl, "blockAt", &below).unwrap() else { panic!() };
                        println!("block below {block}");
                        let OpResult::Done(found) = ops::call(
                            ctl,
                            "findBlocks",
                            &json!({ "names": ["grass_block", "dirt", "stone"], "maxDistance": 8, "count": 3 }),
                        )
                        .unwrap() else {
                            panic!()
                        };
                        println!("found {found}");
                        let OpResult::Done(entities) =
                            ops::call(ctl, "entities", &json!({ "maxDistance": 64 })).unwrap()
                        else {
                            panic!()
                        };
                        println!("entities {}", entities.as_array().map(|a| a.len()).unwrap_or(0));
                        ops::call(ctl, "chat", &json!({ "text": "hello from azaleajs" })).unwrap();
                        if let OpResult::Pending(pending) = ops::call(ctl, "dig", &below).unwrap() {
                            pendings.push((id, "dig", pending));
                        }
                    }
                }
            }
            BotMsg::Tick { id, .. } => {
                ticks += 1;
                let mut index = 0;
                while index < pendings.len() {
                    if pendings[index].0 != id {
                        index += 1;
                        continue;
                    }
                    let client = ctls[&id].client.clone();
                    if let Some(result) = (pendings[index].2)(&client) {
                        println!("bot {id} {} -> {:?}", pendings[index].1, result);
                        drop(pendings.remove(index));
                    } else {
                        index += 1;
                    }
                }
            }
            BotMsg::Ended { id, reason } => println!("bot {id} ended: {reason}"),
        }
        if spawned.len() == 2 && pendings.is_empty() && ticks > 200 {
            break;
        }
    }
    for (name, value) in engine.stats.values() {
        if value > 0 {
            print!("{name}={value} ");
        }
    }
    println!();
    Ok(())
}
