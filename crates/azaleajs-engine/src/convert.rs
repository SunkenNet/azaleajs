//! Turns azalea's events into JSON events for the scripts: azalea's `Event` names (`login`, `spawn`, `chat`,
//! `tick`, `addPlayer`, `death`, `disconnect`, ...) and, for the packets azalea has no event for, the clientbound
//! packet's name (`setHealth`, `addEntity`, `openScreen`, `containerSetSlot`, `blockUpdate`, ...).
//!
//! Runs on the engine thread, one [`Converter`] per bot. It only reads packets (and never the ECS), so it can't
//! contend with the systems; anything that needs the world is looked up later by the script through [`crate::ops`].

use std::sync::Arc;
use std::sync::atomic::Ordering;
use std::time::Instant;

use azalea::Client;
use azalea::Event;
use azalea::protocol::packets::game::ClientboundGamePacket;
use azalea::protocol::packets::game::c_boss_event::Operation;
use azalea::protocol::packets::game::c_commands::{BrigadierParser, BrigadierString, NodeType};
use azalea::protocol::packets::game::c_set_objective::Method;
use azalea_client::client_chat::ChatPacket;
use serde_json::{Value, json};

use crate::classify;
use crate::stats::Stats;
use crate::{BotId, BotMsg};

pub struct Converter {
    id: BotId,
    client: Client,
    stats: Arc<Stats>,
    started: Instant,
    /// When the bot started connecting (its join time runs from here to its first spawn).
    connect_started: Instant,
    spawned: bool,
    in_play_counted: bool,
    online: bool,
    ticks: u64,
    last_game_time: Option<(u64, Instant)>,
    /// When the last tick arrived, to spot the engine stalling (AZALEAJS_DEBUG_TICKS prints gaps over a second).
    last_tick_at: Option<Instant>,
    /// Dead since the last death event: azalea raises one when health reaches 0 and another for the server's
    /// PlayerCombatKill, which a vanilla death sends both of. One death is one event; health above 0 or a respawn ends it.
    dead: bool,
    /// Ticks not yet taken by the bot's runtime (see [`BotMsg::Tick`]).
    undelivered: Arc<std::sync::atomic::AtomicU32>,
    /// The bot's name, for the connection lines.
    name: String,
    /// In the game state (azalea's `Init`: past the configuration), `play` in the lines.
    in_game: bool,
}

fn text(formatted: &azalea::FormattedText) -> String {
    formatted.to_string()
}

fn component_json(formatted: &azalea::FormattedText) -> Value {
    serde_json::to_value(formatted).unwrap_or(Value::Null)
}

fn vec3(x: f64, y: f64, z: f64) -> Value {
    json!({ "x": x, "y": y, "z": z })
}

impl Converter {
    pub fn new(id: BotId, name: &str, client: Client, stats: Arc<Stats>, connect_started: Instant) -> Converter {
        Converter {
            name: name.to_owned(),
            in_game: false,
            id,
            client,
            stats,
            started: Instant::now(),
            connect_started,
            spawned: false,
            in_play_counted: false,
            online: false,
            ticks: 0,
            last_game_time: None,
            last_tick_at: None,
            dead: false,
            undelivered: Default::default(),
        }
    }

    fn event(&self, name: &'static str, data: Value) -> BotMsg {
        BotMsg::Event { id: self.id, name, data }
    }

    /// Called once when the bot's event stream ends.
    pub fn finish(&mut self) {
        if self.online {
            self.online = false;
            self.stats.online.fetch_sub(1, Ordering::Relaxed);
        }
    }

    pub fn convert(&mut self, event: &Event) -> Vec<BotMsg> {
        let mut out = Vec::new();
        match event {
            Event::Init => {
                self.in_game = true;
                self.stats.configuring.lock().remove(&self.client.entity.to_bits());
            }
            Event::Login => {
                if std::env::var_os("AZALEAJS_DEBUG_JOIN").is_some() {
                    eprintln!("[join] bot {} login after {} ms", self.id, self.started.elapsed().as_millis());
                }
                self.stats.logins.fetch_add(1, Ordering::Relaxed);
                // Login latency: connecting to the login success.
                self.stats.login_times.record(self.connect_started.elapsed().as_millis() as u64);
                out.push(self.event("login", Value::Null));
            }
            Event::Spawn => {
                if std::env::var_os("AZALEAJS_DEBUG_JOIN").is_some() && !self.spawned {
                    eprintln!("[join] bot {} spawn after {} ms", self.id, self.started.elapsed().as_millis());
                }
                if !self.in_play_counted {
                    self.in_play_counted = true;
                    self.stats.record_join(self.connect_started.elapsed().as_millis() as u64);
                    self.stats.record_in_play(&self.name);
                    self.stats.sessions.fetch_add(1, Ordering::Relaxed);
                }
                if !self.online {
                    self.online = true;
                    self.stats.online.fetch_add(1, Ordering::Relaxed);
                }
                self.spawned = true;
                out.push(self.event("spawn", Value::Null));
            }
            Event::Chat(packet) => {
                out.extend(self.convert_chat(packet));
            }
            Event::Tick => {
                let now = Instant::now();
                if let Some(last) = self.last_tick_at {
                    let gap = now.duration_since(last);
                    if gap.as_millis() > 1000 && std::env::var_os("AZALEAJS_DEBUG_TICKS").is_some() {
                        eprintln!(
                            "[engine] bot {} waited {} ms between ticks (t={:.1}s)",
                            self.id,
                            gap.as_millis(),
                            self.started.elapsed().as_secs_f64()
                        );
                    }
                }
                self.last_tick_at = Some(now);
                self.ticks += 1;
                self.stats.ticks.fetch_add(1, Ordering::Relaxed);
                if self.undelivered.fetch_add(1, Ordering::AcqRel) == 0 {
                    out.push(BotMsg::Tick { id: self.id, ticks: self.undelivered.clone() });
                }
            }
            Event::Packet(packet) => {
                self.stats.packets.fetch_add(1, Ordering::Relaxed);
                self.convert_packet(packet, &mut out);
            }
            Event::AddPlayer(info) => {
                out.push(self.event("addPlayer", player_info_json(info)));
            }
            Event::RemovePlayer(info) => {
                out.push(self.event("removePlayer", player_info_json(info)));
            }
            Event::UpdatePlayer(info) => {
                out.push(self.event("updatePlayer", player_info_json(info)));
            }
            Event::Death(packet) => {
                if !self.dead {
                    self.dead = true;
                    self.stats.deaths.fetch_add(1, Ordering::Relaxed);
                    let message = packet.as_ref().map(|packet| text(&packet.message)).unwrap_or_default();
                    out.push(self.event("death", json!({ "message": message })));
                }
            }
            Event::KeepAlive(_) => {}
            Event::Disconnect(reason) => {
                let reason_text = reason.as_ref().map(text).unwrap_or_else(|| "disconnected".to_owned());
                let reason_json = reason.as_ref().map(component_json).unwrap_or(Value::Null);
                let kicked = reason.is_some();
                self.stats.disconnects.fetch_add(1, Ordering::Relaxed);
                let configuring = self.stats.configuring.lock().remove(&self.client.entity.to_bits());
                if kicked {
                    self.stats.kicks.fetch_add(1, Ordering::Relaxed);
                    let state = if self.in_game {
                        "play"
                    } else if configuring {
                        "config"
                    } else {
                        "login"
                    };
                    self.stats.record_disconnected(&self.name, state, &reason_text);
                }
                out.push(
                    self.event("disconnect", json!({ "reason": reason_text, "json": reason_json, "kicked": kicked })),
                );
                // A bot that quit on its own did not get lost.
                let quit = self.stats.quitting.lock().remove(&self.client.entity.to_bits());
                if !quit {
                    self.stats.lost.fetch_add(1, Ordering::Relaxed);
                }
                let ended = if kicked { format!("kicked: {reason_text}") } else { reason_text };
                out.push(BotMsg::Ended { id: self.id, reason: ended });
            }
            Event::ConnectionFailed(error) => {
                let azalea::protocol::connect::ConnectionError::Io(io) = &**error;
                self.stats.record_failed_connect(&self.name, &crate::stats::errno_name(io));
                self.stats.errors.fetch_add(1, Ordering::Relaxed);
                let message = format!("connection failed: {error}");
                out.push(self.event("error", json!({ "message": message })));
                out.push(BotMsg::Ended { id: self.id, reason: message });
            }
            Event::ReceiveChunk(position) => {
                self.stats.chunks.fetch_add(1, Ordering::Relaxed);
                out.push(self.event("receiveChunk", json!({ "x": position.x, "z": position.z })));
            }
            _ => {}
        }
        out
    }

    fn convert_chat(&self, packet: &ChatPacket) -> Vec<BotMsg> {
        let mut out = Vec::new();
        let message = packet.message();
        let plain = text(&message);
        // azalea's ChatPacket: player, system (overlay: the action bar) or disguised.
        let (kind, overlay) = match packet {
            ChatPacket::Player(_) => ("player", false),
            ChatPacket::System(system) => ("system", system.overlay),
            ChatPacket::Disguised(_) => ("disguised", false),
        };
        let (sender, content) = packet.split_sender_and_content();
        out.push(self.event(
            "chat",
            json!({
                "message": plain,
                "json": component_json(&message),
                "kind": kind,
                "overlay": overlay,
                "sender": sender,
                "content": content,
                "whisper": packet.is_whisper(),
            }),
        ));
        out
    }

    fn convert_packet(&mut self, packet: &ClientboundGamePacket, out: &mut Vec<BotMsg>) {
        match packet {
            ClientboundGamePacket::SetHealth(p) => {
                if p.health > 0.0 {
                    self.dead = false;
                }
                out.push(
                    self.event("setHealth", json!({ "health": p.health, "food": p.food, "saturation": p.saturation })),
                );
            }
            ClientboundGamePacket::AddEntity(p) => {
                self.stats.entities_added.fetch_add(1, Ordering::Relaxed);
                let name = p.entity_type.to_string();
                out.push(self.event(
                    "addEntity",
                    json!({
                        "id": p.id.0,
                        "uuid": p.uuid.to_string(),
                        "kind": classify::short_name(&name),
                        "category": classify::entity_category(&name),
                        "position": vec3(p.position.x, p.position.y, p.position.z),
                        // The type's own number: a fishing bobber's or arrow's owner id, an item frame's facing.
                        "data": p.data,
                    }),
                ));
            }
            ClientboundGamePacket::RemoveEntities(p) => {
                let ids: Vec<i32> = p.entity_ids.iter().map(|id| id.0).collect();
                out.push(self.event("removeEntities", json!({ "ids": ids })));
            }
            ClientboundGamePacket::HurtAnimation(p) => {
                out.push(self.event("hurtAnimation", json!({ "id": p.id.0, "sourceId": Value::Null })));
            }
            ClientboundGamePacket::DamageEvent(p) => {
                let source = p.source_cause_id.0.map(|id| id.0);
                let position = p.source_position.map(|v| vec3(v.x, v.y, v.z));
                out.push(self.event(
                    "damageEvent",
                    json!({ "id": p.entity_id.0, "sourceId": source, "sourcePosition": position, "typeId": p.source_type_id }),
                ));
            }
            ClientboundGamePacket::Animate(p) => {
                let action = format!("{:?}", p.action);
                if action.contains("Swing") {
                    out.push(self.event("animate", json!({ "id": p.id.0, "action": action })));
                }
            }
            ClientboundGamePacket::Sound(p) => {
                let name = sound_name(&p.sound);
                out.push(self.event(
                    "sound",
                    json!({
                        "name": name,
                        "position": vec3(p.x as f64 / 8.0, p.y as f64 / 8.0, p.z as f64 / 8.0),
                        "volume": p.volume,
                        "pitch": p.pitch,
                    }),
                ));
            }
            ClientboundGamePacket::SoundEntity(p) => {
                let name = sound_name(&p.sound);
                out.push(self.event(
                    "sound",
                    json!({ "name": name, "entityId": p.id.0, "position": Value::Null, "volume": p.volume, "pitch": p.pitch }),
                ));
            }
            ClientboundGamePacket::BlockUpdate(p) => {
                out.push(self.event(
                    "blockUpdate",
                    json!({ "position": vec3(p.pos.x as f64, p.pos.y as f64, p.pos.z as f64), "stateId": p.block_state.id() }),
                ));
            }
            ClientboundGamePacket::SectionBlocksUpdate(p) => {
                for state in &p.states {
                    let x = p.section_pos.x * 16 + state.pos.x as i32;
                    let y = p.section_pos.y * 16 + state.pos.y as i32;
                    let z = p.section_pos.z * 16 + state.pos.z as i32;
                    out.push(self.event(
                        "blockUpdate",
                        json!({ "position": vec3(x as f64, y as f64, z as f64), "stateId": state.state.id() }),
                    ));
                }
            }
            ClientboundGamePacket::OpenScreen(p) => {
                out.push(self.event(
                    "openScreen",
                    json!({
                        "id": p.container_id,
                        "type": classify::short_name(&p.menu_type.to_string()),
                        "title": text(&p.title),
                        "titleJson": component_json(&p.title),
                    }),
                ));
            }
            ClientboundGamePacket::ContainerClose(p) => {
                out.push(self.event("containerClose", json!({ "id": p.container_id })));
            }
            ClientboundGamePacket::ContainerSetContent(p) => {
                out.push(self.event("containerSetContent", json!({ "id": p.container_id, "count": p.items.len() })));
            }
            ClientboundGamePacket::ContainerSetSlot(p) => {
                out.push(self.event("containerSetSlot", json!({ "id": p.container_id, "slot": p.slot })));
            }
            ClientboundGamePacket::SetCursorItem(_) => {
                out.push(self.event("setCursorItem", Value::Null));
            }
            ClientboundGamePacket::SetPlayerInventory(p) => {
                out.push(self.event("setPlayerInventory", json!({ "slot": p.slot })));
            }
            ClientboundGamePacket::BlockChangedAck(p) => {
                out.push(self.event("blockChangedAck", json!({ "seq": p.seq })));
            }
            ClientboundGamePacket::SetTime(p) => {
                let now = Instant::now();
                if let Some((last_time, last_instant)) = self.last_game_time
                    && p.game_time > last_time
                {
                    let wall = now.duration_since(last_instant);
                    if wall.as_secs() < 10 {
                        self.stats.game_ticks.fetch_add(p.game_time - last_time, Ordering::Relaxed);
                        self.stats.game_wall_ns.fetch_add(wall.as_nanos() as u64, Ordering::Relaxed);
                    }
                }
                self.last_game_time = Some((p.game_time, now));
                if self.stats.sprinting.load(Ordering::Relaxed) {
                    let _ = self.stats.game_time_first.compare_exchange(
                        0,
                        p.game_time,
                        Ordering::Relaxed,
                        Ordering::Relaxed,
                    );
                    self.stats.game_time_last.fetch_max(p.game_time, Ordering::Relaxed);
                }
                // 26.3 sends the world clocks only when they change (a join, `time set`, every few seconds); most
                // SetTime packets have none, and dayTime is then null (the client carries on at the clock's rate).
                let mut day_time = Value::Null;
                let mut day_rate = Value::Null;
                for (clock, state) in &p.clock_updates {
                    let clock_name = format!("{clock:?}").to_lowercase();
                    if clock_name.contains("overworld") || day_time.is_null() {
                        day_time = json!(state.total_ticks);
                        day_rate = json!(state.rate);
                    }
                }
                out.push(
                    self.event("setTime", json!({ "gameTime": p.game_time, "dayTime": day_time, "dayRate": day_rate })),
                );
            }
            ClientboundGamePacket::PongResponse(p) => {
                let now = crate::measure::ping_time(&self.stats);
                if now >= p.time {
                    let micros = (now - p.time) / 1000;
                    if micros < 60_000_000 {
                        self.stats.rtt.record_micros(micros);
                    }
                }
            }
            ClientboundGamePacket::SetTitleText(p) => {
                out.push(self.event("setTitleText", json!({ "text": text(&p.text), "json": component_json(&p.text) })));
            }
            ClientboundGamePacket::SetSubtitleText(p) => {
                out.push(
                    self.event("setSubtitleText", json!({ "text": text(&p.text), "json": component_json(&p.text) })),
                );
            }
            ClientboundGamePacket::SetActionBarText(p) => {
                out.push(
                    self.event("setActionBarText", json!({ "text": text(&p.text), "json": component_json(&p.text) })),
                );
            }
            ClientboundGamePacket::ClearTitles(_) => {
                out.push(self.event("clearTitles", Value::Null));
            }
            ClientboundGamePacket::BossEvent(p) => {
                let id = p.id.to_string();
                let data = match &p.operation {
                    Operation::Add(add) => {
                        json!({ "op": "add", "id": id, "title": text(&add.name), "progress": add.progress, "color": format!("{:?}", add.style.color).to_lowercase() })
                    }
                    Operation::Remove => json!({ "op": "remove", "id": id }),
                    Operation::UpdateProgress(progress) => json!({ "op": "progress", "id": id, "progress": progress }),
                    Operation::UpdateName(name) => json!({ "op": "name", "id": id, "title": text(name) }),
                    Operation::UpdateStyle(style) => {
                        json!({ "op": "style", "id": id, "color": format!("{:?}", style.color).to_lowercase() })
                    }
                    Operation::UpdateProperties(_) => json!({ "op": "properties", "id": id }),
                };
                out.push(self.event("bossEvent", data));
            }
            ClientboundGamePacket::SetObjective(p) => {
                let data = match &p.method {
                    Method::Add { display_name, number_format, .. }
                    | Method::Change { display_name, number_format, .. } => {
                        json!({ "op": "set", "name": p.objective_name, "title": text(display_name), "titleComponent": component_json(display_name), "numberFormat": number_format_json(number_format.as_ref()) })
                    }
                    Method::Remove => json!({ "op": "remove", "name": p.objective_name }),
                };
                out.push(self.event("setObjective", data));
            }
            ClientboundGamePacket::SetDisplayObjective(p) => {
                out.push(self.event(
                    "setDisplayObjective",
                    json!({ "slot": format!("{:?}", p.slot).to_lowercase(), "name": p.objective_name }),
                ));
            }
            ClientboundGamePacket::SetScore(p) => {
                let display = p.display.as_ref().map(text);
                out.push(self.event(
                    "setScore",
                    json!({ "owner": p.owner, "objective": p.objective_name, "value": p.score as i32, "display": display, "displayComponent": p.display.as_ref().map(component_json), "numberFormat": number_format_json(p.number_format.as_ref()) }),
                ));
            }
            ClientboundGamePacket::ResetScore(p) => {
                out.push(self.event("resetScore", json!({ "owner": p.owner, "objective": p.objective_name })));
            }
            ClientboundGamePacket::SetPlayerTeam(p) => {
                use azalea::protocol::packets::game::c_set_player_team::Method as TeamMethod;
                let params_json = |params: &azalea::protocol::packets::game::c_set_player_team::Parameters| {
                    json!({
                        "displayName": text(&params.display_name),
                        "prefix": text(&params.player_prefix),
                        "suffix": text(&params.player_suffix),
                        "color": params.color.map(|color| format!("{color:?}").to_lowercase()),
                    })
                };
                let data = match &p.method {
                    TeamMethod::Add((params, players)) => {
                        json!({ "op": "add", "team": p.name, "params": params_json(params), "players": players })
                    }
                    TeamMethod::Remove => json!({ "op": "remove", "team": p.name }),
                    TeamMethod::Change(params) => {
                        json!({ "op": "change", "team": p.name, "params": params_json(params) })
                    }
                    TeamMethod::Join(players) => json!({ "op": "join", "team": p.name, "players": players }),
                    TeamMethod::Leave(players) => json!({ "op": "leave", "team": p.name, "players": players }),
                };
                out.push(self.event("setPlayerTeam", data));
            }
            // A proxy can start a new play session without individually removing the old roster.
            ClientboundGamePacket::Login(_) => out.push(self.event("playerListReset", Value::Null)),
            // Azalea's PlayerInfo retains profiles for rendering skins, but drops the
            // independent listed and order fields. Keep both for the visible HUD.
            ClientboundGamePacket::PlayerInfoUpdate(p) => {
                if p.actions.add_player || p.actions.update_list_order {
                    let orders: Vec<_> = p.entries.iter().map(|e| (e.profile.uuid.to_string(), e.list_order)).collect();
                    out.push(self.event("playerListOrder", json!(orders)));
                }
                if p.actions.add_player || p.actions.update_listed {
                    let rows: Vec<_> = p
                        .entries
                        .iter()
                        .map(|e| (e.profile.uuid.to_string(), p.actions.update_listed && e.listed))
                        .collect();
                    out.push(self.event("playerListing", json!(rows)));
                }
            }
            ClientboundGamePacket::PlayerInfoRemove(p) => {
                let rows: Vec<_> = p.profile_ids.iter().map(|id| (id.to_string(), false, true)).collect();
                out.push(self.event("playerListing", json!(rows)));
            }
            ClientboundGamePacket::TabList(p) => {
                out.push(self.event(
                    "tabList",
                    json!({ "header": text(&p.header), "footer": text(&p.footer),
                    "headerComponent":component_json(&p.header), "footerComponent":component_json(&p.footer) }),
                ));
            }
            ClientboundGamePacket::ShowDialog(p) => {
                out.push(self.event("showDialog", dialog_json(&p.dialog)));
            }
            ClientboundGamePacket::ClearDialog(_) => {
                out.push(self.event("clearDialog", Value::Null));
            }
            ClientboundGamePacket::Commands(p) => {
                out.push(self.event("commands", commands_json(p)));
            }
            ClientboundGamePacket::CommandSuggestions(p) => {
                let list: Vec<String> = p.suggestions.list().iter().map(|suggestion| suggestion.text()).collect();
                out.push(self.event("commandSuggestions", json!({ "id": p.id, "matches": list })));
            }
            ClientboundGamePacket::GameEvent(p) => {
                out.push(self.event("gameEvent", json!({ "event": format!("{:?}", p.event), "param": p.param })));
            }
            ClientboundGamePacket::SetExperience(p) => {
                out.push(self.event(
                    "setExperience",
                    json!({ "progress": p.experience_progress, "level": p.experience_level, "points": p.total_experience }),
                ));
            }
            ClientboundGamePacket::TakeItemEntity(p) => {
                out.push(self.event(
                    "takeItemEntity",
                    json!({ "collectorId": p.player_id.0, "collectedId": p.item_id, "amount": p.amount }),
                ));
            }
            ClientboundGamePacket::SetHeldSlot(p) => {
                out.push(self.event("setHeldSlot", json!({ "slot": p.slot })));
            }
            ClientboundGamePacket::Respawn(_) => {
                self.dead = false;
                out.push(self.event("respawn", Value::Null));
            }
            ClientboundGamePacket::ResourcePackPush(_) => {
                out.push(self.event("resourcePackPush", Value::Null));
            }
            ClientboundGamePacket::UpdateAdvancements(p) => {
                out.push(self.event("updateAdvancements", advancements_json(p)));
            }
            ClientboundGamePacket::AwardStats(p) => {
                out.push(self.event("awardStats", stats_json(p)));
            }
            // The server waits for a sign's text after the bot put it down.
            ClientboundGamePacket::OpenSignEditor(p) => {
                out.push(self.event(
                    "openSignEditor",
                    json!({ "position": { "x": p.pos.x, "y": p.pos.y, "z": p.pos.z }, "front": p.is_front_text }),
                ));
            }
            ClientboundGamePacket::MerchantOffers(p) => {
                out.push(self.event("merchantOffers", merchant_offers_json(p)));
            }
            // A menu's numbers: a furnace's fuel and progress, a brewing stand's, an enchanting table's offers (the
            // value is vanilla's short).
            ClientboundGamePacket::ContainerSetData(p) => {
                out.push(self.event(
                    "containerSetData",
                    json!({ "id": p.container_id, "property": p.id, "value": p.value as i16 }),
                ));
            }
            _ => {}
        }
    }
}

/// An id without the `minecraft:` namespace (`story/mine_stone`, `stone`).
fn id_name(id: &impl ToString) -> String {
    classify::short_name(&id.to_string()).to_owned()
}

/// `updateAdvancements`: `{ reset, added: [{ id, parent, title, description, icon, frame, hidden, requirements }],
/// removed: [id], progress: { id: { criterion: millis-since-epoch or null } } }`. The first after joining is the
/// whole tree (`reset`); later ones carry the advancements whose criteria changed.
fn advancements_json(packet: &azalea::protocol::packets::game::ClientboundUpdateAdvancements) -> Value {
    let added: Vec<Value> = packet
        .added
        .iter()
        .map(|positioned| {
            let holder = &positioned.advancement;
            let display = holder.value.display.as_deref();
            json!({
                "id": id_name(&holder.id),
                "parent": holder.value.parent_id.as_ref().map(id_name),
                "title": display.map(|display| text(&display.title)),
                "description": display.map(|display| text(&display.description)),
                "icon": display.map(|display| id_name(&display.icon.kind)),
                "frame": display.map(|display| format!("{:?}", display.frame).to_lowercase()),
                "hidden": display.is_some_and(|display| display.hidden),
                "requirements": holder.value.requirements,
            })
        })
        .collect();
    let removed: Vec<String> = packet.removed.iter().map(id_name).collect();
    let mut progress = serde_json::Map::new();
    for (id, criteria) in &packet.progress {
        let criteria: serde_json::Map<String, Value> =
            criteria.iter().map(|(name, criterion)| (name.clone(), json!(criterion.date))).collect();
        progress.insert(id_name(id), Value::Object(criteria));
    }
    json!({ "reset": packet.should_reset, "added": added, "removed": removed, "progress": progress })
}

/// `awardStats`: `{ stats: [{ type, key, value }] }`, `type` as vanilla's stat types name it (`mined`, `crafted`, `used`,
/// `broken`, `picked_up`, `dropped`, `killed`, `killed_by`, `custom`) and `key` the block, item, entity or custom stat.
fn stats_json(packet: &azalea::protocol::packets::game::ClientboundAwardStats) -> Value {
    use azalea::protocol::packets::game::c_award_stats::Stat;
    let mut stats: Vec<Value> = packet
        .stats
        .iter()
        .map(|(stat, value)| {
            let (kind, key) = match stat {
                Stat::Mined(block) => ("mined", id_name(block)),
                Stat::Crafted(item) => ("crafted", id_name(item)),
                Stat::Used(item) => ("used", id_name(item)),
                Stat::Broken(item) => ("broken", id_name(item)),
                Stat::PickedUp(item) => ("picked_up", id_name(item)),
                Stat::Dropped(item) => ("dropped", id_name(item)),
                Stat::Killed(entity) => ("killed", id_name(entity)),
                Stat::KilledBy(entity) => ("killed_by", id_name(entity)),
                Stat::Custom(custom) => ("custom", id_name(custom)),
            };
            json!({ "type": kind, "key": key, "value": value })
        })
        .collect();
    stats.sort_by(|a, b| (a["type"].as_str(), a["key"].as_str()).cmp(&(b["type"].as_str(), b["key"].as_str())));
    json!({ "stats": stats })
}

/// `merchantOffers`: a villager's or wandering trader's trades for the open menu `id`.
fn merchant_offers_json(packet: &azalea::protocol::packets::game::ClientboundMerchantOffers) -> Value {
    let cost = |cost: &azalea::protocol::packets::game::c_merchant_offers::ItemCost| json!({ "item": id_name(&cost.item), "count": cost.count });
    let offers: Vec<Value> = packet
        .offers
        .iter()
        .map(|offer| {
            let result =
                offer.result.as_present().map(|data| json!({ "item": id_name(&data.kind), "count": data.count }));
            json!({
                "costA": cost(&offer.base_cost_a),
                "costB": offer.cost_b.as_ref().map(cost),
                "result": result,
                "outOfStock": offer.out_of_stock,
                "uses": offer.uses,
                "maxUses": offer.max_uses,
                "xp": offer.xp,
                "specialPriceDiff": offer.special_price_diff,
                "priceMultiplier": offer.price_multiplier,
                "demand": offer.demand,
            })
        })
        .collect();
    json!({
        "id": packet.container_id,
        "offers": offers,
        "level": packet.villager_level,
        "xp": packet.villager_xp,
        "showProgress": packet.show_progress,
        "canRestock": packet.can_restock,
    })
}

fn number_format_json(format: Option<&azalea::protocol::common::number_formatting::NumberFormat>) -> Value {
    use azalea::protocol::common::number_formatting::NumberFormat;
    match format {
        None => Value::Null,
        Some(NumberFormat::Blank) => json!({ "type": "blank" }),
        Some(NumberFormat::Styled { .. }) => json!({ "type": "styled" }),
        Some(NumberFormat::Fixed { value }) => json!({ "type": "fixed", "text": text(value) }),
    }
}

fn sound_name<R, D>(holder: &azalea::registry::Holder<R, D>) -> String
where
    R: azalea::registry::Registry + std::fmt::Debug + ToString,
    D: azalea::buf::AzBuf + std::fmt::Debug,
{
    match holder {
        azalea::registry::Holder::Reference(reference) => classify::short_name(&reference.to_string()).to_owned(),
        azalea::registry::Holder::Direct(direct) => format!("{direct:?}"),
    }
}

fn player_info_json(info: &azalea_client::player::PlayerInfo) -> Value {
    json!({
        "uuid": info.uuid.to_string(),
        "username": info.profile.name,
        "gamemode": format!("{:?}", info.gamemode).to_lowercase(),
        "ping": info.latency,
        "displayName": info.display_name.as_ref().map(|name| text(name)),
    })
}

fn parser_json(parser: &BrigadierParser) -> Value {
    match parser {
        BrigadierParser::Bool => json!({ "parser": "brigadier:bool" }),
        BrigadierParser::Integer(number) => {
            json!({ "parser": "brigadier:integer", "min": number.min, "max": number.max })
        }
        BrigadierParser::Long(number) => json!({ "parser": "brigadier:long", "min": number.min, "max": number.max }),
        BrigadierParser::Float(number) => json!({ "parser": "brigadier:float", "min": number.min, "max": number.max }),
        BrigadierParser::Double(number) => {
            json!({ "parser": "brigadier:double", "min": number.min, "max": number.max })
        }
        BrigadierParser::String(kind) => {
            let kind = match kind {
                BrigadierString::SingleWord => "single_word",
                BrigadierString::QuotablePhrase => "quotable_phrase",
                BrigadierString::GreedyPhrase => "greedy_phrase",
            };
            json!({ "parser": "brigadier:string", "stringKind": kind })
        }
        BrigadierParser::Entity(_) => json!({ "parser": "minecraft:entity" }),
        BrigadierParser::GameProfile => json!({ "parser": "minecraft:game_profile" }),
        other => {
            let debug = format!("{other:?}");
            let name: String = debug.chars().take_while(|character| character.is_alphanumeric()).collect();
            json!({ "parser": format!("minecraft:{}", to_snake(&name)) })
        }
    }
}

fn to_snake(name: &str) -> String {
    let mut out = String::new();
    for (index, character) in name.chars().enumerate() {
        if character.is_uppercase() && index > 0 {
            out.push('_');
        }
        out.push(character.to_ascii_lowercase());
    }
    out
}

/// The declared command tree (the `commands` packet) as JSON, in azalea's shape: `entries` (its BrigadierNodeStubs,
/// each `{ nodeType: "root" | "literal" | "argument", isExecutable, children, redirectNode, name, parser, ... }`) and
/// `rootIndex`. Used by the fuzzer.
fn commands_json(packet: &azalea::protocol::packets::game::c_commands::ClientboundCommands) -> Value {
    let mut entries = Vec::with_capacity(packet.entries.len());
    for node in &packet.entries {
        let mut entry = match &node.node_type {
            NodeType::Root => json!({ "nodeType": "root" }),
            NodeType::Literal { name } => json!({ "nodeType": "literal", "name": name }),
            NodeType::Argument { name, parser, suggestions_type } => {
                let mut entry = parser_json(parser);
                entry["nodeType"] = json!("argument");
                entry["name"] = json!(name);
                entry["suggestionsType"] = json!(suggestions_type.as_ref().map(|id| id.to_string()));
                entry
            }
        };
        entry["isExecutable"] = json!(node.is_executable);
        entry["children"] = json!(node.children);
        entry["redirectNode"] = json!(node.redirect_node);
        entries.push(entry);
    }
    json!({ "entries": entries, "rootIndex": packet.root_index })
}

fn dialog_json<R: std::fmt::Debug + azalea::registry::Registry>(
    holder: &azalea::registry::Holder<R, simdnbt::owned::Nbt>,
) -> Value {
    match holder {
        azalea::registry::Holder::Reference(reference) => json!({ "registry": format!("{reference:?}") }),
        azalea::registry::Holder::Direct(nbt) => json!({ "data": nbt_json(nbt) }),
    }
}

/// Converts an NBT tree to plain JSON (numbers lose their NBT width).
pub fn nbt_json(nbt: &simdnbt::owned::Nbt) -> Value {
    match nbt {
        simdnbt::owned::Nbt::Some(base) => compound_json(&base.clone().as_compound()),
        simdnbt::owned::Nbt::None => Value::Null,
    }
}

fn compound_json(compound: &simdnbt::owned::NbtCompound) -> Value {
    let mut map = serde_json::Map::new();
    for (key, value) in compound.iter() {
        map.insert(key.to_string(), tag_json(value));
    }
    Value::Object(map)
}

fn tag_json(tag: &simdnbt::owned::NbtTag) -> Value {
    use simdnbt::owned::NbtTag;
    match tag {
        NbtTag::Byte(value) => json!(value),
        NbtTag::Short(value) => json!(value),
        NbtTag::Int(value) => json!(value),
        NbtTag::Long(value) => json!(value),
        NbtTag::Float(value) => json!(value),
        NbtTag::Double(value) => json!(value),
        NbtTag::ByteArray(value) => json!(value),
        NbtTag::String(value) => json!(value.to_string()),
        NbtTag::List(list) => list_json(list),
        NbtTag::Compound(compound) => compound_json(compound),
        NbtTag::IntArray(value) => json!(value),
        NbtTag::LongArray(value) => json!(value),
    }
}

fn list_json(list: &simdnbt::owned::NbtList) -> Value {
    let tags = list.as_nbt_tags();
    Value::Array(tags.iter().map(tag_json).collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn converter() -> Converter {
        let mut world = azalea::ecs::world::World::new();
        let entity = world.spawn_empty().id();
        let client = Client::new(entity, Arc::new(parking_lot::RwLock::new(world)));
        Converter::new(1, "bot", client, Arc::new(Stats::new()), Instant::now())
    }

    fn ticks(messages: &[BotMsg]) -> Vec<Arc<std::sync::atomic::AtomicU32>> {
        messages
            .iter()
            .filter_map(|message| match message {
                BotMsg::Tick { ticks, .. } => Some(ticks.clone()),
                _ => None,
            })
            .collect()
    }

    // A runtime that keeps up gets one Tick per game tick; one that fell behind finds a single Tick per bot whose
    // count is every tick since it last took one.
    #[test]
    fn ticks_not_yet_taken_fold_into_the_queued_one() {
        let mut converter = converter();
        let first = ticks(&converter.convert(&Event::Tick));
        assert_eq!(first.len(), 1);
        assert_eq!(first[0].swap(0, Ordering::AcqRel), 1);
        let second = ticks(&converter.convert(&Event::Tick));
        assert_eq!(second.len(), 1, "taken, so the next tick is a message again");
        assert!(ticks(&converter.convert(&Event::Tick)).is_empty());
        assert!(ticks(&converter.convert(&Event::Tick)).is_empty());
        assert_eq!(second[0].swap(0, Ordering::AcqRel), 3);
        assert_eq!(converter.stats.ticks.load(Ordering::Relaxed), 4, "every tick is still counted");
    }
}
