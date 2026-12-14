//! What a script can ask of a bot or tell it to do.
//!
//! Each op takes JSON arguments and returns JSON, or a [`Pending`] check the caller runs every tick until it
//! settles (digging, walking a path). Angles are vanilla degrees (yaw 0 = south, growing clockwise; pitch down is
//! positive), as azalea's `LookDirection` has them. Op names are azalea's `Client` methods in camelCase.

use std::collections::HashMap;
use std::str::FromStr;
use std::sync::Arc;
use std::sync::atomic::Ordering;

use anyhow::{Context, Result, anyhow, bail};
use azalea::BlockPos;
use azalea::Client;
use azalea::Vec3;
use azalea::block::{BlockState, BlockStates, BlockTrait};
use azalea::core::direction::Direction;
use azalea::ecs::entity::Entity;
use azalea::entity::{
    Dead, EntityKindComponent, EntityUuid, LocalEntity, LookDirection, Physics, Position,
    dimensions::EntityDimensions,
    inventory::Inventory,
    metadata::{AirSupply, CustomName, Health, ItemItem},
};
use azalea::pathfinder::{ExecutingPath, Pathfinder, PathfinderClientExt, PathfinderOpts};
use azalea::physics::client_movement::{SprintDirection, WalkDirection};
use azalea::protocol::packets::game::s_attack::ServerboundAttack;
use azalea::protocol::packets::game::s_container_button_click::ServerboundContainerButtonClick;
use azalea::protocol::packets::game::s_edit_book::ServerboundEditBook;
use azalea::protocol::packets::game::s_interact::{InteractionHand, ServerboundInteract};
use azalea::protocol::packets::game::s_player_action::{Action as PlayerActionKind, ServerboundPlayerAction};
use azalea::protocol::packets::game::s_rename_item::ServerboundRenameItem;
use azalea::protocol::packets::game::s_select_trade::ServerboundSelectTrade;
use azalea::protocol::packets::game::s_sign_update::ServerboundSignUpdate;
use azalea::protocol::packets::game::s_use_item::ServerboundUseItem;
use azalea::protocol::packets::game::s_use_item_on::{BlockHit, ServerboundUseItemOn};
use azalea::registry::builtin::BlockKind;
use azalea::registry::item::ItemStack;
use azalea_client::client_inventory::{ContainerClickEvent, SetSelectedHotbarSlotEvent};
use azalea_client::interact::BlockStatePredictionHandler;
use azalea_client::local_player::{Experience, Hunger};
use azalea_client::player::GameProfileComponent;
use azalea_core::delta::LpVec3;
use azalea_core::entity_id::MinecraftEntityId;
use azalea_inventory::operations::{
    ClickOperation, CloneClick, PickupAllClick, PickupClick, QuickMoveClick, SwapClick, ThrowClick,
};
use azalea_world::WorldName;
use serde_json::{Value, json};

use crate::classify;
use crate::goals::JsonGoal;
use crate::stats::Stats;

/// How long a walk may go without getting closer before it gives up (300 ticks = 15 s).
const STALL_TICKS: u64 = 300;

/// A check run every tick until the op settles: `None` while waiting, `Some(result)` when done.
pub type Pending = Box<dyn FnMut(&Client) -> Option<Result<Value>> + Send>;

pub enum OpResult {
    Done(Value),
    Pending(Pending),
}

/// The per-bot state the ops keep (owned by whoever drives the bot; never shared).
pub struct BotCtl {
    pub client: Client,
    pub stats: Arc<Stats>,
    pub snapshots: Option<crate::snapshot::Snapshots>,
    pub tab_complete_id: u32,
}

impl BotCtl {
    pub fn new(client: Client, stats: Arc<Stats>) -> BotCtl {
        BotCtl { client, stats, snapshots: None, tab_complete_id: 1 }
    }
}

fn arg_f64(args: &Value, key: &str) -> Result<f64> {
    args.get(key).and_then(Value::as_f64).ok_or_else(|| anyhow!("missing number `{key}`"))
}

fn arg_i64(args: &Value, key: &str) -> Result<i64> {
    args.get(key).and_then(Value::as_i64).ok_or_else(|| anyhow!("missing integer `{key}`"))
}

fn arg_str<'a>(args: &'a Value, key: &str) -> Result<&'a str> {
    args.get(key).and_then(Value::as_str).ok_or_else(|| anyhow!("missing string `{key}`"))
}

fn arg_bool(args: &Value, key: &str) -> bool {
    args.get(key).and_then(Value::as_bool).unwrap_or(false)
}

fn block_pos(args: &Value) -> Result<BlockPos> {
    Ok(BlockPos::new(
        arg_f64(args, "x")?.floor() as i32,
        arg_f64(args, "y")?.floor() as i32,
        arg_f64(args, "z")?.floor() as i32,
    ))
}

fn vec3_json(position: Vec3) -> Value {
    json!({ "x": position.x, "y": position.y, "z": position.z })
}

fn text(formatted: &azalea::FormattedText) -> String {
    formatted.to_string()
}

/// An item stack as the scripts see it (azalea's `ItemStack`: kind, count and the components scripts read).
pub fn item_json(slot: usize, item: &ItemStack) -> Value {
    let Some(data) = item.as_present() else {
        return Value::Null;
    };
    let name = classify::short_name(&data.kind.to_string()).to_owned();
    let custom_name =
        item.get_component::<azalea::registry::item::components::CustomName>().map(|component| text(&component.name));
    let item_name =
        item.get_component::<azalea::registry::item::components::ItemName>().map(|component| text(&component.name));
    let lore: Vec<String> = item
        .get_component::<azalea::registry::item::components::Lore>()
        .map(|component| component.lines.iter().map(text).collect())
        .unwrap_or_default();
    let display_name = custom_name.clone().or(item_name).unwrap_or_else(|| display_from_id(&name));
    // Wear, for tools, weapons and armour (the rest have no durability).
    let max_damage = item.get_component::<azalea::registry::item::components::MaxDamage>().map(|max| max.amount);
    let damage = max_damage.map(|_| {
        item.get_component::<azalea::registry::item::components::Damage>().map(|damage| damage.amount).unwrap_or(0)
    });
    json!({
        "slot": slot,
        "name": name,
        "type": data.kind as u32,
        "count": data.count,
        "displayName": display_name,
        "customName": custom_name,
        "lore": lore,
        "food": classify::food_points(&name),
        "damage": damage,
        "maxDamage": max_damage,
    })
}

fn display_from_id(name: &str) -> String {
    let mut out = String::new();
    for (index, word) in name.split('_').enumerate() {
        if index > 0 {
            out.push(' ');
        }
        let mut characters = word.chars();
        if let Some(first) = characters.next() {
            out.extend(first.to_uppercase());
            out.push_str(characters.as_str());
        }
    }
    out
}

/// A block state as the scripts see it (azalea's `BlockState` and the block behaviour scripts read).
pub fn block_json(position: BlockPos, state: BlockState) -> Value {
    let block: &dyn BlockTrait = state.to_trait();
    let behavior = block.behavior();
    let mut properties = serde_json::Map::new();
    for (key, value) in block.property_map() {
        properties.insert(key.to_owned(), json!(value));
    }
    let empty = azalea::physics::collision::BlockWithShape::is_collision_shape_empty(&state);
    let full = azalea::physics::collision::BlockWithShape::is_collision_shape_full(&state);
    let name = block.id();
    let fluid = name == "water" || name == "lava" || name == "bubble_column";
    json!({
        "name": name,
        "stateId": state.id(),
        "position": { "x": position.x, "y": position.y, "z": position.z },
        "properties": properties,
        "boundingBox": if empty { "empty" } else { "block" },
        "fullCube": full,
        "hardness": behavior.destroy_time,
        "diggable": behavior.destroy_time >= 0.0 && !fluid && !state.is_air(),
        "needsTool": behavior.requires_correct_tool_for_drops,
        "liquid": fluid,
        "air": state.is_air(),
    })
}

fn world_lock(client: &Client) -> Result<Arc<parking_lot::RwLock<azalea_world::World>>> {
    client.world().map_err(|error| anyhow!("{error}"))
}

/// The bot's world from the snapshot when there is one (no ECS lock), else from the ECS.
fn world_of(ctl: &BotCtl) -> Result<Arc<parking_lot::RwLock<azalea_world::World>>> {
    if let Some(world) = ctl.snapshots.as_ref().and_then(|snapshots| snapshots.world(ctl.client.entity)) {
        return Ok(world);
    }
    world_lock(&ctl.client)
}

fn block_state_at(client: &Client, position: BlockPos) -> Result<Option<BlockState>> {
    let world = world_lock(client)?;
    let world = world.read();
    Ok(world.get_block_state(position))
}

fn block_kind_states(name: &str) -> Result<BlockStates> {
    let full = if name.contains(':') { name.to_owned() } else { format!("minecraft:{name}") };
    let kind = BlockKind::from_str(&full).map_err(|_| anyhow!("unknown block `{name}`"))?;
    Ok(BlockStates::from(kind))
}

fn hand_for(args: &Value) -> InteractionHand {
    if args.get("hand").and_then(Value::as_str) == Some("off") {
        InteractionHand::OffHand
    } else {
        InteractionHand::MainHand
    }
}

fn direction_from_name(name: &str) -> Direction {
    match name {
        "down" => Direction::Down,
        "up" => Direction::Up,
        "north" => Direction::North,
        "south" => Direction::South,
        "west" => Direction::West,
        _ => Direction::East,
    }
}

fn walk_direction(name: &str) -> Result<WalkDirection> {
    Ok(match name {
        "none" => WalkDirection::None,
        "forward" => WalkDirection::Forward,
        "backward" => WalkDirection::Backward,
        "left" => WalkDirection::Left,
        "right" => WalkDirection::Right,
        "forwardLeft" => WalkDirection::ForwardLeft,
        "forwardRight" => WalkDirection::ForwardRight,
        "backwardLeft" => WalkDirection::BackwardLeft,
        "backwardRight" => WalkDirection::BackwardRight,
        other => bail!("unknown walk direction `{other}`"),
    })
}

fn sprint_direction(name: &str) -> Result<SprintDirection> {
    Ok(match name {
        "forward" => SprintDirection::Forward,
        "forwardLeft" => SprintDirection::ForwardLeft,
        "forwardRight" => SprintDirection::ForwardRight,
        other => bail!("unknown sprint direction `{other}`"),
    })
}

/// The bot's own state, for `client.position()`, `client.health()` and friends. Read lock only: thousands of bots ask every tick,
/// and the schedule loop needs the write lock to keep their connections alive.
pub fn self_state(client: &Client) -> Result<Value> {
    let entity = client.entity;
    let ecs = client.ecs.read();
    let (Some(position), Some(look), Some(physics)) =
        (ecs.get::<Position>(entity), ecs.get::<LookDirection>(entity), ecs.get::<Physics>(entity))
    else {
        return Ok(Value::Null);
    };
    let health = ecs.get::<Health>(entity).map(|health| health.0);
    let hunger = ecs.get::<Hunger>(entity);
    let experience = ecs.get::<Experience>(entity);
    let air = ecs.get::<AirSupply>(entity).map(|air| air.0 / 15).unwrap_or(20);
    let dimensions = ecs.get::<EntityDimensions>(entity).cloned().unwrap_or(EntityDimensions::new(0.6, 1.8));
    let minecraft_id = ecs.get::<MinecraftEntityId>(entity).map(|id| id.0);
    let world_name = ecs.get::<WorldName>(entity).map(|name| name.0.to_string());
    let held_slot = ecs.get::<Inventory>(entity).map(|inventory| inventory.selected_hotbar_slot);
    let dead = ecs.get::<Dead>(entity).is_some();
    let game_mode = ecs.get::<azalea_core::game_type::GameMode>(entity).map(|mode| format!("{mode:?}").to_lowercase());
    let on_fire = ecs.get::<azalea::entity::metadata::OnFire>(entity).is_some_and(|fire| fire.0);
    let mut state = json!({
        "position": vec3_json(**position),
        "velocity": vec3_json(physics.velocity),
        "yRot": look.y_rot(),
        "xRot": look.x_rot(),
        "onGround": physics.on_ground(),
        "isInWater": physics.was_touching_water,
        "isInLava": physics.lava_fluid_height > 0.0,
        "horizontalCollision": physics.horizontal_collision,
        "health": health,
        "food": hunger.map(|hunger| hunger.food),
        "saturation": hunger.map(|hunger| hunger.saturation),
        "oxygen": air,
        "experience": experience.map(|xp| json!({ "level": xp.level, "points": xp.total, "progress": xp.progress })),
        "height": dimensions.height,
        "width": dimensions.width,
        "eyeHeight": dimensions.eye_height,
        "entityId": minecraft_id,
        "dimension": world_name,
        "heldSlot": held_slot,
        "dead": dead,
        "gameMode": game_mode,
        "onFire": on_fire,
        "fallDistance": physics.fall_distance,
    });
    crate::snapshot::add_effects(&mut state, ecs.get::<azalea::entity::ActiveEffects>(entity));
    Ok(state)
}

/// The world scan (`azaleajs_engine::classes::scan`) for this bot, into `out`; false when there is no table yet or
/// the bot is not in a world.
pub fn scan(ctl: &BotCtl, params: crate::classes::ScanParams, out: &mut Vec<i32>) -> bool {
    let Some(table) = crate::classes::get() else {
        return false;
    };
    let position = match ctl.snapshots.as_ref().and_then(|snapshots| snapshots.position(ctl.client.entity)) {
        Some(position) => position,
        None => match ctl.client.entity().position() {
            Ok(position) => position,
            Err(_) => return false,
        },
    };
    let Ok(world) = world_of(ctl) else {
        return false;
    };
    let world = world.read();
    let feet = BlockPos::new(position.x.floor() as i32, (position.y + 0.2).floor() as i32, position.z.floor() as i32);
    let eyes = Vec3::new(position.x, position.y + 1.62, position.z);
    crate::classes::scan(&world, &table, feet, eyes, params, out);
    true
}

/// How far `entities` looks when the script gives no limit: the server's entity tracking range is at most this.
const ENTITY_RANGE: f64 = 128.0;

/// The entities this bot can know of (other than itself) within `max_distance`, from the world's per-chunk entity
/// index around the bot, so a call costs the entities nearby rather than every entity of every bot.
pub fn entities(client: &Client, max_distance: Option<f64>) -> Result<Value> {
    let me = client.entity;
    let ecs = client.ecs.read();
    let (Some(my_world), Some(my_position), Some(holder)) = (
        ecs.get::<WorldName>(me).cloned(),
        ecs.get::<Position>(me).map(|position| **position),
        ecs.get::<azalea_client::local_player::WorldHolder>(me).map(|holder| holder.shared.clone()),
    ) else {
        return Ok(json!([]));
    };
    let range = max_distance.unwrap_or(ENTITY_RANGE).min(ENTITY_RANGE);
    let chunk_radius = (range / 16.0).ceil() as i32;
    let center_x = (my_position.x / 16.0).floor() as i32;
    let center_z = (my_position.z / 16.0).floor() as i32;
    let mut nearby: Vec<Entity> = Vec::new();
    {
        let world = holder.read();
        for dx in -chunk_radius..=chunk_radius {
            for dz in -chunk_radius..=chunk_radius {
                let chunk = azalea::core::position::ChunkPos::new(center_x + dx, center_z + dz);
                if let Some(set) = world.entities_by_chunk.get(&chunk) {
                    nearby.extend(set.iter().copied());
                }
            }
        }
    }
    let mut out = Vec::with_capacity(nearby.len());
    for entity in nearby {
        if entity == me {
            continue;
        }
        let (Some(minecraft_id), Some(position), Some(kind), Some(world_name)) = (
            ecs.get::<MinecraftEntityId>(entity),
            ecs.get::<Position>(entity),
            ecs.get::<EntityKindComponent>(entity),
            ecs.get::<WorldName>(entity),
        ) else {
            continue;
        };
        if *world_name != my_world {
            continue;
        }
        let distance = position.distance_to(my_position);
        if distance > range {
            continue;
        }
        let name = kind.0.to_string();
        let short = classify::short_name(&name).to_owned();
        let look = ecs.get::<LookDirection>(entity);
        let physics = ecs.get::<Physics>(entity);
        let dimensions = ecs.get::<EntityDimensions>(entity).cloned().unwrap_or(EntityDimensions::new(0.6, 1.8));
        let item_json_value = ecs.get::<ItemItem>(entity).map(|item| item_json(0, &item.0)).unwrap_or(Value::Null);
        out.push(json!({
            "id": minecraft_id.0,
            "uuid": ecs.get::<EntityUuid>(entity).map(|uuid| uuid.to_string()),
            "kind": short,
            "category": classify::entity_category(&name),
            "username": ecs.get::<GameProfileComponent>(entity).map(|profile| profile.name.clone()),
            "customName": ecs.get::<CustomName>(entity).and_then(|name| name.0.as_ref().map(|name| text(name))),
            "position": vec3_json(**position),
            "velocity": physics.map(|physics| vec3_json(physics.velocity)),
            "onGround": physics.map(|physics| physics.on_ground()),
            "yRot": look.map(|look| look.y_rot()).unwrap_or(0.0),
            "xRot": look.map(|look| look.x_rot()).unwrap_or(0.0),
            "height": dimensions.height,
            "width": dimensions.width,
            "health": ecs.get::<Health>(entity).map(|health| health.0),
            "item": item_json_value,
            "dead": ecs.get::<Dead>(entity).is_some(),
            "isBot": ecs.get::<LocalEntity>(entity).is_some(),
            "distance": distance,
        }));
    }
    Ok(Value::Array(out))
}

/// The bot's inventory: every slot of its player menu (window 0) that holds an item.
pub fn inventory(client: &Client) -> Result<Value> {
    let inventory = client.component::<Inventory>().map_err(|error| anyhow!("{error}"))?;
    let slots = inventory.inventory_menu.slots();
    let mut items = Vec::new();
    for (index, item) in slots.iter().enumerate() {
        if !item.is_empty() {
            items.push(item_json(index, item));
        }
    }
    let held_index = 36 + inventory.selected_hotbar_slot as usize;
    let held = slots.get(held_index).map(|item| item_json(held_index, item)).unwrap_or(Value::Null);
    Ok(json!({
        "slots": items,
        "size": slots.len(),
        "heldSlot": inventory.selected_hotbar_slot,
        "held": held,
        "cursor": item_json(usize::MAX, &inventory.carried),
        "inventoryStart": 9,
        "inventoryEnd": 45,
        "hotbarStart": 36,
    }))
}

/// The open container, or null.
pub fn window(client: &Client) -> Result<Value> {
    let inventory = client.component::<Inventory>().map_err(|error| anyhow!("{error}"))?;
    let Some(menu) = &inventory.container_menu else {
        return Ok(Value::Null);
    };
    let slots = menu.slots();
    let player_start = *menu.player_slots_range().start();
    let mut items = Vec::new();
    for (index, item) in slots.iter().enumerate() {
        if !item.is_empty() {
            items.push(item_json(index, item));
        }
    }
    let title = inventory.container_menu_title.as_ref().map(|title| text(title));
    let title_json =
        inventory.container_menu_title.as_ref().map(|title| serde_json::to_value(&**title).unwrap_or(Value::Null));
    Ok(json!({
        "id": inventory.id,
        "type": format!("{:?}", std::mem::discriminant(&**menu)),
        "title": title,
        "titleJson": title_json,
        "slots": items,
        "size": slots.len(),
        "inventoryStart": player_start,
        "cursor": item_json(usize::MAX, &inventory.carried),
    }))
}

fn click_operation(slot: i64, button: i64, mode: i64) -> Result<ClickOperation> {
    let slot_option = if slot < 0 { None } else { Some(slot as u16) };
    let operation: ClickOperation = match mode {
        0 => {
            if button == 1 {
                PickupClick::Right { slot: slot_option }.into()
            } else {
                PickupClick::Left { slot: slot_option }.into()
            }
        }
        1 => {
            let slot = u16::try_from(slot).map_err(|_| anyhow!("shift-click needs a slot"))?;
            if button == 1 { QuickMoveClick::Right { slot }.into() } else { QuickMoveClick::Left { slot }.into() }
        }
        2 => {
            let slot = u16::try_from(slot).map_err(|_| anyhow!("swap needs a slot"))?;
            SwapClick { source_slot: slot, target_slot: button.clamp(0, 40) as u8 }.into()
        }
        3 => CloneClick { slot: u16::try_from(slot).map_err(|_| anyhow!("clone needs a slot"))? }.into(),
        4 => {
            if slot < 0 {
                PickupClick::Left { slot: None }.into()
            } else if button == 1 {
                ThrowClick::All { slot: slot as u16 }.into()
            } else {
                ThrowClick::Single { slot: slot as u16 }.into()
            }
        }
        6 => PickupAllClick {
            slot: u16::try_from(slot).map_err(|_| anyhow!("double click needs a slot"))?,
            reversed: false,
        }
        .into(),
        other => bail!("click mode {other} is not supported"),
    };
    Ok(operation)
}

fn container_click(client: &Client, window_id: i32, operation: ClickOperation) {
    client.ecs.write().trigger(ContainerClickEvent { entity: client.entity, window_id, operation });
}

fn current_window_id(client: &Client) -> i32 {
    client.component::<Inventory>().map(|inventory| inventory.id).unwrap_or(0)
}

fn select_hotbar(client: &Client, slot: u8) {
    client.ecs.write().trigger(SetSelectedHotbarSlotEvent { entity: client.entity, slot });
}

fn send_player_action(client: &Client, action: PlayerActionKind, position: BlockPos, direction: Direction, seq: u32) {
    client.write_packet(ServerboundPlayerAction { action, pos: position, direction, seq });
}

fn next_sequence(client: &Client) -> u32 {
    let mut ecs = client.ecs.write();
    let Some(mut handler) = ecs.get_mut::<BlockStatePredictionHandler>(client.entity) else {
        return 0;
    };
    handler.start_predicting()
}

fn entity_for(client: &Client, minecraft_id: i64) -> Result<Entity> {
    client
        .entity_id_by_minecraft_id(MinecraftEntityId(minecraft_id as i32))
        .map_err(|error| anyhow!("{error}"))?
        .ok_or_else(|| anyhow!("no entity {minecraft_id}"))
}

/// Finds an item by name in the player inventory, returning its menu slot.
fn find_item_slot(client: &Client, name: &str) -> Result<Option<usize>> {
    let inventory = client.component::<Inventory>().map_err(|error| anyhow!("{error}"))?;
    let slots = inventory.inventory_menu.slots();
    let wanted = classify::short_name(name);
    // Prefer the hotbar so equipping does not move items around. Not the crafting result or grid (0-4): a swap from
    // there is not a move the server takes.
    for index in (36..45).chain(9..36).chain(45..slots.len()).chain(5..9) {
        if let Some(item) = slots.get(index)
            && let Some(data) = item.as_present()
            && classify::short_name(&data.kind.to_string()) == wanted
        {
            return Ok(Some(index));
        }
    }
    Ok(None)
}

/// Turns the bot to look at a point from its eyes.
pub fn look_at(client: &Client, target: Vec3) {
    let Ok(eye) = client.entity().eye_position() else {
        return;
    };
    let direction = azalea::bot::direction_looking_at(eye, target);
    let _ = client.set_direction(direction.y_rot(), direction.x_rot());
}

/// Runs one op. Unknown ops are errors.
pub fn call(ctl: &mut BotCtl, op: &str, args: &Value) -> Result<OpResult> {
    let client = ctl.client.clone();
    let done = |value: Value| Ok(OpResult::Done(value));
    match op {
        "state" => match ctl.snapshots.as_ref().and_then(|snapshots| snapshots.state(client.entity)) {
            Some(state) => done(state),
            None => done(self_state(&client)?),
        },
        "worldEntities" => match &ctl.snapshots {
            Some(snapshots) if snapshots.state(client.entity).is_some() => {
                done(snapshots.world_entities(client.entity))
            }
            _ => done(json!({ "tick": 0, "world": null, "entities": entities(&client, Some(ENTITY_RANGE))? })),
        },
        "entity" => {
            let id = args.get("id").and_then(Value::as_i64).context("entity needs an id")? as i32;
            match &ctl.snapshots {
                Some(snapshots) if snapshots.state(client.entity).is_some() => {
                    done(snapshots.entity(client.entity, id, ENTITY_RANGE))
                }
                _ => {
                    let list = entities(&client, Some(ENTITY_RANGE))?;
                    let found = list
                        .as_array()
                        .and_then(|list| list.iter().find(|entity| entity["id"].as_i64() == Some(id as i64)));
                    done(found.cloned().unwrap_or(Value::Null))
                }
            }
        }
        "entities" => {
            let range = args.get("maxDistance").and_then(Value::as_f64).unwrap_or(ENTITY_RANGE).min(ENTITY_RANGE);
            match &ctl.snapshots {
                Some(snapshots) if snapshots.state(client.entity).is_some() => {
                    done(snapshots.entities(client.entity, range))
                }
                _ => done(entities(&client, Some(range))?),
            }
        }
        "inventory" => done(inventory(&client)?),
        "container" => done(window(&client)?),
        "players" => {
            let list = client.tab_list().map_err(|error| anyhow!("{error}"))?;
            let mut players = Vec::new();
            for info in list.values() {
                players.push(json!({
                    "uuid": info.uuid.to_string(),
                    "username": info.profile.name,
                    "gamemode": format!("{:?}", info.gamemode).to_lowercase(),
                    "ping": info.latency,
                    "displayName": info.display_name.as_ref().map(|name| text(name)),
                }));
            }
            done(Value::Array(players))
        }
        "blockAt" => {
            let position = block_pos(args)?;
            let state = world_of(ctl)?.read().get_block_state(position);
            match state {
                Some(state) => done(block_json(position, state)),
                None => done(Value::Null),
            }
        }
        "blocksAt" => {
            let list = args.get("positions").and_then(Value::as_array).context("positions")?;
            let world = world_of(ctl)?;
            let world = world.read();
            let mut out = Vec::with_capacity(list.len());
            for item in list {
                let position = block_pos(item)?;
                match world.get_block_state(position) {
                    Some(state) => out.push(block_json(position, state)),
                    None => out.push(Value::Null),
                }
            }
            done(Value::Array(out))
        }
        "stateIds" => {
            // Raw state ids of a box of blocks, for fast scans in JS: x, y, z ranges inclusive.
            let (x0, y0, z0) = (arg_i64(args, "x0")? as i32, arg_i64(args, "y0")? as i32, arg_i64(args, "z0")? as i32);
            let (x1, y1, z1) = (arg_i64(args, "x1")? as i32, arg_i64(args, "y1")? as i32, arg_i64(args, "z1")? as i32);
            let volume = ((x1 - x0 + 1) as i64) * ((y1 - y0 + 1) as i64) * ((z1 - z0 + 1) as i64);
            if !(0..=262_144).contains(&volume) {
                bail!("stateIds box is too large ({volume} blocks)");
            }
            let world = world_of(ctl)?;
            let world = world.read();
            let mut out = Vec::with_capacity(volume as usize);
            for y in y0..=y1 {
                for z in z0..=z1 {
                    for x in x0..=x1 {
                        let state = world.get_block_state(BlockPos::new(x, y, z));
                        out.push(state.map(|state| state.id() as i64).unwrap_or(-1));
                    }
                }
            }
            done(json!(out))
        }
        "stateInfo" => {
            let id = arg_i64(args, "id")?;
            let state = BlockState::try_from(id as u32).map_err(|_| anyhow!("no block state {id}"))?;
            done(block_json(BlockPos::new(0, 0, 0), state))
        }
        "findBlocks" => {
            let names: Vec<String> = args
                .get("names")
                .and_then(Value::as_array)
                .context("names")?
                .iter()
                .filter_map(|name| name.as_str().map(str::to_owned))
                .collect();
            let max_distance = args.get("maxDistance").and_then(Value::as_f64).unwrap_or(16.0);
            let count = args.get("count").and_then(Value::as_u64).unwrap_or(1) as usize;
            let origin = match args.get("point") {
                Some(point) if point.is_object() => {
                    Vec3::new(arg_f64(point, "x")?, arg_f64(point, "y")?, arg_f64(point, "z")?)
                }
                // A bot that is not in a world just now (dead, respawning, between connections) finds nothing.
                _ => match client.entity().position() {
                    Ok(position) => position,
                    Err(_) => return done(json!([])),
                },
            };
            let mut states = BlockStates { set: Default::default() };
            for name in &names {
                if let Ok(found) = block_kind_states(name) {
                    states.set.extend(found.set);
                }
            }
            let world = world_of(ctl)?;
            let world = world.read();
            let found = find_blocks_within(&world, origin, max_distance, &states);
            let mut found = found;
            found.sort_by(|a, b| a.0.total_cmp(&b.0));
            found.truncate(count);
            let positions: Vec<Value> = found
                .iter()
                .map(|(_, position)| json!({ "x": position.x, "y": position.y, "z": position.z }))
                .collect();
            done(Value::Array(positions))
        }
        "raycast" => {
            let from = Vec3::new(arg_f64(args, "x")?, arg_f64(args, "y")?, arg_f64(args, "z")?);
            let to = Vec3::new(arg_f64(args, "tx")?, arg_f64(args, "ty")?, arg_f64(args, "tz")?);
            let fluids = arg_bool(args, "fluids");
            let world = world_of(ctl)?;
            let world = world.read();
            let context = azalea::physics::clip::ClipContext {
                from,
                to,
                block_shape_type: azalea::physics::clip::BlockShapeType::Outline,
                fluid_pick_type: if fluids {
                    azalea::physics::clip::FluidPickType::Any
                } else {
                    azalea::physics::clip::FluidPickType::None
                },
            };
            let hit = azalea::physics::clip::clip(&world.chunks, context);
            if hit.miss {
                done(Value::Null)
            } else {
                let state = world.get_block_state(hit.block_pos).unwrap_or_default();
                let mut block = block_json(hit.block_pos, state);
                block["face"] = json!(format!("{:?}", hit.direction).to_lowercase());
                block["intersect"] = vec3_json(hit.location);
                done(block)
            }
        }
        "lineOfSight" => {
            // Whether each target point can be seen from `from` (no block outline in the way), in one lock.
            let from = Vec3::new(arg_f64(args, "x")?, arg_f64(args, "y")?, arg_f64(args, "z")?);
            let targets = args.get("targets").and_then(Value::as_array).context("targets")?;
            let world = world_of(ctl)?;
            let world = world.read();
            let mut out = Vec::with_capacity(targets.len());
            for target in targets {
                let to = Vec3::new(arg_f64(target, "x")?, arg_f64(target, "y")?, arg_f64(target, "z")?);
                let distance = to.distance_to(from);
                if distance < 0.01 {
                    out.push(true);
                    continue;
                }
                let context = azalea::physics::clip::ClipContext {
                    from,
                    to,
                    block_shape_type: azalea::physics::clip::BlockShapeType::Outline,
                    fluid_pick_type: azalea::physics::clip::FluidPickType::None,
                };
                let hit = azalea::physics::clip::clip(&world.chunks, context);
                out.push(hit.miss || hit.location.distance_to(from) >= distance - 0.1);
            }
            done(json!(out))
        }
        "world" => {
            let world = world_of(ctl)?;
            let world = world.read();
            done(json!({ "minY": world.chunks.min_y(), "height": world.chunks.height() }))
        }
        "loadedColumns" => {
            let partial = client.partial_world().map_err(|error| anyhow!("{error}"))?;
            let partial = partial.read();
            let center = partial.chunks.view_center();
            let range = partial.chunks.view_range() as i32;
            let mut out = Vec::new();
            for dx in -range..=range {
                for dz in -range..=range {
                    let position = azalea::core::position::ChunkPos::new(center.x + dx, center.z + dz);
                    if partial.chunks.has(&position) {
                        out.push(json!({ "x": position.x, "z": position.z }));
                    }
                }
            }
            done(Value::Array(out))
        }
        "column" => {
            // A chunk column's non-air sections: palette of block names and 4096 indices per section (y, z, x order).
            let cx = arg_i64(args, "x")? as i32;
            let cz = arg_i64(args, "z")? as i32;
            let world = world_of(ctl)?;
            let world = world.read();
            let min_y = world.chunks.min_y();
            let height = world.chunks.height() as i32;
            let mut sections = Vec::new();
            let mut section_y = min_y;
            while section_y < min_y + height {
                let mut palette: Vec<String> = Vec::new();
                let mut lookup: HashMap<u16, u16> = HashMap::new();
                let mut indices: Vec<u16> = Vec::with_capacity(4096);
                let mut any_solid = false;
                for y in 0..16 {
                    for z in 0..16 {
                        for x in 0..16 {
                            let position = BlockPos::new(cx * 16 + x, section_y + y, cz * 16 + z);
                            let state = world.get_block_state(position).unwrap_or_default();
                            if !state.is_air() {
                                any_solid = true;
                            }
                            let index = *lookup.entry(state.id()).or_insert_with(|| {
                                palette.push(state_name(state));
                                (palette.len() - 1) as u16
                            });
                            indices.push(index);
                        }
                    }
                }
                if any_solid {
                    sections.push(json!({ "y": section_y, "palette": palette, "indices": indices }));
                }
                section_y += 16;
            }
            done(json!({ "x": cx, "z": cz, "sections": sections }))
        }
        "chat" => {
            let message = arg_str(args, "text")?;
            if let Some(command) = message.strip_prefix('/') {
                ctl.stats.commands.fetch_add(1, Ordering::Relaxed);
                client.write_command_packet(command);
            } else {
                ctl.stats.chats.fetch_add(1, Ordering::Relaxed);
                client.write_chat_packet(message);
            }
            done(Value::Null)
        }
        "walk" => {
            client.walk(walk_direction(arg_str(args, "direction")?)?);
            done(Value::Null)
        }
        "sprint" => {
            client.sprint(sprint_direction(arg_str(args, "direction")?)?);
            done(Value::Null)
        }
        "jump" => {
            client.jump();
            done(Value::Null)
        }
        "setJumping" => {
            client.set_jumping(arg_bool(args, "jumping")).map_err(|error| anyhow!("{error}"))?;
            done(Value::Null)
        }
        "setCrouching" => {
            client.set_crouching(arg_bool(args, "crouching")).map_err(|error| anyhow!("{error}"))?;
            done(Value::Null)
        }
        "sendCommand" => {
            ctl.stats.commands.fetch_add(1, Ordering::Relaxed);
            client.write_command_packet(arg_str(args, "command")?.trim_start_matches('/'));
            done(Value::Null)
        }
        "setDirection" => {
            let yaw = arg_f64(args, "yRot")? as f32;
            let pitch = arg_f64(args, "xRot")? as f32;
            client.set_direction(yaw, pitch.clamp(-90.0, 90.0)).map_err(|error| anyhow!("{error}"))?;
            done(Value::Null)
        }
        "lookAt" => {
            look_at(&client, Vec3::new(arg_f64(args, "x")?, arg_f64(args, "y")?, arg_f64(args, "z")?));
            done(Value::Null)
        }
        "swingArm" => {
            client.ecs.write().trigger(azalea_client::interact::SwingArmEvent { entity: client.entity });
            done(Value::Null)
        }
        "attack" => {
            // An entity that left since the script saw it is a miss, not an error.
            let Ok(target) = entity_for(&client, arg_i64(args, "id")?) else {
                return done(json!(false));
            };
            client.attack(target);
            ctl.stats.attacks.fetch_add(1, Ordering::Relaxed);
            done(json!(true))
        }
        "entityInteract" => {
            let Ok(target) = entity_for(&client, arg_i64(args, "id")?) else {
                return done(json!(false));
            };
            client.entity_interact(target);
            done(json!(true))
        }
        "startUseItem" => {
            client.start_use_item();
            done(Value::Null)
        }
        "useItem" => {
            // The held item's own use (eat, drink, draw), whatever is in front. `start_use_item` right-clicks the block
            // or entity under the crosshair instead and, unlike vanilla's client, never follows a block click that did
            // nothing with this packet, so a bot facing a block within reach could never eat.
            let look = client.component::<LookDirection>().map(|look| *look).unwrap_or_default();
            let seq = next_sequence(&client);
            client.write_packet(ServerboundUseItem {
                hand: hand_for(args),
                seq,
                y_rot: look.y_rot(),
                x_rot: look.x_rot(),
            });
            done(json!({ "seq": seq }))
        }
        // Raw packets for scripts: a dig action on a block face, an attack or a right click on an entity by its
        // network id (tracked by this client or not).
        "playerAction" => {
            let action = match arg_str(args, "action")? {
                "start" => PlayerActionKind::StartDestroyBlock,
                "finish" => PlayerActionKind::StopDestroyBlock,
                "cancel" => PlayerActionKind::AbortDestroyBlock,
                other => bail!("no player action `{other}` (start, finish or cancel)"),
            };
            let position = block_pos(args)?;
            let direction = direction_from_name(args.get("face").and_then(Value::as_str).unwrap_or("up"));
            let seq = next_sequence(&client);
            send_player_action(&client, action, position, direction, seq);
            // Starting to dig counts as a break attempt.
            if matches!(action, PlayerActionKind::StartDestroyBlock) {
                ctl.stats.break_attempts.fetch_add(1, Ordering::Relaxed);
            }
            done(json!({ "seq": seq }))
        }
        // UseItem with the bot's rotation, whatever is under the crosshair (azalea's start_use_item is a right click:
        // on a block it sends UseItemOn instead).
        "rawUseItem" => {
            let (y_rot, x_rot) = {
                let ecs = client.ecs.read();
                ecs.get::<LookDirection>(client.entity).map(|look| (look.y_rot(), look.x_rot())).unwrap_or_default()
            };
            let seq = next_sequence(&client);
            client.write_packet(ServerboundUseItem { hand: hand_for(args), seq, y_rot, x_rot });
            done(json!({ "seq": seq }))
        }
        "rawAttack" => {
            client.write_packet(ServerboundAttack { entity_id: MinecraftEntityId(arg_i64(args, "id")? as i32) });
            ctl.stats.attacks.fetch_add(1, Ordering::Relaxed);
            done(Value::Null)
        }
        "rawInteract" => {
            let id = arg_i64(args, "id")?;
            // Where the click lands: the entity's position when this client knows it, as azalea's entity_interact
            // does when the entity is not under the crosshair.
            let location = entity_for(&client, id)
                .ok()
                .and_then(|entity| client.ecs.read().get::<Position>(entity).map(|position| **position))
                .unwrap_or_default();
            client.write_packet(ServerboundInteract {
                entity_id: MinecraftEntityId(id as i32),
                hand: hand_for(args),
                location: LpVec3::from(location),
                using_secondary_action: arg_bool(args, "sneaking"),
            });
            done(Value::Null)
        }
        "releaseUseItem" => {
            send_player_action(&client, PlayerActionKind::ReleaseUseItem, BlockPos::new(0, 0, 0), Direction::Down, 0);
            done(Value::Null)
        }
        "blockInteract" => {
            // Right-click a block face: places the held block against it, or uses the block.
            let position = block_pos(args)?;
            let direction = direction_from_name(args.get("face").and_then(Value::as_str).unwrap_or("up"));
            let normal = direction.normal();
            // Where on the block the click lands, relative to its corner: the middle of the face unless given.
            let offset = match args.get("cursor") {
                Some(cursor) => Vec3::new(arg_f64(cursor, "x")?, arg_f64(cursor, "y")?, arg_f64(cursor, "z")?),
                None => {
                    Vec3::new(0.5 + normal.x as f64 * 0.5, 0.5 + normal.y as f64 * 0.5, 0.5 + normal.z as f64 * 0.5)
                }
            };
            let cursor =
                Vec3::new(position.x as f64 + offset.x, position.y as f64 + offset.y, position.z as f64 + offset.z);
            let seq = next_sequence(&client);
            client.write_packet(ServerboundUseItemOn {
                hand: hand_for(args),
                block_hit: BlockHit {
                    block_pos: position,
                    direction,
                    location: cursor,
                    inside: false,
                    world_border: false,
                },
                seq,
            });
            client.ecs.write().trigger(azalea_client::interact::SwingArmEvent { entity: client.entity });
            if arg_bool(args, "place") {
                ctl.stats.places.fetch_add(1, Ordering::Relaxed);
                ctl.stats.place_attempts.fetch_add(1, Ordering::Relaxed);
            }
            done(json!({ "seq": seq }))
        }
        "mine" => {
            let position = block_pos(args)?;
            let Some(original) = block_state_at(&client, position)? else {
                bail!("the block at {position} is not loaded");
            };
            if original.is_air() {
                bail!("there is nothing to dig at {position}");
            }
            if !arg_bool(args, "noLook") {
                look_at(&client, position.center());
            }
            client.start_mining(position);
            ctl.stats.break_attempts.fetch_add(1, Ordering::Relaxed);
            let stats = ctl.stats.clone();
            let started_tick = client.ticks_connected();
            let mut seen_mining = false;
            let mut idle_since: Option<u64> = None;
            let pending: Pending = Box::new(move |client: &Client| {
                // Count game ticks, not calls: a busy runtime may run this several times for one tick, or once for many.
                let now = client.ticks_connected();
                let ticks = now.saturating_sub(started_tick);
                let current = block_state_at(client, position).ok().flatten();
                if let Some(state) = current
                    && state != original
                {
                    stats.digs.fetch_add(1, Ordering::Relaxed);
                    return Some(Ok(json!({ "broken": true, "stateId": state.id() })));
                }
                if std::env::var_os("AZALEAJS_DEBUG_DIG").is_some() {
                    eprintln!(
                        "dig tick {ticks} mining={} state={:?}",
                        client.is_mining(),
                        current.map(|state| state.id())
                    );
                }
                if client.is_mining() {
                    seen_mining = true;
                    idle_since = None;
                } else {
                    let since = *idle_since.get_or_insert(now);
                    // Mining starts a tick after the event; once it stops, the server takes a moment to confirm.
                    let limit = if seen_mining { 20 } else { 40 };
                    if now.saturating_sub(since) > limit && ticks > limit {
                        return Some(Err(anyhow!("mining stopped before the block broke")));
                    }
                }
                None
            });
            Ok(OpResult::Pending(pending))
        }
        "stopMining" => {
            client.left_click_mine(false);
            if client.is_mining() {
                // A dig azalea started (start_mining) carries on until it is aborted: its StopMiningBlockEvent
                // sends AbortDestroyBlock and clears the client's mining state.
                client.ecs.write().write_message(azalea_client::mining::StopMiningBlockEvent { entity: client.entity });
            } else {
                let position = block_pos(args).unwrap_or(BlockPos::new(0, 0, 0));
                send_player_action(&client, PlayerActionKind::AbortDestroyBlock, position, Direction::Down, 0);
            }
            done(Value::Null)
        }
        "setSelectedHotbarSlot" => {
            let slot = arg_i64(args, "slot")?.clamp(0, 8) as u8;
            select_hotbar(&client, slot);
            done(Value::Null)
        }
        "equip" => {
            let name = arg_str(args, "name")?;
            let destination = args.get("destination").and_then(Value::as_str).unwrap_or("hand");
            let Some(slot) = find_item_slot(&client, name)? else {
                bail!("no {name} in the inventory");
            };
            let held = client.component::<Inventory>().map(|inventory| inventory.selected_hotbar_slot).unwrap_or(0);
            if destination == "off-hand" {
                container_click(&client, 0, SwapClick { source_slot: slot as u16, target_slot: 40 }.into());
            } else if (36..45).contains(&slot) {
                select_hotbar(&client, (slot - 36) as u8);
            } else {
                container_click(&client, 0, SwapClick { source_slot: slot as u16, target_slot: held }.into());
            }
            done(json!({ "slot": slot }))
        }
        "toss" => {
            let slot = arg_i64(args, "slot")?;
            let count = args.get("count").and_then(Value::as_i64);
            let window = current_window_id(&client);
            match count {
                None => container_click(&client, window, ThrowClick::All { slot: slot as u16 }.into()),
                Some(count) => {
                    for _ in 0..count.max(1) {
                        container_click(&client, window, ThrowClick::Single { slot: slot as u16 }.into());
                    }
                }
            }
            done(Value::Null)
        }
        "containerClick" => {
            let slot = arg_i64(args, "slot")?;
            let button = args.get("button").and_then(Value::as_i64).unwrap_or(0);
            let mode = args.get("mode").and_then(Value::as_i64).unwrap_or(0);
            let window = args
                .get("window")
                .and_then(Value::as_i64)
                .map(|id| id as i32)
                .unwrap_or_else(|| current_window_id(&client));
            let operation = click_operation(slot, button, mode)?;
            container_click(&client, window, operation);
            done(Value::Null)
        }
        "closeContainer" => {
            let id = current_window_id(&client);
            client
                .ecs
                .write()
                .trigger(azalea_client::client_inventory::CloseContainerEvent { entity: client.entity, id });
            done(json!({ "id": id }))
        }
        "swapHands" => {
            send_player_action(
                &client,
                PlayerActionKind::SwapItemWithOffhand,
                BlockPos::new(0, 0, 0),
                Direction::Down,
                0,
            );
            done(Value::Null)
        }
        // A menu's own buttons: an enchanting table's offers (0-2), a stonecutter's or loom's recipe, a lectern's page.
        "containerButton" => {
            let id =
                args.get("container").and_then(Value::as_i64).map(|id| id as i32).unwrap_or(current_window_id(&client));
            client.write_packet(ServerboundContainerButtonClick {
                container_id: id,
                button_id: arg_i64(args, "button")? as u32,
            });
            done(json!({ "id": id }))
        }
        // A merchant menu's offer, by its index in the offers list: the server fills the trade slots from the inventory.
        "selectTrade" => {
            client.write_packet(ServerboundSelectTrade { item: arg_i64(args, "index")? as u32 });
            done(Value::Null)
        }
        // An anvil's name field.
        "renameItem" => {
            let name = args.get("name").and_then(Value::as_str).unwrap_or_default().to_owned();
            client.write_packet(ServerboundRenameItem { name });
            done(Value::Null)
        }
        // The text of a sign the bot placed (the server opens the editor after the place).
        "signUpdate" => {
            let mut lines: [String; 4] = Default::default();
            for (index, line) in args.get("lines").and_then(Value::as_array).into_iter().flatten().take(4).enumerate() {
                lines[index] = line.as_str().unwrap_or_default().to_owned();
            }
            client.write_packet(ServerboundSignUpdate {
                pos: block_pos(args)?,
                is_front_text: args.get("front").and_then(Value::as_bool).unwrap_or(true),
                lines,
            });
            done(Value::Null)
        }
        // A book and quill's pages (and a title, which signs it), the held one by its hotbar slot.
        "editBook" => {
            let pages: Vec<String> = args
                .get("pages")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .map(|page| page.as_str().unwrap_or_default().to_owned())
                .collect();
            client.write_packet(ServerboundEditBook {
                slot: arg_i64(args, "slot")? as u32,
                pages,
                title: args.get("title").and_then(Value::as_str).map(str::to_owned),
            });
            done(Value::Null)
        }
        // The biome at each position (4x4x4 cells, as the chunk data has them), by name; null where it is not loaded.
        "biomesAt" => {
            let list = args.get("positions").and_then(Value::as_array).context("positions")?;
            let world = world_of(ctl)?;
            let biomes: Vec<Option<azalea::registry::data::Biome>> = {
                let world = world.read();
                list.iter().map(|item| block_pos(item).ok().and_then(|position| world.get_biome(position))).collect()
            };
            let names = client
                .with_registry_holder(|registries| {
                    biomes
                        .iter()
                        .map(|biome| {
                            use azalea::registry::{DataRegistryKey, data_registry::DataRegistryWithKey};
                            match biome.as_ref().and_then(|biome| biome.key_owned(registries)) {
                                Some(key) => json!(classify::short_name(&key.into_ident().to_string())),
                                None => Value::Null,
                            }
                        })
                        .collect::<Vec<Value>>()
                })
                .map_err(|error| anyhow!("{error}"))?;
            done(Value::Array(names))
        }
        "dropHeld" => {
            let action =
                if arg_bool(args, "all") { PlayerActionKind::DropAllItems } else { PlayerActionKind::DropItem };
            send_player_action(&client, action, BlockPos::new(0, 0, 0), Direction::Down, 0);
            done(Value::Null)
        }
        "respawn" => {
            client.write_packet(azalea::protocol::packets::game::s_client_command::ServerboundClientCommand {
                action: azalea::protocol::packets::game::s_client_command::Action::PerformRespawn,
            });
            done(Value::Null)
        }
        // The server answers with its statistics for this player (an awardStats event), as the vanilla statistics
        // screen asks.
        "requestStats" => {
            client.write_packet(azalea::protocol::packets::game::s_client_command::ServerboundClientCommand {
                action: azalea::protocol::packets::game::s_client_command::Action::RequestStats,
            });
            done(Value::Null)
        }
        // The bed the bot sleeps in (its entity data's sleeping position), or null when it is awake.
        "sleepingPos" => {
            let ecs = client.ecs.read();
            let position = ecs.get::<azalea::entity::metadata::SleepingPos>(client.entity).and_then(|pos| pos.0);
            done(position.map(|pos| json!({ "x": pos.x, "y": pos.y, "z": pos.z })).unwrap_or(Value::Null))
        }
        // Gets out of bed, as the "Leave Bed" button does.
        "leaveBed" => {
            use azalea::protocol::packets::game::s_player_command::{Action, ServerboundPlayerCommand};
            // copied out, so the read lock is let go before the packet is written
            let id = *client.component::<MinecraftEntityId>().map_err(|error| anyhow!("{error}"))?;
            client.write_packet(ServerboundPlayerCommand { id, action: Action::StopSleeping, data: 0 });
            done(Value::Null)
        }
        "disconnect" => {
            ctl.stats.quitting.lock().insert(client.entity.to_bits());
            client.disconnect();
            done(Value::Null)
        }
        "tabComplete" => {
            let command = arg_str(args, "text")?;
            let id = ctl.tab_complete_id;
            ctl.tab_complete_id = ctl.tab_complete_id.wrapping_add(1);
            client.write_packet(azalea::protocol::packets::game::s_command_suggestion::ServerboundCommandSuggestion {
                id,
                command: command.to_owned(),
            });
            done(json!({ "id": id }))
        }
        "setCreativeSlot" => {
            let slot = arg_i64(args, "slot")? as u16;
            let name = arg_str(args, "item")?;
            let count = args.get("count").and_then(Value::as_i64).unwrap_or(1) as i32;
            let full = if name.contains(':') { name.to_owned() } else { format!("minecraft:{name}") };
            let kind =
                azalea::registry::builtin::ItemKind::from_str(&full).map_err(|_| anyhow!("unknown item `{name}`"))?;
            client.write_packet(
                azalea::protocol::packets::game::s_set_creative_mode_slot::ServerboundSetCreativeModeSlot {
                    slot_num: slot,
                    item_stack: ItemStack::new(kind, count),
                },
            );
            done(Value::Null)
        }
        "goto" | "startGoto" => {
            let goal = JsonGoal::parse(args.get("goal").context("goal")?)?;
            let allow_mining = arg_bool(args, "allowMining");
            // `retryOnNoPath: false`: a search that finds no way at all ends the walk (not reached) instead of being
            // searched again every tick until the stall.
            let retry = args.get("retryOnNoPath").and_then(Value::as_bool).unwrap_or(true);
            let opts = PathfinderOpts::new().allow_mining(allow_mining).retry_on_no_path(retry);
            client.start_goto_with_opts(goal.clone(), opts);
            if op == "startGoto" {
                return done(Value::Null);
            }
            let stats = ctl.stats.clone();
            let started_tick = client.ticks_connected();
            let target = goal.target();
            let mut best_distance = f64::INFINITY;
            let mut best_tick = started_tick;
            let pending: Pending = Box::new(move |client: &Client| {
                // Give the goto event a couple of game ticks to be handled before checking whether the pathfinder is idle.
                let now = client.ticks_connected();
                let waited = now.saturating_sub(started_tick);
                let position = client.entity().position().ok()?;
                // A goal the path finder can't reach it keeps trying; give up after 15 s without getting closer.
                if let Some(target) = target {
                    let dx = position.x - target.x;
                    let dz = position.z - target.z;
                    let dy = if target.y.is_nan() { 0.0 } else { position.y - target.y };
                    let distance = (dx * dx + dy * dy + dz * dz).sqrt();
                    if distance < best_distance - 0.5 {
                        best_distance = distance;
                        best_tick = now;
                    }
                    if now.saturating_sub(best_tick) > STALL_TICKS && !goal.reached(position) {
                        client.force_stop_pathfinding();
                        stats.goals_failed.fetch_add(1, Ordering::Relaxed);
                        return Some(Ok(json!({ "reached": false, "stalled": true, "position": vec3_json(position) })));
                    }
                }
                if waited < 3 || !client.is_goto_target_reached() {
                    return None;
                }
                let reached = goal.reached(position);
                if reached {
                    stats.goals_reached.fetch_add(1, Ordering::Relaxed);
                } else {
                    stats.goals_failed.fetch_add(1, Ordering::Relaxed);
                }
                Some(Ok(json!({ "reached": reached, "position": vec3_json(position) })))
            });
            Ok(OpResult::Pending(pending))
        }
        "stopPathfinding" => {
            if arg_bool(args, "force") {
                client.force_stop_pathfinding();
            } else {
                client.stop_pathfinding();
            }
            done(Value::Null)
        }
        "pathState" => {
            let ecs = client.ecs.read();
            let calculating = ecs.get::<Pathfinder>(client.entity).map(|p| p.is_calculating).unwrap_or(false);
            let has_goal = ecs.get::<Pathfinder>(client.entity).map(|p| p.goal.is_some()).unwrap_or(false);
            let mut path = Vec::new();
            let mut partial = false;
            if let Some(executing) = ecs.get::<ExecutingPath>(client.entity) {
                partial = executing.is_path_partial;
                for edge in executing.path.iter().take(64) {
                    let target = edge.movement.target;
                    path.push(json!([target.x as f64 + 0.5, target.y as f64, target.z as f64 + 0.5]));
                }
            }
            drop(ecs);
            done(json!({ "calculating": calculating, "hasGoal": has_goal, "partial": partial, "path": path }))
        }
        "customClickAction" => {
            let id = arg_str(args, "id")?;
            let payload = args.get("payload").cloned().unwrap_or(Value::Null);
            let identifier = azalea::Identifier::new(id);
            client.write_packet(azalea::protocol::packets::game::s_custom_click_action::ServerboundCustomClickAction {
                id: identifier,
                payload: json_to_nbt(&payload),
            });
            done(Value::Null)
        }
        "ticks" => done(json!(client.ticks_connected())),
        "screenshot" => {
            use base64::Engine as _;
            let width = args.get("width").and_then(Value::as_u64).unwrap_or(640).clamp(16, 1920) as u32;
            let height = args.get("height").and_then(Value::as_u64).unwrap_or(360).clamp(16, 1080) as u32;
            // Minecraft's 70 degree setting is vertical. Explicit API overrides are horizontal.
            let fov = args
                .get("fov")
                .and_then(Value::as_f64)
                .unwrap_or_else(|| 2.0 * (35f64.to_radians().tan() * width as f64 / height as f64).atan().to_degrees());
            let reach = args.get("reach").and_then(Value::as_f64).unwrap_or(512.0);
            let shot = crate::screenshot::capture(&client, width, height, fov, reach, &args["hud"])?;
            done(json!({
                "png": base64::engine::general_purpose::STANDARD.encode(shot.png),
                "width": width,
                "height": height,
                "textured": shot.textured,
                "note": shot.note,
                "review": shot.review,
                "packs": shot.packs,
            }))
        }
        other => Err(anyhow!("unknown op `{other}`")),
    }
}

/// The blocks among `states` within `max_distance` of `origin`, nearest first. Unlike azalea's `find_blocks`, it
/// only looks at the chunk sections the sphere touches, so a search for a block that isn't there costs those
/// sections, not every loaded chunk (and it holds the world's read lock that much shorter).
fn find_blocks_within(
    world: &azalea_world::World,
    origin: Vec3,
    max_distance: f64,
    states: &BlockStates,
) -> Vec<(f64, BlockPos)> {
    use azalea_world::palette::Palette;
    let mut found = Vec::new();
    if states.set.is_empty() {
        return found;
    }
    let min_y = world.chunks.min_y();
    let radius = max_distance.max(0.0);
    let chunk_min_x = ((origin.x - radius) / 16.0).floor() as i32;
    let chunk_max_x = ((origin.x + radius) / 16.0).floor() as i32;
    let chunk_min_z = ((origin.z - radius) / 16.0).floor() as i32;
    let chunk_max_z = ((origin.z + radius) / 16.0).floor() as i32;
    let low_y = (origin.y - radius).floor() as i32;
    let high_y = (origin.y + radius).ceil() as i32;
    for chunk_x in chunk_min_x..=chunk_max_x {
        for chunk_z in chunk_min_z..=chunk_max_z {
            let position = azalea::core::position::ChunkPos::new(chunk_x, chunk_z);
            let Some(chunk) = world.chunks.get(&position) else {
                continue;
            };
            let chunk = chunk.read();
            for (section_index, section) in chunk.sections.iter().enumerate() {
                let section_low = min_y + (section_index as i32) * 16;
                if section_low + 15 < low_y || section_low > high_y {
                    continue;
                }
                let maybe = match &section.states.palette {
                    Palette::SingleValue(id) => states.set.contains(id),
                    Palette::Linear(ids) => ids.iter().any(|id| states.set.contains(id)),
                    Palette::Hashmap(ids) => ids.iter().any(|id| states.set.contains(id)),
                    Palette::Global => true,
                };
                if !maybe {
                    continue;
                }
                for index in 0..4096 {
                    let state = section.states.get_at_index(index);
                    if !states.set.contains(&state) {
                        continue;
                    }
                    let local = section.states.pos_from_index(index);
                    let block = BlockPos::new(
                        chunk_x * 16 + local.x as i32,
                        section_low + local.y as i32,
                        chunk_z * 16 + local.z as i32,
                    );
                    let distance = block.center().distance_to(origin);
                    if distance <= radius {
                        found.push((distance, block));
                    }
                }
            }
        }
    }
    found
}

/// `minecraft:name[key=value,...]` for a block state (sorted keys), like prismarine-block's state names.
pub fn state_name(state: BlockState) -> String {
    let block: &dyn BlockTrait = state.to_trait();
    let mut properties: Vec<(&str, &str)> = block.property_map().into_iter().collect();
    properties.sort();
    let mut out = format!("minecraft:{}", block.id());
    if !properties.is_empty() {
        out.push('[');
        for (index, (key, value)) in properties.iter().enumerate() {
            if index > 0 {
                out.push(',');
            }
            out.push_str(key);
            out.push('=');
            out.push_str(value);
        }
        out.push(']');
    }
    out
}

/// JSON (from a dialog's inputs) to NBT for `custom_click_action`: strings, numbers (as floats or ints), booleans
/// (as bytes), objects and arrays.
pub fn json_to_nbt(value: &Value) -> simdnbt::owned::Nbt {
    match value {
        Value::Object(_) => {
            let simdnbt::owned::NbtTag::Compound(compound) = json_to_tag(value) else {
                return simdnbt::owned::Nbt::None;
            };
            simdnbt::owned::Nbt::Some(simdnbt::owned::BaseNbt::new("", compound))
        }
        _ => simdnbt::owned::Nbt::None,
    }
}

fn json_to_tag(value: &Value) -> simdnbt::owned::NbtTag {
    use simdnbt::owned::{NbtCompound, NbtList, NbtTag};
    match value {
        Value::Null => NbtTag::Byte(0),
        Value::Bool(flag) => NbtTag::Byte(i8::from(*flag)),
        Value::Number(number) => {
            if let Some(integer) = number.as_i64()
                && i32::try_from(integer).is_ok()
            {
                NbtTag::Int(integer as i32)
            } else {
                NbtTag::Float(number.as_f64().unwrap_or(0.0) as f32)
            }
        }
        Value::String(text) => NbtTag::String(text.as_str().into()),
        Value::Array(items) => {
            let strings: Vec<simdnbt::Mutf8String> =
                items.iter().map(|item| item.to_string().as_str().into()).collect();
            NbtTag::List(NbtList::String(strings))
        }
        Value::Object(map) if map.contains_key("$nbt") => {
            let item = map.get("value").cloned().unwrap_or(Value::Null);
            let number = item.as_f64().unwrap_or(0.0);
            match map.get("$nbt").and_then(Value::as_str).unwrap_or("") {
                "byte" => NbtTag::Byte(number as i8),
                "short" => NbtTag::Short(number as i16),
                "int" => NbtTag::Int(number as i32),
                "long" => NbtTag::Long(number as i64),
                "float" => NbtTag::Float(number as f32),
                "double" => NbtTag::Double(number),
                _ => {
                    NbtTag::String(item.as_str().map(str::to_owned).unwrap_or_else(|| item.to_string()).as_str().into())
                }
            }
        }
        Value::Object(map) => {
            let mut compound = NbtCompound::new();
            for (key, item) in map {
                compound.insert(key.as_str(), json_to_tag(item));
            }
            NbtTag::Compound(compound)
        }
    }
}
