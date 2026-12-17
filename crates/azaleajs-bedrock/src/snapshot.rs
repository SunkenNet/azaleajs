//! Translate Bedrock player, inventory and chat into the shared script vocabulary.
use anyhow::{Context, Result, bail};
use azaleajs_engine::classify;
use serde_json::{Value, json};

pub fn ready(frame: &Value) -> bool {
    frame["in_world"] == true
        && frame["feet"].is_array()
        && frame["chunks"]["loaded_columns"].as_u64().unwrap_or(0) > 0
        && frame["screens"]
            .as_array()
            .is_some_and(|s| s.iter().any(|v| v == "Gameplay") && !s.iter().any(|v| v == "Loading"))
}

#[derive(Default)]
pub struct Snapshot {
    pub state: Value,
    pub walking: bool,
    frame: Value,
    world: Value,
}

fn point(v: &Value) -> Value {
    json!({"x":v[0],"y":v[1],"z":v[2]})
}

fn inventory(menu: &Value) -> Value {
    let mut slots = vec![];
    let mut add = |slot: usize, item: &Value| {
        if let Some(name) = item["identifier"].as_str() {
            slots.push(json!({"slot":slot,"count":item["count"],"name":classify::short_name(name)}));
        }
    };
    for i in 0..36 {
        add(if i < 9 { i + 36 } else { i }, &menu["inventory"][i]);
    }
    for i in 0..4 {
        add(5 + i, &menu["armor"][i]);
    }
    add(45, &menu["offhand"]);
    json!({"size":46,"slots":slots})
}

fn chat(row: &Value) -> Value {
    let sender = row["source"].as_str().map(|name| name.trim_end_matches("\u{a7}r")).filter(|s| !s.is_empty());
    let text = row["message"].as_str().unwrap_or_default();
    let message = sender.map(|s| format!("<{s}> {text}")).unwrap_or_else(|| text.into());
    json!({"sender":sender,"message":message,"content":text,"json":{"text":message},
        "kind":if sender.is_some() {"player"}else{"system"},"overlay":false,"whisper":row["kind"]=="Whisper"})
}

impl Snapshot {
    pub fn update(&mut self, frame: Value, id: u64) -> Vec<(&'static str, Value)> {
        let mut events = vec![];
        let motion = &frame["player_motion"];
        let health = &frame["health"]["current"];
        let dimension = match frame["dimension"].as_i64() {
            Some(0) => "minecraft:overworld",
            Some(1) => "minecraft:the_nether",
            Some(2) => "minecraft:the_end",
            _ => "unknown",
        };
        let dead = health.as_f64().is_some_and(|value| value <= 0.);
        if self.state["dead"] == false && dead {
            events.push(("death", json!({})));
        }
        if self.state["dead"] == true && !dead {
            events.push(("respawn", json!({})));
        }
        self.state = json!({"position":point(&frame["feet"]),"velocity":point(&motion["velocity"]),
            "yRot":frame["rotation"]["yaw"],"xRot":frame["rotation"]["pitch"],
            "eyeHeight":frame["eye"][1].as_f64().zip(frame["feet"][1].as_f64()).map(|(a,b)|a-b),
            "entityId":frame["player_id"],"onGround":motion["on_ground"],"health":health,"food":frame["food"],
            "dimension":dimension,"gameMode":frame["game_mode"],"dead":dead,"heldSlot":frame["held_slot"]});
        if self.frame["inventory"] != frame["inventory"] {
            events.push(("setPlayerInventory", Value::Null));
        }
        if self.frame["health"] != frame["health"] {
            events.push(("setHealth", json!({"health":health,"food":frame["food"]})));
        }
        if let Some(messages) = frame["messages"].as_array() {
            let previous = self.frame["messages"].as_array().and_then(|a| a.last());
            let start = previous.and_then(|row| messages.iter().rposition(|v| v == row)).map_or(0, |idx| idx + 1);
            events.extend(messages[start..].iter().map(|row| ("chat", chat(row))));
        }
        let mut entities = vec![];
        for actor in frame["actors"].as_array().into_iter().flatten() {
            let kind = classify::short_name(actor["type"].as_str().unwrap_or("unknown"));
            entities.push(json!({"id":actor["runtime_id"],"kind":kind,"category":classify::entity_category(kind),
                "position":point(&actor["position"]),"username":if kind=="player"{actor["name"].as_str().map(|n|n.trim_end_matches("\u{a7}r"))}else{None},
                "customName":actor["custom_name"],"health":actor["health"],"velocity":point(&actor["velocity"]),
                "yRot":actor["yaw"],"xRot":actor["pitch"],
                "width":actor["width"].as_f64().unwrap_or(0.6),"height":actor["height"].as_f64().unwrap_or(1.8),
                "variant":actor["variant"],"properties":actor["properties"],"model":actor["model"]}));
        }
        self.world = json!({"world":format!("bedrock:{id}"),"tick":frame["frame_count"],"entities":entities});
        let seconds = frame["game_seconds"].as_f64().unwrap_or_default() as u64;
        if Some(seconds) != self.frame["game_seconds"].as_f64().map(|s| s as u64) {
            events.push(("setTime", json!({"gameTime":seconds*20})));
        }
        self.frame = frame;
        events
    }

    pub fn delta(&self, target: &Value) -> Result<(f64, f64, f64)> {
        let at = &self.state["position"];
        let diff = |key: &str| -> Result<f64> {
            Ok(target[key].as_f64().context("missing coordinate")? - at[key].as_f64().context("no position")?)
        };
        Ok((diff("x")?, if target["y"].is_null() { 0. } else { diff("y")? }, diff("z")?))
    }

    pub fn look_at(&self, target: &Value) -> Result<Value> {
        let (x, y, z) = self.delta(target)?;
        let y = y - self.state["eyeHeight"].as_f64().unwrap_or(1.62);
        Ok(json!({"cmd":"input","look":{"yaw":-x.atan2(z).to_degrees(),"pitch":-y.atan2(x.hypot(z)).to_degrees()}}))
    }

    pub fn query(&self, op: &str, args: &Value) -> Result<Value> {
        Ok(match op {
            "state" => self.state.clone(),
            "worldEntities" => self.world.clone(),
            "entity" => self.world["entities"]
                .as_array()
                .and_then(|list| list.iter().find(|e| e["id"] == args["id"]))
                .cloned()
                .unwrap_or_default(),
            "inventory" => inventory(&self.frame["inventory"]),
            "bedrockState" => json!({"particles":self.frame["particles"],"screens":self.frame["screens"],
                "form":self.frame["form"],"hud":self.frame["hud"],"chunks":self.frame["chunks"],"frame":self.frame["frame_count"]}),
            "pathState" => json!({"calculating":false,"hasGoal":self.walking,"partial":false,"path":[]}),
            _ => bail!("Bedrock does not support op '{op}'"),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn wait_for_the_loading_overlay_before_screenshots() {
        let mut frame = json!({"in_world":true,"feet":[0,64,0],"chunks":{"loaded_columns":1},
            "screens":["Gameplay","Hud","Loading"]});
        assert!(!ready(&frame));
        frame["screens"] = json!(["Gameplay", "Hud"]);
        assert!(ready(&frame));
        frame["chunks"]["loaded_columns"] = json!(0);
        assert!(!ready(&frame));
    }

    #[test]
    fn chat_is_dispatched_once_and_player_and_item_names_match_scripts() {
        let mut s = Snapshot::default();
        let frame = json!({"messages":[{"source":"Alex\u{a7}r","message":"come","kind":"Chat","sequence":2}],
            "inventory":{"inventory":[{"identifier":"minecraft:stone","count":3}]},
            "actors":[{"runtime_id":23,"type":"minecraft:player","name":"Alex","position":[1,2,3]}]});
        let events = s.update(frame.clone(), 7);
        let (_, chat) = events.iter().find(|(name, _)| *name == "chat").unwrap();
        assert_eq!(chat["sender"], "Alex");
        assert_eq!(s.world["entities"][0]["username"], chat["sender"]);
        assert_eq!(s.query("inventory", &Value::Null).unwrap()["slots"][0]["slot"], 36);
        assert!(s.update(frame, 7).iter().all(|(name, _)| *name != "chat"));
    }
}
