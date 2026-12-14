//! Freeze the observing player's loaded columns once. Walking a ray must neither borrow another
//! player's chunks nor acquire a world and chunk lock per voxel for hundreds of thousands of rays.
use azalea::block::BlockState;
use azalea::core::position::ChunkPos;
use azalea_world::{PartialChunkStorage, Section, palette::Palette};
use std::collections::HashMap;

pub(super) struct Terrain {
    start: [i32; 2],
    side: usize,
    min_y: i32,
    columns: Vec<Option<Vec<Option<Section>>>>,
    pub loaded: usize,
    pub nearest_missing: Option<i32>,
    pub planes: usize,
    pub samples: Vec<[i32; 3]>,
}

impl Terrain {
    pub fn capture(chunks: &PartialChunkStorage, min_y: i32, eye: azalea::Vec3, reach: f64) -> Self {
        let radius = (reach / 16.).ceil() as i32;
        let side = (radius * 2 + 1) as usize;
        let start = [(eye.x.floor() as i32 >> 4) - radius, (eye.z.floor() as i32 >> 4) - radius];
        let mut result = Self {
            start,
            side,
            min_y,
            columns: Vec::with_capacity(side * side),
            loaded: 0,
            nearest_missing: None,
            planes: 0,
            samples: Vec::new(),
        };

        for index in 0..side * side {
            let x = start[0] + (index % side) as i32;
            let z = start[1] + (index / side) as i32;
            let pos = ChunkPos::new(x, z);
            let chunk = chunks.in_range(&pos).then(|| chunks.limited_get(&pos)).flatten();
            if chunk.is_none() {
                let dist = (x - start[0] - radius).abs().max((z - start[1] - radius).abs());
                result.nearest_missing = Some(result.nearest_missing.map_or(dist, |prev| prev.min(dist)));
            }
            let column = chunk.map(|chunk| {
                result.loaded += 1;
                chunk
                    .read()
                    .sections
                    .iter()
                    .enumerate()
                    .map(|(sy, section)| {
                        let y = min_y + 16 * sy as i32;
                        if matches!(section.states.palette, Palette::SingleValue(state) if state.is_air())
                            || (y as f64 - eye.y) > reach
                            || (eye.y - y as f64) > reach + 16.
                        {
                            return None;
                        }
                        Some(section.clone())
                    })
                    .collect()
            });
            result.columns.push(column);
        }
        result
    }
    pub fn inspect(&mut self) {
        let mut leaves = HashMap::new();
        for (k, column) in self.columns.iter().enumerate() {
            let Some(column) = column else { continue };
            for (j, section) in column.iter().enumerate() {
                let Some(section) = section else { continue };
                let count = leaf_planes(section, &mut leaves);
                if count > 0 {
                    self.planes += count;
                    if self.samples.len() < 4 {
                        self.samples.push([
                            (self.start[0] + (k % self.side) as i32) * 16,
                            self.min_y + 16 * j as i32,
                            (self.start[1] + (k / self.side) as i32) * 16,
                        ]);
                    }
                }
            }
        }
    }

    #[inline]
    pub fn block(&self, [x, y, z]: [i32; 3]) -> Option<BlockState> {
        let cx = ((x >> 4) - self.start[0]) as usize;
        let cz = ((z >> 4) - self.start[1]) as usize;
        if cx >= self.side || cz >= self.side {
            return None;
        }
        let col = self.columns[cx + cz * self.side].as_ref()?;
        let section = col.get(((y - self.min_y) >> 4) as usize)?.as_ref()?;
        Some(section.states.get_at_index((((y & 15) << 8) | ((z & 15) << 4) | (x & 15)) as usize))
    }
}

// A solid section-aligned leaf sheet can be a deliberate hedge. Flag the geometry for review,
// never replace any blocks. Look in all three orientations, including behind the camera.
fn leaf_planes(section: &Section, cache: &mut HashMap<u16, bool>) -> usize {
    let mut leaf =
        |state: BlockState| *cache.entry(state.id()).or_insert_with(|| state.to_trait().id().ends_with("_leaves"));
    let states = &section.states;
    match &states.palette {
        Palette::SingleValue(state) => return if leaf(*state) { 48 } else { 0 },
        Palette::Linear(p) | Palette::Hashmap(p) if !p.iter().copied().any(&mut leaf) => return 0,
        _ => {}
    }
    let mut counts = [0u16; 48];
    for i in 0..4096 {
        if leaf(states.get_at_index(i)) {
            counts[i & 15] += 1;
            counts[16 + ((i >> 4) & 15)] += 1;
            counts[32 + (i >> 8)] += 1;
        }
    }
    counts.iter().filter(|&&count| count == 256).count()
}

#[cfg(test)]
mod tests {
    use super::*;
    fn leaves() -> BlockState {
        (0..=BlockState::MAX_STATE)
            .map(|id| BlockState::try_from(id).unwrap())
            .find(|b| b.to_trait().id() == "acacia_leaves")
            .unwrap()
    }

    #[test]
    fn detect_section_aligned_sheets_only_when_complete() {
        let leaf = leaves();
        for shift in [0, 4, 8] {
            let mut section = Section::default();
            for i in 0..4096 {
                if (i >> shift) & 15 == 0 {
                    section.states.set_at_index(i, leaf)
                }
            }
            let mut cache = HashMap::new();
            assert_eq!(leaf_planes(&section, &mut cache), 1);
            section.states.set_at_index(0, BlockState::AIR);
            assert_eq!(leaf_planes(&section, &mut cache), 0);
        }
    }

    #[test]
    fn negative_column_beyond_old_cutoff_and_outside_frustum() {
        let mut chunks = PartialChunkStorage::new(32);
        let pos = ChunkPos::new(-10, -2);
        let mut chunk = azalea_world::Chunk::default();
        chunk.sections[0].states.palette = Palette::SingleValue(leaves());
        chunks.limited_set(&pos, Some(std::sync::Arc::new(parking_lot::RwLock::new(chunk))));
        let eye = azalea::Vec3::new(0., 0., 0.);
        let old = Terrain::capture(&chunks, -64, eye, 48.);
        assert_eq!(old.loaded, 0);
        let mut terrain = Terrain::capture(&chunks, -64, eye, 512.);
        terrain.inspect();
        assert_eq!(terrain.loaded, 1);
        assert_eq!(terrain.block([-155, -60, -28]), Some(leaves()));
        assert_eq!(terrain.block([-155, -65, -28]), None);
        assert_eq!(terrain.planes, 48);
        assert_eq!(terrain.samples, vec![[-160, -64, -32]]);
    }
}
