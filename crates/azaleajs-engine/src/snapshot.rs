//! What the bots and their worlds looked like at the end of the last game tick, published outside the ECS.
//!
//! azalea keeps the whole ECS behind one lock, and its schedule holds that lock for milliseconds at a time, 80 times a
//! second. With hundreds of bots, scripts reading state through the lock (`bot.entity`, `bot.entities`, every tick)
//! kept it busy enough that new bots could not finish logging in. So a system at the end of each game tick, which
//! has the ECS to itself anyway, copies what the scripts read into this snapshot, and the `state` and `entities` ops
//! read the snapshot instead. A script sees the world as of the last tick, as a vanilla client renders it.

use std::collections::HashMap;
use std::sync::Arc;

use azalea::Vec3;
use azalea::ecs::entity::Entity;
use azalea::ecs::prelude::*;
use azalea::entity::{
    Dead, EntityKindComponent, EntityUuid, LocalEntity, LookDirection, Physics, Position,
    dimensions::EntityDimensions,
    inventory::Inventory,
    metadata::{
        AbstractAgeableBaby, AirSupply, Biting, Converting, CustomName, Health, ItemItem, OnFire, Owneruuid,
        SheepSheared, Tame, Tamed, VillagerVillagerData,
    },
};
use azalea_client::local_player::{Experience, Hunger, WorldHolder};
use azalea_client::player::GameProfileComponent;
use azalea_core::entity_id::MinecraftEntityId;
use azalea_world::WorldName;
use parking_lot::RwLock;
use serde_json::{Value, json};

use crate::classify;

/// One entity, kept compact (it is copied for every entity every tick); `to_json` builds what `entities` reports.
#[derive(Clone)]
pub struct EntitySnapshot {
    pub entity: Entity,
    pub minecraft_id: i32,
    pub position: Vec3,
    pub kind: azalea::registry::builtin::EntityKind,
    pub uuid: Option<uuid::Uuid>,
    pub username: Option<String>,
    pub custom_name: Option<String>,
    pub velocity: Option<Vec3>,
    pub on_ground: Option<bool>,
    pub yaw: f32,
    pub pitch: f32,
    pub height: f32,
    pub width: f32,
    pub health: Option<f32>,
    pub item: Option<azalea::registry::item::ItemStack>,
    pub dead: bool,
    pub is_bot: bool,
    /// What a player sees of it that goals ask about (bits of `TRAIT_*`): a baby, a sheared sheep, tamed, a fishing
    /// bobber with a bite, a zombie villager being cured.
    pub traits: u8,
    /// A tamed animal's owner.
    pub owner: Option<uuid::Uuid>,
    /// A villager's profession and level.
    pub villager: Option<(azalea::registry::builtin::VillagerProfession, u32)>,
}

pub const TRAIT_BABY: u8 = 1;
pub const TRAIT_SHEARED: u8 = 2;
pub const TRAIT_TAME: u8 = 4;
pub const TRAIT_BITING: u8 = 8;
pub const TRAIT_CONVERTING: u8 = 16;

impl EntitySnapshot {
    pub fn to_json(&self, distance: f64) -> Value {
        let name = self.kind.to_string();

        let mut out = json!({
            "id": self.minecraft_id,
            "uuid": self.uuid.map(|uuid| uuid.to_string()),
            "kind": classify::short_name(&name),
            "category": classify::entity_category(&name),
            "username": self.username,
            "customName": self.custom_name,
            "position": vec3_json(self.position),
            "velocity": self.velocity.map(vec3_json),
            "onGround": self.on_ground,
            "yRot": self.yaw,
            "xRot": self.pitch,
            "height": self.height,
            "width": self.width,
            "health": self.health,
            "item": self.item.as_ref().map(|item| crate::ops::item_json(0, item)).unwrap_or(Value::Null),
            "dead": self.dead,
            "isBot": self.is_bot,
            "distance": distance,
        });
        // Only what this entity has (most have none of it): the list is copied every tick.
        if self.traits != 0 {
            out["traits"] = json!(self.traits);
        }
        if let Some(owner) = self.owner {
            out["owner"] = json!(owner.to_string());
        }
        if let Some((profession, level)) = &self.villager {
            out["profession"] = json!(classify::short_name(&profession.to_string()));
            out["level"] = json!(level);
        }
        out
    }
}

/// One bot's own state.
#[derive(Clone)]
pub struct BotSnapshot {
    pub state: Value,
    pub position: Vec3,
    pub world_name: Option<WorldName>,
    pub world: Option<Arc<RwLock<azalea_world::World>>>,
}

/// Where an entity sits in [`Snapshot::worlds`]: its chunk column and its index in that column's list.
pub type EntitySlot = ((i32, i32), usize);

#[derive(Default)]
pub struct Snapshot {
    pub bots: HashMap<Entity, BotSnapshot>,
    /// Every entity of each world, by chunk column (x, z) for the nearby lookups.
    pub worlds: HashMap<WorldName, HashMap<(i32, i32), Vec<EntitySnapshot>>>,
    /// Where each entity of a world is in `worlds`, by its network id: its column and its index in that column.
    pub ids: HashMap<WorldName, HashMap<i32, EntitySlot>>,
    pub tick: u64,
}

/// The metadata an entity snapshot keeps beyond its body (see `EntitySnapshot::traits`).
type Traits = (
    Option<&'static AbstractAgeableBaby>,
    Option<&'static SheepSheared>,
    Option<&'static Tame>,
    Option<&'static Tamed>,
    Option<&'static Biting>,
    Option<&'static Converting>,
    Option<&'static Owneruuid>,
    Option<&'static VillagerVillagerData>,
);

/// The shared snapshot (cheap to clone).
#[derive(Clone, Default, Resource)]
pub struct Snapshots(pub Arc<RwLock<Snapshot>>);

fn vec3_json(position: Vec3) -> Value {
    json!({ "x": position.x, "y": position.y, "z": position.z })
}

#[allow(clippy::type_complexity)]
pub fn publish(
    snapshots: Res<Snapshots>,
    bots: Query<
        (
            Entity,
            &Position,
            &LookDirection,
            &Physics,
            Option<&Health>,
            Option<&Hunger>,
            Option<&Experience>,
            Option<&AirSupply>,
            Option<&EntityDimensions>,
            Option<&MinecraftEntityId>,
            Option<&WorldName>,
            Option<&Inventory>,
            Option<&Dead>,
            Option<&azalea_core::game_type::GameMode>,
            (Option<&WorldHolder>, Option<&OnFire>, Option<&azalea::entity::ActiveEffects>),
        ),
        With<LocalEntity>,
    >,
    entities: Query<(
        Entity,
        &MinecraftEntityId,
        &Position,
        &EntityKindComponent,
        &WorldName,
        Option<&LookDirection>,
        Option<&Physics>,
        Option<&EntityDimensions>,
        Option<&GameProfileComponent>,
        Option<&CustomName>,
        Option<&Health>,
        Option<&EntityUuid>,
        Option<&ItemItem>,
        (Option<&Dead>, Option<&LocalEntity>),
        Traits,
    )>,
) {
    let mut next = Snapshot::default();
    for (
        entity,
        position,
        look,
        physics,
        health,
        hunger,
        experience,
        air,
        dimensions,
        minecraft_id,
        world_name,
        inventory,
        dead,
        game_mode,
        (holder, on_fire, effects),
    ) in &bots
    {
        let dimensions = dimensions.cloned().unwrap_or(EntityDimensions::new(0.6, 1.8));
        let mut state = json!({
            "position": vec3_json(**position),
            "velocity": vec3_json(physics.velocity),
            "yRot": look.y_rot(),
            "xRot": look.x_rot(),
            "onGround": physics.on_ground(),
            "isInWater": physics.was_touching_water,
            "isInLava": physics.lava_fluid_height > 0.0,
            "horizontalCollision": physics.horizontal_collision,
            "health": health.map(|health| health.0),
            "food": hunger.map(|hunger| hunger.food),
            "saturation": hunger.map(|hunger| hunger.saturation),
            "oxygen": air.map(|air| air.0 / 15).unwrap_or(20),
            "experience": experience.map(|xp| json!({ "level": xp.level, "points": xp.total, "progress": xp.progress })),
            "height": dimensions.height,
            "width": dimensions.width,
            "eyeHeight": dimensions.eye_height,
            "entityId": minecraft_id.map(|id| id.0),
            "dimension": world_name.map(|name| name.0.to_string()),
            "heldSlot": inventory.map(|inventory| inventory.selected_hotbar_slot),
            "dead": dead.is_some(),
            "gameMode": game_mode.map(|mode| format!("{mode:?}").to_lowercase()),
            "onFire": on_fire.is_some_and(|fire| fire.0),
            "fallDistance": physics.fall_distance,
        });
        add_effects(&mut state, effects);
        next.bots.insert(
            entity,
            BotSnapshot {
                state,
                position: **position,
                world_name: world_name.cloned(),
                world: holder.map(|holder| holder.shared.clone()),
            },
        );
    }
    for (
        entity,
        minecraft_id,
        position,
        kind,
        world_name,
        look,
        physics,
        dimensions,
        profile,
        custom_name,
        health,
        uuid,
        item,
        (dead, local),
        (baby, sheared, tame, tamed, biting, converting, owner, villager),
    ) in &entities
    {
        let mut traits = 0;
        for (on, bit) in [
            (baby.is_some_and(|baby| baby.0), TRAIT_BABY),
            (sheared.is_some_and(|sheared| sheared.0), TRAIT_SHEARED),
            (tame.is_some_and(|tame| tame.0) || tamed.is_some_and(|tamed| tamed.0), TRAIT_TAME),
            (biting.is_some_and(|biting| biting.0), TRAIT_BITING),
            (converting.is_some_and(|converting| converting.0), TRAIT_CONVERTING),
        ] {
            if on {
                traits |= bit;
            }
        }
        let dimensions = dimensions.cloned().unwrap_or(EntityDimensions::new(0.6, 1.8));
        let column = ((position.x / 16.0).floor() as i32, (position.z / 16.0).floor() as i32);
        let list = next.worlds.entry(world_name.clone()).or_default().entry(column).or_default();
        next.ids.entry(world_name.clone()).or_default().insert(minecraft_id.0, (column, list.len()));
        list.push(EntitySnapshot {
            entity,
            minecraft_id: minecraft_id.0,
            position: **position,
            kind: kind.0,
            uuid: uuid.map(|uuid| **uuid),
            username: profile.map(|profile| profile.name.clone()),
            custom_name: custom_name.and_then(|name| name.0.as_ref().map(|name| name.to_string())),
            velocity: physics.map(|physics| physics.velocity),
            on_ground: physics.map(|physics| physics.on_ground()),
            yaw: look.map(|look| look.y_rot()).unwrap_or(0.0),
            pitch: look.map(|look| look.x_rot()).unwrap_or(0.0),
            height: dimensions.height,
            width: dimensions.width,
            health: health.map(|health| health.0),
            item: item.map(|item| item.0.clone()),
            dead: dead.is_some(),
            is_bot: local.is_some(),
            traits,
            owner: owner.and_then(|owner| owner.0),
            villager: villager.map(|data| (data.0.profession, data.0.level)),
        });
    }
    let mut shared = snapshots.0.write();
    next.tick = shared.tick + 1;
    *shared = next;
}

/// The bot's mob effects ([name, amplifier, ticks left]), only when it has any (most ticks it has none).
pub fn add_effects(state: &mut Value, effects: Option<&azalea::entity::ActiveEffects>) {
    let Some(effects) = effects.filter(|effects| !effects.0.is_empty()) else {
        return;
    };
    let list: Vec<Value> = effects
        .0
        .iter()
        .map(|(effect, data)| json!([classify::short_name(&effect.to_string()), data.amplifier, data.duration]))
        .collect();
    state["effects"] = Value::Array(list);
}

impl Snapshots {
    /// A bot's feet as of the last tick.
    pub fn position(&self, bot: Entity) -> Option<Vec3> {
        self.0.read().bots.get(&bot).map(|snapshot| snapshot.position)
    }

    /// A bot's own state as of the last tick.
    pub fn state(&self, bot: Entity) -> Option<Value> {
        self.0.read().bots.get(&bot).map(|snapshot| snapshot.state.clone())
    }

    /// The bot's world (for block reads), as of the last tick.
    pub fn world(&self, bot: Entity) -> Option<Arc<RwLock<azalea_world::World>>> {
        self.0.read().bots.get(&bot).and_then(|snapshot| snapshot.world.clone())
    }

    /// The tick the snapshot was taken at.
    pub fn tick(&self) -> u64 {
        self.0.read().tick
    }

    /// Every entity of the bot's world (distance from the bot included), with the world's name and the tick.
    pub fn world_entities(&self, bot: Entity) -> Value {
        let shared = self.0.read();
        let Some(me) = shared.bots.get(&bot) else {
            return json!({ "tick": shared.tick, "world": null, "entities": [] });
        };
        let Some(world_name) = &me.world_name else {
            return json!({ "tick": shared.tick, "world": null, "entities": [] });
        };
        let mut out = Vec::new();
        if let Some(columns) = shared.worlds.get(world_name) {
            for list in columns.values() {
                for entity in list {
                    out.push(entity.to_json(entity.position.distance_to(me.position)));
                }
            }
        }
        json!({ "tick": shared.tick, "world": world_name.0.to_string(), "entities": out })
    }

    /// One entity of the bot's world by its network id, with its distance, when it is within `range` of the bot (and
    /// not the bot itself); else null. An event handler asking who made a sound reads this, not the whole world.
    pub fn entity(&self, bot: Entity, id: i32, range: f64) -> Value {
        let shared = self.0.read();
        let Some(me) = shared.bots.get(&bot) else {
            return Value::Null;
        };
        let Some(world_name) = &me.world_name else {
            return Value::Null;
        };
        let found = shared
            .ids
            .get(world_name)
            .and_then(|ids| ids.get(&id))
            .and_then(|(column, index)| shared.worlds.get(world_name)?.get(column)?.get(*index));
        match found {
            Some(entity) if entity.entity != bot => {
                let distance = entity.position.distance_to(me.position);
                if distance <= range { entity.to_json(distance) } else { Value::Null }
            }
            _ => Value::Null,
        }
    }

    /// Entities within `range` of the bot (not the bot itself), each with its distance.
    pub fn entities(&self, bot: Entity, range: f64) -> Value {
        let shared = self.0.read();
        let Some(me) = shared.bots.get(&bot) else {
            return json!([]);
        };
        let Some(world_name) = &me.world_name else {
            return json!([]);
        };
        let Some(columns) = shared.worlds.get(world_name) else {
            return json!([]);
        };
        let radius = (range / 16.0).ceil() as i32;
        let center = ((me.position.x / 16.0).floor() as i32, (me.position.z / 16.0).floor() as i32);
        let mut out = Vec::new();
        for dx in -radius..=radius {
            for dz in -radius..=radius {
                let Some(list) = columns.get(&(center.0 + dx, center.1 + dz)) else {
                    continue;
                };
                for entity in list {
                    if entity.entity == bot {
                        continue;
                    }
                    let distance = entity.position.distance_to(me.position);
                    if distance > range {
                        continue;
                    }
                    out.push(entity.to_json(distance));
                }
            }
        }
        Value::Array(out)
    }
}
