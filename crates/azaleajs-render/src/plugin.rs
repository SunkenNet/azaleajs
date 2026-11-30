//! The ECS side of the renderer: a bevy plugin added to the bot engine's
//! shared azalea `App`.
//!
//! Every `Update` it picks the bot the window follows (cycled with Tab in the
//! window), forwards chunk and block updates of that bot's world to the
//! mesher, and publishes a [`Scene`] snapshot (camera pose and nearby
//! entities) that the window thread reads. Nothing here blocks on the window.

use std::{
    collections::HashSet,
    sync::{
        Arc,
        atomic::{AtomicBool, AtomicU32, Ordering},
    },
};

use azalea::{
    app::{App, Plugin, Update},
    block_update::{QueuedServerBlockUpdates, handle_block_update_event},
    chunks::{ReceiveChunkEvent, handle_receive_chunk_event},
    core::position::{ChunkPos, ChunkSectionPos},
    ecs::{
        entity::Entity,
        message::MessageReader,
        query::{With, Without},
        resource::Resource,
        schedule::IntoScheduleConfigs,
        system::{Query, Res, ResMut},
    },
    entity::{
        Dead, EntityKindComponent, LocalEntity, LookDirection, Position,
        dimensions::EntityDimensions, metadata::Health,
    },
    local_player::{Hunger, WorldHolder},
    player::GameProfileComponent,
    registry::builtin::EntityKind,
    world::WorldName,
};
use crossbeam::channel::Sender;
use parking_lot::{Mutex, RwLock};

use crate::{HudBoard, app::WorldUpdate};

/// Entities further than this (in blocks) from the followed bot aren't drawn.
const ENTITY_RANGE: f64 = 128.0;
/// Chunks within this many chunks of the followed bot are re-sent to the
/// mesher when the window switches to a different world.
const RESEND_CHUNK_RADIUS: i32 = 16;

/// State shared between the ECS systems and the window thread.
pub(crate) struct Shared {
    pub world_tx: Sender<WorldUpdate>,
    pub scene: Mutex<Scene>,
    /// Bumped by the window every time Tab is pressed.
    pub follow_cycle: AtomicU32,
    /// Set by the window when it closes, so the plugin stops sending.
    pub closed: AtomicBool,
    pub hud: HudBoard,
}

/// What the window draws, published by the ECS every `Update`.
#[derive(Clone, Default)]
pub(crate) struct Scene {
    /// Usernames of every local bot, sorted.
    pub bots: Vec<String>,
    pub followed: Option<FollowedBot>,
    pub entities: Vec<EntitySnapshot>,
}

#[derive(Clone, Debug)]
pub(crate) struct FollowedBot {
    pub name: String,
    pub world: String,
    /// Feet position.
    pub pos: [f64; 3],
    pub eye_height: f32,
    /// Minecraft yaw/pitch in degrees.
    pub yaw: f32,
    pub pitch: f32,
    pub health: Option<f32>,
    pub food: Option<u32>,
}

#[derive(Clone, Debug)]
pub(crate) struct EntitySnapshot {
    pub entity: Entity,
    pub kind: EntityKind,
    pub pos: [f64; 3],
    pub yaw: f32,
    pub pitch: f32,
    pub width: f32,
    pub height: f32,
    pub is_followed: bool,
}

/// The bevy plugin returned by [`crate::render_plugin`]. Add it to the App
/// before calling `azalea_client::start_ecs_runner`.
pub struct RenderPlugin {
    pub(crate) shared: Arc<Shared>,
}

#[derive(Resource)]
struct RenderShared(Arc<Shared>);

/// Which bot and world the window currently shows.
#[derive(Resource, Default)]
struct FollowState {
    followed: Option<String>,
    seen_cycle: u32,
    world: Option<Arc<RwLock<azalea::world::World>>>,
}

impl Plugin for RenderPlugin {
    fn build(&self, app: &mut App) {
        app.insert_resource(RenderShared(self.shared.clone()))
            .init_resource::<FollowState>()
            .add_systems(
                Update,
                (
                    // only reads components other systems write; any order is fine
                    follow_and_snapshot.ambiguous_with_all(),
                    forward_block_updates.before(handle_block_update_event),
                    forward_chunks.after(handle_receive_chunk_event),
                )
                    .chain(),
            );
    }
}

type BotQuery<'w, 's> = Query<
    'w,
    's,
    (
        Entity,
        &'static GameProfileComponent,
        &'static WorldHolder,
        &'static Position,
        &'static LookDirection,
        Option<&'static EntityDimensions>,
        Option<&'static WorldName>,
        Option<&'static Health>,
        Option<&'static Hunger>,
    ),
    With<LocalEntity>,
>;

type EntityQuery<'w, 's> = Query<
    'w,
    's,
    (
        Entity,
        &'static EntityKindComponent,
        &'static Position,
        Option<&'static LookDirection>,
        Option<&'static EntityDimensions>,
        Option<&'static WorldName>,
    ),
    Without<Dead>,
>;

fn follow_and_snapshot(
    shared: Res<RenderShared>,
    mut state: ResMut<FollowState>,
    bots: BotQuery,
    entities: EntityQuery,
) {
    let shared = &shared.0;
    if shared.closed.load(Ordering::Relaxed) {
        return;
    }

    let mut names: Vec<&str> = bots.iter().map(|b| b.1.0.name.as_str()).collect();
    names.sort_unstable();

    // Tab in the window: move to the next bot by name
    let cycle = shared.follow_cycle.load(Ordering::Relaxed);
    let presses = cycle.wrapping_sub(state.seen_cycle);
    state.seen_cycle = cycle;
    if !names.is_empty() {
        let current = state
            .followed
            .as_deref()
            .and_then(|f| names.iter().position(|n| *n == f));
        let index = match current {
            Some(i) => (i + presses as usize) % names.len(),
            None => 0,
        };
        if current != Some(index) {
            state.followed = Some(names[index].to_owned());
        }
    }

    let followed = state
        .followed
        .as_deref()
        .and_then(|name| bots.iter().find(|b| b.1.0.name == name));

    let Some((entity, profile, holder, pos, look, dims, world_name, health, hunger)) = followed
    else {
        let mut scene = shared.scene.lock();
        scene.bots = names.iter().map(|n| (*n).to_owned()).collect();
        scene.followed = None;
        scene.entities.clear();
        return;
    };

    // a different world (first bot, a dimension change or Tab to a bot
    // elsewhere): hand the mesher the new world and the chunks it has loaded
    let world_changed = !state
        .world
        .as_ref()
        .is_some_and(|w| Arc::ptr_eq(w, &holder.shared));
    if world_changed {
        state.world = Some(holder.shared.clone());
        let _ = shared
            .world_tx
            .send(WorldUpdate::WorldAdded(holder.shared.clone()));
        let center = ChunkPos::from(**pos);
        let world = holder.shared.read();
        for dx in -RESEND_CHUNK_RADIUS..=RESEND_CHUNK_RADIUS {
            for dz in -RESEND_CHUNK_RADIUS..=RESEND_CHUNK_RADIUS {
                let cpos = ChunkPos::new(center.x + dx, center.z + dz);
                if world.chunks.get(&cpos).is_some() {
                    let _ = shared.world_tx.send(WorldUpdate::ChunkAdded(cpos));
                }
            }
        }
    }

    let followed = FollowedBot {
        name: profile.0.name.clone(),
        world: world_name.map(|w| w.0.to_string()).unwrap_or_default(),
        pos: [pos.x, pos.y, pos.z],
        eye_height: dims.map_or(1.62, |d| d.eye_height),
        yaw: look.y_rot(),
        pitch: look.x_rot(),
        health: health.map(|h| h.0),
        food: hunger.map(|h| h.food),
    };

    let center = **pos;
    let snapshots = entities
        .iter()
        .filter(|e| e.5 == world_name)
        .filter(|e| (**e.2).distance_squared_to(center) <= ENTITY_RANGE * ENTITY_RANGE)
        .map(|(e, kind, p, look, dims, _)| EntitySnapshot {
            entity: e,
            kind: kind.0,
            pos: [p.x, p.y, p.z],
            yaw: look.map_or(0., |l| l.y_rot()),
            pitch: look.map_or(0., |l| l.x_rot()),
            width: dims.map_or(0.6, |d| d.width),
            height: dims.map_or(1.8, |d| d.height),
            is_followed: e == entity,
        })
        .collect();

    let mut scene = shared.scene.lock();
    scene.bots = names.iter().map(|n| (*n).to_owned()).collect();
    scene.followed = Some(followed);
    scene.entities = snapshots;
}

fn forward_block_updates(
    shared: Res<RenderShared>,
    state: Res<FollowState>,
    query: Query<(&QueuedServerBlockUpdates, &WorldHolder)>,
) {
    let Some(world) = &state.world else {
        return;
    };
    let mut sections = HashSet::new();
    for (queued, holder) in query.iter() {
        if !Arc::ptr_eq(&holder.shared, world) {
            continue;
        }
        for (pos, _) in &queued.list {
            let spos = ChunkSectionPos::from(*pos);
            sections.insert(spos);
            // a block on a section edge changes the neighbour's culled faces
            let local = [pos.x & 15, pos.y & 15, pos.z & 15];
            for (axis, v) in local.into_iter().enumerate() {
                let step = match v {
                    0 => -1,
                    15 => 1,
                    _ => continue,
                };
                let mut n = spos;
                match axis {
                    0 => n.x += step,
                    1 => n.y += step,
                    _ => n.z += step,
                }
                sections.insert(n);
            }
        }
    }
    for spos in sections {
        let _ = shared.0.world_tx.send(WorldUpdate::SectionChange(spos));
    }
}

fn forward_chunks(
    shared: Res<RenderShared>,
    state: Res<FollowState>,
    mut events: MessageReader<ReceiveChunkEvent>,
    holders: Query<&WorldHolder>,
) {
    let Some(world) = &state.world else {
        events.clear();
        return;
    };
    let mut sent = HashSet::new();
    for event in events.read() {
        let Ok(holder) = holders.get(event.entity) else {
            continue;
        };
        if !Arc::ptr_eq(&holder.shared, world) {
            continue;
        }
        let pos = ChunkPos::new(event.packet.x, event.packet.z);
        if sent.insert(pos) {
            let _ = shared.0.world_tx.send(WorldUpdate::ChunkAdded(pos));
        }
    }
}
