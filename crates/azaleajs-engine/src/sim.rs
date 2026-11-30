//! Simulated bots: bots with no server, for tests. Built from the pieces azalea's own simulation harness
//! (`azalea_client::test_utils::simulation`) uses: a networkless `RawConnection` whose clientbound packets the test
//! injects, the same registry, login and chunk packets, and an observer that records every packet the bot sends.
//! Unlike azalea's `Simulation`, they live in the real engine (shared ECS, schedule loop, event conversion), so a test
//! drives the whole path a script sees: packets in, events out to JS, ops from JS, packets sent.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{Result, anyhow};
use azalea::Client;
use azalea::ecs::entity::Entity;
use azalea::ecs::observer::On;
use azalea::protocol::packets::game::ServerboundGamePacket;
use azalea::protocol::packets::{Packet, ProtocolPacket};
use azalea_client::connection::RawConnection;
use azalea_client::local_player::WorldHolder;
use azalea_client::packet::config::SendConfigPacketEvent;
use azalea_client::packet::game::SendGamePacketEvent;
use azalea_protocol::packets::config::ServerboundConfigPacket;
use parking_lot::Mutex;

use crate::AppHook;

/// Every packet each simulated bot sent, in order.
pub type SentLog = Arc<Mutex<HashMap<Entity, Vec<ServerboundGamePacket>>>>;
/// Every packet each simulated bot sent in the configuration state, in order.
pub type SentConfigLog = Arc<Mutex<HashMap<Entity, Vec<ServerboundConfigPacket>>>>;

/// The hook that records sent packets (add it when starting an engine for simulated bots).
pub fn record_sent_packets(log: SentLog, config_log: SentConfigLog) -> AppHook {
    Box::new(move |app| {
        app.add_observer(move |event: On<SendGamePacketEvent>| {
            log.lock().entry(event.sent_by).or_default().push(event.packet.clone());
        });
        app.add_observer(move |event: On<SendConfigPacketEvent>| {
            config_log.lock().entry(event.sent_by).or_default().push(event.packet.clone());
        });
    })
}

/// A simulated bot's handle for the test.
#[derive(Clone)]
pub struct SimulatedBot {
    pub entity: Entity,
    pub client: Client,
    pub sent: SentLog,
    pub sent_config: SentConfigLog,
}

impl SimulatedBot {
    /// Hands the bot a clientbound packet as if the server sent it (in the bot's current protocol state).
    pub fn receive<P: ProtocolPacket + std::fmt::Debug>(&self, packet: impl Packet<P>) -> Result<()> {
        let buffer = azalea::protocol::write::serialize_packet(&packet.into_variant())
            .map_err(|error| anyhow!("could not encode the packet: {error}"))?;
        let mut ecs = self.client.ecs.write();
        let mut connection =
            ecs.get_mut::<RawConnection>(self.entity).ok_or_else(|| anyhow!("the simulated bot has no connection"))?;
        connection.injected_clientbound_packets.push(buffer);
        Ok(())
    }

    /// The packets the bot sent so far (and forgets them).
    pub fn take_sent(&self) -> Vec<ServerboundGamePacket> {
        self.sent.lock().remove(&self.entity).unwrap_or_default()
    }

    /// Waits until a sent packet matches, up to `timeout`; returns it.
    pub fn wait_sent(
        &self,
        timeout: Duration,
        matches: impl Fn(&ServerboundGamePacket) -> bool,
    ) -> Option<ServerboundGamePacket> {
        let until = std::time::Instant::now() + timeout;
        while std::time::Instant::now() < until {
            {
                let mut log = self.sent.lock();
                if let Some(list) = log.get_mut(&self.entity)
                    && let Some(index) = list.iter().position(&matches)
                {
                    return Some(list.remove(index));
                }
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        None
    }

    /// Waits until a packet the bot sent in the configuration state matches, up to `timeout`; returns it.
    pub fn wait_sent_config(
        &self,
        timeout: Duration,
        matches: impl Fn(&ServerboundConfigPacket) -> bool,
    ) -> Option<ServerboundConfigPacket> {
        let until = std::time::Instant::now() + timeout;
        while std::time::Instant::now() < until {
            {
                let mut log = self.sent_config.lock();
                if let Some(list) = log.get_mut(&self.entity)
                    && let Some(index) = list.iter().position(&matches)
                {
                    return Some(list.remove(index));
                }
            }
            std::thread::sleep(Duration::from_millis(10));
        }
        None
    }

    /// Runs `f` against the bot's world (to build terrain for a test).
    pub fn with_world<R>(&self, f: impl FnOnce(&mut azalea_world::World) -> R) -> Result<R> {
        let world = self.client.world().map_err(|error| anyhow!("{error}"))?;
        let mut world = world.write();
        Ok(f(&mut world))
    }

    /// The configuration and login a server sends: registries, finish configuration, then the login packet into
    /// the overworld, a chunk of air under the bot with a stone floor at y = 63, and its position.
    pub fn join_world(&self, x: i32, z: i32) -> Result<()> {
        use azalea::Identifier;
        use azalea::core::game_type::{GameMode, OptionalGameType};
        use azalea::core::position::{BlockPos, ChunkPos, Vec3};
        use azalea::entity::LookDirection;
        use azalea::protocol::common::movements::{PositionMoveRotation, RelativeMovements};
        use azalea::protocol::packets::common::CommonPlayerSpawnInfo;
        use azalea::protocol::packets::config::{ClientboundFinishConfiguration, ClientboundRegistryData};
        use azalea::protocol::packets::game::{
            ClientboundBlockUpdate, ClientboundLogin, ClientboundPlayerPosition, ClientboundSetChunkCacheCenter,
        };
        use azalea::registry::DataRegistry;
        use azalea::registry::builtin::BlockKind;
        use azalea::registry::data::DimensionKind;
        use azalea::registry::registry_holder::dimension_type::DimensionKindElement;
        use azalea_codec::Codec;
        use simdnbt::owned::NbtCompound;

        let pause = || std::thread::sleep(Duration::from_millis(120));
        self.receive(ClientboundRegistryData {
            registry_id: "world_clock".into(),
            entries: vec![("overworld".into(), Some(NbtCompound::default().into()))].into_iter().collect(),
        })?;
        pause();
        let element = DimensionKindElement { min_y: -64, height: 384, ..Default::default() };
        let tag = self
            .client
            .with_registry_holder(|registry| element.codec_write(azalea_codec::Ctx(registry)))
            .map_err(|error| anyhow!("{error}"))?
            .map_err(|error| anyhow!("{error:?}"))?;
        self.receive(ClientboundRegistryData {
            registry_id: Identifier::new("dimension_type"),
            entries: vec![("overworld".into(), Some(tag))],
        })?;
        pause();
        self.receive(ClientboundFinishConfiguration)?;
        pause();
        pause();
        let dimension_type = self
            .client
            .with_registry_holder(|registry| {
                registry.identifier_to_protocol_id("dimension_type", Identifier::new("minecraft:overworld"))
            })
            .map_err(|error| anyhow!("{error}"))?
            .ok_or_else(|| anyhow!("the overworld dimension type was not registered"))?;
        self.receive(ClientboundLogin {
            entity_id: azalea::core::entity_id::MinecraftEntityId(0),
            hardcore: false,
            levels: vec![],
            max_players: 20,
            chunk_radius: 8,
            simulation_distance: 8,
            reduced_debug_info: false,
            show_death_screen: true,
            do_limited_crafting: false,
            common: CommonPlayerSpawnInfo {
                dimension_type: DimensionKind::new_raw(dimension_type),
                dimension: Identifier::new("minecraft:overworld"),
                seed: 0,
                game_type: GameMode::Survival,
                previous_game_type: OptionalGameType(None),
                is_debug: false,
                is_flat: false,
                last_death_location: None,
                portal_cooldown: 0,
                sea_level: 63,
            },
            enforces_secure_chat: false,
            online_mode: false,
        })?;
        pause();
        let chunk_x = x.div_euclid(16);
        let chunk_z = z.div_euclid(16);
        self.receive(ClientboundSetChunkCacheCenter { x: chunk_x, z: chunk_z })?;
        for dx in -1..=1 {
            for dz in -1..=1 {
                self.receive(empty_chunk(ChunkPos::new(chunk_x + dx, chunk_z + dz), (384 + 64) / 16))?;
            }
        }
        pause();
        // A stone floor at y = 63 round the spawn (one block update per block, as a server sends changes).
        for floor_x in x - 12..=x + 12 {
            for floor_z in z - 12..=z + 12 {
                self.receive(ClientboundBlockUpdate {
                    pos: BlockPos::new(floor_x, 63, floor_z),
                    block_state: BlockKind::Stone.into(),
                })?;
            }
        }
        self.receive(ClientboundPlayerPosition {
            id: 1,
            change: PositionMoveRotation {
                pos: Vec3::new(x as f64 + 0.5, 64.0, z as f64 + 0.5),
                delta: Vec3::ZERO,
                look_direction: LookDirection::default(),
            },
            relative: RelativeMovements::all_absolute(),
        })?;
        pause();
        Ok(())
    }
}

/// Makes a simulated bot's entity in the engine's ECS: a networkless connection in the configuration state, and the
/// bot's name. Its events go to `events` like a real bot's.
pub fn spawn_entity(
    ecs: &Arc<parking_lot::RwLock<azalea::ecs::world::World>>,
    username: &str,
    events: tokio::sync::mpsc::UnboundedSender<azalea::Event>,
) -> Entity {
    use azalea::events::LocalPlayerEvents;
    use azalea::protocol::packets::ConnectionProtocol;
    use azalea_client::{InConfigState, LocalPlayerBundle, player::GameProfileComponent};

    let entity = {
        let mut world = ecs.write();
        let mut spawned = world.spawn_empty();
        let entity = spawned.id();
        let connection = RawConnection::new_networkless(ConnectionProtocol::Configuration);
        let world_holder = WorldHolder::new(entity, Arc::new(parking_lot::RwLock::new(azalea_world::World::default())));
        spawned.insert((
            LocalPlayerBundle { raw_connection: connection, world_holder, metadata: Default::default() },
            azalea_client::ClientInformation::default(),
            LocalPlayerEvents(events),
        ));
        entity
    };
    std::thread::sleep(Duration::from_millis(60));
    let uuid = azalea_crypto::offline::generate_uuid(username);
    ecs.write().entity_mut(entity).insert((
        InConfigState,
        GameProfileComponent(azalea::auth::game_profile::GameProfile::new(uuid, username.to_owned())),
    ));
    std::thread::sleep(Duration::from_millis(60));
    entity
}

/// An all-air chunk column, as `azalea_client::test_utils::simulation::make_basic_empty_chunk` makes it (that module
/// is only built with azalea-client's `log` feature, which would install bevy's global logger).
fn empty_chunk(
    position: azalea::core::position::ChunkPos,
    section_count: usize,
) -> azalea::protocol::packets::game::ClientboundLevelChunkWithLight {
    use azalea::buf::AzBuf;
    use azalea::protocol::packets::game::c_level_chunk_with_light::ClientboundLevelChunkPacketData;
    use azalea::protocol::packets::game::c_light_update::ClientboundLightUpdatePacketData;
    use azalea_world::{Section, palette::PalettedContainer};

    let mut bytes = Vec::new();
    let mut sections = Vec::new();
    for _ in 0..section_count {
        sections.push(Section {
            block_count: 0,
            fluid_count: 0,
            states: PalettedContainer::new(),
            biomes: PalettedContainer::new(),
        });
    }
    sections.azalea_write(&mut bytes).expect("writing to a Vec does not fail");
    azalea::protocol::packets::game::ClientboundLevelChunkWithLight {
        x: position.x,
        z: position.z,
        chunk_data: ClientboundLevelChunkPacketData {
            heightmaps: Default::default(),
            buffer: Arc::new(bytes.into()),
            block_entities: vec![],
        },
        light_data: ClientboundLightUpdatePacketData::default(),
    }
}
