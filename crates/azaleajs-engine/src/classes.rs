//! The shared class table and the world scan that reads it.
//!
//! Bots do not reason about a thousand block types: `azaleajs:classes` boils every block, item and entity type down to
//! one packed 16-bit record (class in bits 0-3, tier in bits 4-7, flags in bits 8-15) by its rules (ordinary script
//! files, `js/classes/`), and hands the block, item and entity records here once per process. The block records are
//! spread over every block state, so the table is about 60 KB whatever the bot count, immutable once set, and shared
//! by every bot on every thread (a set from a reloaded rule file swaps it whole).
//!
//! The scan is the bot's sight of the world: one call per think reads a box round its feet against the table and
//! answers per-class counts of the blocks a player could see there (a face open to the air, in the light), the best
//! few positions of each interesting class (a clear line from the eyes), and what the feet are next to: lava, fire,
//! water over the eyes, a drop at the edge, the light level. JS never sees the individual blocks.

use std::sync::Arc;
use std::sync::OnceLock;

use anyhow::{Result, bail};
use azalea::BlockPos;
use azalea::Vec3;
use azalea::block::BlockState;
use azalea::registry::builtin::BlockKind;
use parking_lot::RwLock;

/// Block classes, as `js/azaleajs/classes.js` numbers them.
pub const AIR: u16 = 0;
pub const FILLER: u16 = 1;
pub const RESOURCE: u16 = 2;
pub const HAZARD: u16 = 3;
pub const LIQUID: u16 = 4;
pub const PLANT: u16 = 15;
pub const LIGHT: u16 = 14;

/// Block flags (bits 8-15 of a record).
pub const SOLID: u16 = 1 << 8;
pub const GLOWS: u16 = 1 << 13;

pub const CLASSES: usize = 16;

/// The records, by block state id, block kind id, item id and entity type id.
pub struct ClassTable {
    pub states: Vec<u16>,
    pub blocks: Vec<u16>,
    pub items: Vec<u16>,
    pub entities: Vec<u16>,
    /// Counts up with each set, so a runtime can tell the table changed.
    pub generation: u64,
}

fn slot() -> &'static RwLock<Option<Arc<ClassTable>>> {
    static TABLE: OnceLock<RwLock<Option<Arc<ClassTable>>>> = OnceLock::new();
    TABLE.get_or_init(|| RwLock::new(None))
}

/// The table, once a runtime set it.
pub fn get() -> Option<Arc<ClassTable>> {
    slot().read().clone()
}

/// Sets the table from records per block kind, item and entity type (registry id order); returns its generation.
pub fn set(blocks: Vec<u16>, items: Vec<u16>, entities: Vec<u16>) -> Result<u64> {
    let max = BlockState::MAX_STATE as usize;
    let mut states = vec![0u16; max + 1];
    for (id, record) in states.iter_mut().enumerate() {
        let Ok(state) = BlockState::try_from(id as u32) else {
            continue;
        };
        let kind = azalea::registry::Registry::to_u32(&BlockKind::from(state)) as usize;
        let Some(&found) = blocks.get(kind) else {
            bail!("the block records stop at {} but block kind {kind} exists", blocks.len());
        };
        *record = found;
    }
    let mut guard = slot().write();
    let generation = guard.as_ref().map(|table| table.generation + 1).unwrap_or(1);
    *guard = Some(Arc::new(ClassTable { states, blocks, items, entities, generation }));
    Ok(generation)
}

pub fn class_of(record: u16) -> usize {
    (record & 0xf) as usize
}

pub fn tier_of(record: u16) -> i32 {
    ((record >> 4) & 0xf) as i32
}

/// What a scan looks at. Every size is capped, so a script cannot ask for a scan that takes milliseconds.
#[derive(Clone, Copy, Debug)]
pub struct ScanParams {
    /// Half the box's width (blocks each way on x and z).
    pub radius: i32,
    pub down: i32,
    pub up: i32,
    /// Positions reported per class.
    pub per_class: usize,
    /// Lines of sight checked at most.
    pub rays: usize,
    /// How far it sees where it stands in the dark (light under 4).
    pub dark_range: i32,
}

impl ScanParams {
    pub fn clamped(self) -> ScanParams {
        ScanParams {
            radius: self.radius.clamp(1, 16),
            down: self.down.clamp(1, 16),
            up: self.up.clamp(1, 16),
            per_class: self.per_class.clamp(0, 8),
            rays: self.rays.min(96),
            dark_range: self.dark_range.clamp(1, 16),
        }
    }
}

/// Where the answer's fields are (`out` is i32s; `js/azaleajs/senses.js` reads the same layout).
pub const OUT_COUNTS: usize = 0;
pub const OUT_LIGHT_BLOCK: usize = 16;
pub const OUT_SKY: usize = 17;
pub const OUT_DROP: usize = 18;
pub const OUT_HAZARDS: usize = 19;
pub const OUT_EDGES: usize = 20;
pub const OUT_DEEPEST: usize = 21;
pub const OUT_HAZARD: usize = 22;
pub const OUT_WATER_DEPTH: usize = 26;
pub const OUT_READ: usize = 27;
pub const OUT_TOP_COUNT: usize = 29;
pub const OUT_TOP: usize = 30;

/// Hazard bits (`OUT_HAZARDS`).
pub const LAVA_NEAR: i32 = 1;
pub const LAVA_CLOSE: i32 = 2;
pub const FIRE: i32 = 4;
pub const EYES_IN_WATER: i32 = 8;
pub const POWDER_SNOW: i32 = 16;
pub const PRICKLY: i32 = 32;
pub const MAGMA: i32 = 64;
pub const SUFFOCATING: i32 = 128;
pub const FEET_IN_WATER: i32 = 256;
pub const LAVA_BELOW: i32 = 512;

/// The size of an answer with `per_class` positions per class.
pub fn out_len(per_class: usize) -> usize {
    OUT_TOP + CLASSES * per_class * 5
}

struct Candidate {
    score: i64,
    tier: i32,
    position: BlockPos,
}

/// A box of records read once, so the neighbour checks read memory instead of the world.
struct BoxRecords {
    origin: BlockPos,
    size: (i32, i32, i32),
    records: Vec<u16>,
}

impl BoxRecords {
    fn read(world: &azalea_world::World, table: &ClassTable, origin: BlockPos, size: (i32, i32, i32)) -> BoxRecords {
        let mut records = Vec::with_capacity((size.0 * size.1 * size.2) as usize);
        for y in 0..size.1 {
            for z in 0..size.2 {
                for x in 0..size.0 {
                    let position = BlockPos::new(origin.x + x, origin.y + y, origin.z + z);
                    // An unloaded block reads as solid filler: nothing to see, nothing to fall into.
                    let record = match world.get_block_state(position) {
                        Some(state) => table.states.get(state.id() as usize).copied().unwrap_or(FILLER | SOLID),
                        None => FILLER | SOLID,
                    };
                    records.push(record);
                }
            }
        }
        BoxRecords { origin, size, records }
    }

    fn at(&self, x: i32, y: i32, z: i32) -> Option<u16> {
        let (dx, dy, dz) = (x - self.origin.x, y - self.origin.y, z - self.origin.z);
        if dx < 0 || dy < 0 || dz < 0 || dx >= self.size.0 || dy >= self.size.1 || dz >= self.size.2 {
            return None;
        }
        Some(self.records[((dy * self.size.2 + dz) * self.size.0 + dx) as usize])
    }

    fn solid(&self, x: i32, y: i32, z: i32) -> bool {
        self.at(x, y, z).map(|record| record & SOLID != 0).unwrap_or(true)
    }
}

fn is_named(record: u16, class: u16, tier: i32) -> bool {
    class_of(record) == class as usize && tier_of(record) == tier
}

/// The scan (see the module comment). `feet` is the block the bot stands in, `eyes` its eye position. Writes
/// `out_len(params.per_class)` values into `out`.
pub fn scan(
    world: &azalea_world::World,
    table: &ClassTable,
    feet: BlockPos,
    eyes: Vec3,
    params: ScanParams,
    out: &mut Vec<i32>,
) {
    let params = params.clamped();
    out.clear();
    out.resize(out_len(params.per_class), 0);
    let r = params.radius;
    // One block of margin round the box, for the neighbour checks.
    let origin = BlockPos::new(feet.x - r - 1, feet.y - params.down - 1, feet.z - r - 1);
    let size = (2 * r + 3, params.down + params.up + 3, 2 * r + 3);
    let cells = BoxRecords::read(world, table, origin, size);
    out[OUT_READ] = cells.records.len() as i32;

    // The feet: what the body is in and next to.
    let mut hazards = 0;
    let feet_record = cells.at(feet.x, feet.y, feet.z).unwrap_or(0);
    let head_record = cells.at(feet.x, feet.y + 1, feet.z).unwrap_or(0);
    let eye_block = BlockPos::new(eyes.x.floor() as i32, eyes.y.floor() as i32, eyes.z.floor() as i32);
    let eye_record = cells.at(eye_block.x, eye_block.y, eye_block.z).unwrap_or(0);
    if class_of(eye_record) == LIQUID as usize {
        hazards |= EYES_IN_WATER;
    }
    if class_of(feet_record) == LIQUID as usize {
        hazards |= FEET_IN_WATER;
    }
    if head_record & SOLID != 0 && class_of(head_record) != LIQUID as usize {
        hazards |= SUFFOCATING;
    }
    let below = cells.at(feet.x, feet.y - 1, feet.z).unwrap_or(0);
    // Vanilla's harm tiers (js/classes): magma 3, powder snow 2, cactus and berry bushes 1, fire 6, lava 9.
    if is_named(below, HAZARD, 3) {
        hazards |= MAGMA;
    }
    if is_named(feet_record, HAZARD, 2) {
        hazards |= POWDER_SNOW;
    }
    for dy in -1..=2 {
        for dz in -3i32..=3 {
            for dx in -3i32..=3 {
                let record = cells.at(feet.x + dx, feet.y + dy, feet.z + dz).unwrap_or(0);
                if class_of(record) != HAZARD as usize {
                    continue;
                }
                let tier = tier_of(record);
                // Beside the body, or one down beside it with the cell above open (a pit to step into); one down
                // under a solid block beside it is the floor's business, not a danger.
                let near = dx.abs() <= 1
                    && dz.abs() <= 1
                    && dy <= 1
                    && (dy >= 0 || !cells.solid(feet.x + dx, feet.y, feet.z + dz));
                if tier >= 9 {
                    hazards |= LAVA_CLOSE;
                    if near {
                        hazards |= LAVA_NEAR;
                    }
                } else if tier >= 5 && near && dy <= 1 {
                    hazards |= FIRE;
                } else if tier == 1 && near && (0..=1).contains(&dy) {
                    hazards |= PRICKLY;
                }
            }
        }
    }

    // The drop under the feet and at each of the eight neighbours (cliffs and holes).
    let drop_at = |x: i32, z: i32| -> (i32, u16) {
        let mut depth = 0;
        let mut y = feet.y - 1;
        while depth < params.down + 1 {
            match cells.at(x, y, z) {
                Some(record) if record & SOLID == 0 && class_of(record) != LIQUID as usize => {
                    if class_of(record) == HAZARD as usize && tier_of(record) >= 9 {
                        return (depth + 1, record);
                    }
                    depth += 1;
                    y -= 1;
                }
                Some(record) => return (depth, record),
                None => return (depth, 0),
            }
        }
        (depth, 0)
    };
    let (drop, landing) = drop_at(feet.x, feet.z);
    if class_of(landing) == HAZARD as usize && tier_of(landing) >= 9 {
        hazards |= LAVA_BELOW;
    }
    out[OUT_DROP] = drop;
    let mut edges = 0;
    let mut deepest = 0;
    for (bit, (dx, dz)) in [(0, 1), (0, -1), (1, 0), (-1, 0), (1, 1), (1, -1), (-1, 1), (-1, -1)].iter().enumerate() {
        // A wall at the feet or head is no edge.
        if cells.solid(feet.x + dx, feet.y, feet.z + dz) {
            continue;
        }
        let (depth, record) = drop_at(feet.x + dx, feet.z + dz);
        if depth > 3 || (class_of(record) == HAZARD as usize && tier_of(record) >= 9) {
            edges |= 1 << bit;
        }
        deepest = deepest.max(depth);
    }
    out[OUT_EDGES] = edges;
    out[OUT_DEEPEST] = deepest;
    out[OUT_HAZARDS] = hazards;
    let mut water = 0;
    while water < params.down && cells.at(feet.x, feet.y - water, feet.z).map(class_of) == Some(LIQUID as usize) {
        water += 1;
    }
    out[OUT_WATER_DEPTH] = water;

    // The sky: nothing solid above the head, through the box and on up the column.
    let mut sky = 1;
    for y in feet.y + 2..feet.y + 2 + 48 {
        let record = match cells.at(feet.x, y, feet.z) {
            Some(record) => record,
            None => match world.get_block_state(BlockPos::new(feet.x, y, feet.z)) {
                Some(state) => table.states.get(state.id() as usize).copied().unwrap_or(0),
                None => break,
            },
        };
        if record & SOLID != 0 {
            sky = 0;
            break;
        }
    }
    out[OUT_SKY] = sky;

    // Block light at the feet: the brightest emitter in the box less its distance (no walls counted).
    let mut light = 0;
    for y in 0..size.1 {
        for z in 0..size.2 {
            for x in 0..size.0 {
                let record = cells.records[((y * size.2 + z) * size.0 + x) as usize];
                let level = if class_of(record) == LIGHT as usize {
                    tier_of(record)
                } else if record & GLOWS != 0 {
                    if tier_of(record) >= 9 { 15 } else { 13 }
                } else {
                    continue;
                };
                let distance =
                    (origin.x + x - feet.x).abs() + (origin.y + y - feet.y).abs() + (origin.z + z - feet.z).abs();
                light = light.max(level - distance);
            }
        }
    }
    out[OUT_LIGHT_BLOCK] = light;
    let dark = sky == 0 && light < 4;
    let sight = if dark { params.dark_range } else { i32::MAX };

    // Counts and candidates: blocks with a face open to the air (a player sees no buried ore), within sight.
    let mut candidates: Vec<Vec<Candidate>> = (0..CLASSES).map(|_| Vec::new()).collect();
    let mut nearest_hazard: Option<(i64, i32, BlockPos)> = None;
    for dy in -params.down..=params.up {
        for dz in -r..=r {
            for dx in -r..=r {
                let (x, y, z) = (feet.x + dx, feet.y + dy, feet.z + dz);
                let record = cells.at(x, y, z).unwrap_or(0);
                let class = class_of(record);
                if class == AIR as usize {
                    continue;
                }
                let open = !cells.solid(x + 1, y, z)
                    || !cells.solid(x - 1, y, z)
                    || !cells.solid(x, y + 1, z)
                    || !cells.solid(x, y - 1, z)
                    || !cells.solid(x, y, z + 1)
                    || !cells.solid(x, y, z - 1);
                if !open {
                    continue;
                }
                let distance_sq = (dx * dx + dy * dy + dz * dz) as i64;
                if dx.abs().max(dy.abs()).max(dz.abs()) > sight {
                    continue;
                }
                out[OUT_COUNTS + class] += 1;
                let tier = tier_of(record);
                if class == HAZARD as usize && tier > 0 && nearest_hazard.is_none_or(|(best, _, _)| distance_sq < best)
                {
                    nearest_hazard = Some((distance_sq, tier, BlockPos::new(x, y, z)));
                }
                if class == FILLER as usize || class == PLANT as usize || class == LIQUID as usize && tier == 0 {
                    continue;
                }
                // Higher tier first, then nearer.
                let score = (tier as i64) * 10_000 - distance_sq;
                let list = &mut candidates[class];
                let keep = params.per_class * 3;
                if list.len() < keep {
                    list.push(Candidate { score, tier, position: BlockPos::new(x, y, z) });
                } else if let Some(worst) = list.iter_mut().min_by_key(|candidate| candidate.score)
                    && worst.score < score
                {
                    *worst = Candidate { score, tier, position: BlockPos::new(x, y, z) };
                }
            }
        }
    }
    if let Some((_, tier, position)) = nearest_hazard {
        out[OUT_HAZARD] = tier;
        out[OUT_HAZARD + 1] = position.x;
        out[OUT_HAZARD + 2] = position.y;
        out[OUT_HAZARD + 3] = position.z;
    }

    // The best few of each class that a line from the eyes reaches, within the ray budget.
    let mut rays = params.rays;
    let mut written = 0;
    for (class, list) in candidates.iter_mut().enumerate() {
        list.sort_by_key(|candidate| std::cmp::Reverse(candidate.score));
        let mut kept = 0;
        for candidate in list.iter() {
            if kept >= params.per_class {
                break;
            }
            let position = candidate.position;
            let centre = Vec3::new(position.x as f64 + 0.5, position.y as f64 + 0.5, position.z as f64 + 0.5);
            let close = centre.distance_to(eyes) < 2.5;
            if !close {
                if rays == 0 {
                    break;
                }
                rays -= 1;
                if !sees(world, eyes, centre, position) {
                    continue;
                }
            }
            let at = OUT_TOP + written * 5;
            out[at] = class as i32;
            out[at + 1] = candidate.tier;
            out[at + 2] = position.x;
            out[at + 3] = position.y;
            out[at + 4] = position.z;
            written += 1;
            kept += 1;
        }
    }
    out[OUT_TOP_COUNT] = written as i32;
}

/// Whether a line from the eyes to the block's centre reaches the block before anything else.
fn sees(world: &azalea_world::World, eyes: Vec3, centre: Vec3, target: BlockPos) -> bool {
    let context = azalea::physics::clip::ClipContext {
        from: eyes,
        to: centre,
        block_shape_type: azalea::physics::clip::BlockShapeType::Outline,
        fluid_pick_type: azalea::physics::clip::FluidPickType::None,
    };
    let hit = azalea::physics::clip::clip(&world.chunks, context);
    hit.miss || hit.block_pos == target
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn records_pack_class_tier_and_flags() {
        let record: u16 = 2 | (7 << 4) | SOLID;
        assert_eq!(class_of(record), 2);
        assert_eq!(tier_of(record), 7);
        assert_ne!(record & SOLID, 0);
        let params = ScanParams { radius: 99, down: 0, up: 3, per_class: 50, rays: 1000, dark_range: 0 }.clamped();
        assert_eq!((params.radius, params.down, params.per_class, params.rays, params.dark_range), (16, 1, 8, 96, 1));
        assert_eq!(out_len(3), OUT_TOP + 16 * 15);
    }
}
