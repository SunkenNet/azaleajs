//! Block textures for the CPU screenshot: every block state's model from the vanilla client assets (azaleajs-assets),
//! its faces textured, tinted (grass, foliage, water) and cut out (leaves, plants), with resource packs laid over
//! vanilla's textures as the game lays a server pack over its own: the `*.zip` packs of a folder (`--resource-packs`),
//! then the folder itself when it is an unpacked pack (it has `assets/`).
//!
//! A ray enters a block's cell; [`BlockTextures::hit`] intersects it with the state's model elements (in model space:
//! the variant's x/y rotation and each element's own rotation undone) and samples the face it meets first.

use std::collections::HashMap;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::sync::{Arc, OnceLock};

use anyhow::{Context, Result};
use azalea::block::BlockState;
use azaleajs_assets::processed::model::{BlockModel, Cube, Face};
use image::RgbaImage;
use parking_lot::Mutex;

/// Constant tints (no biome colours): grass, foliage, water, and the blocks whose tint never changes.
const GRASS: u32 = 0x7cbd6b;
const FOLIAGE: u32 = 0x59ae30;
const WATER: u32 = 0x3f76e4;
const CONSTANT_TINTS: [(&str, u32); 4] =
    [("birch_leaves", 0x80a755), ("spruce_leaves", 0x619961), ("lily_pad", 0x208030), ("redstone_wire", 0xb02010)];

/// One face of an element, ready to sample.
struct PreparedFace {
    texture: Option<Arc<Texture>>,
    uv: [f32; 4],
    rotation: i32,
    tint: Option<[f32; 3]>,
}

/// An element box in model space (0..16), with the rotation that undoes its own.
struct PreparedElement {
    from: [f64; 3],
    to: [f64; 3],
    rotation: Option<ElementRotation>,
    /// down, up, north, south, west, east.
    faces: [Option<PreparedFace>; 6],
    shade: bool,
}

#[derive(Clone, Copy)]
struct ElementRotation {
    origin: [f64; 3],
    /// Angles in radians about x, y, z.
    angles: [f64; 3],
}

/// One model of a state, with its variant rotation (quarter turns about x, then y).
struct PreparedModel {
    x_turns: u32,
    y_turns: u32,
    elements: Vec<PreparedElement>,
}

/// A texture's first frame, 0..1 RGBA.
pub struct Texture {
    image: RgbaImage,
    frame: (u32, u32),
}

impl Texture {
    fn sample(&self, u: f32, v: f32) -> [f32; 4] {
        let (width, height) = self.frame;
        let x = ((u / 16.0 * width as f32).floor() as i64).clamp(0, width as i64 - 1) as u32;
        let y = ((v / 16.0 * height as f32).floor() as i64).clamp(0, height as i64 - 1) as u32;
        let pixel = self.image.get_pixel(x, y);
        [pixel[0] as f32 / 255.0, pixel[1] as f32 / 255.0, pixel[2] as f32 / 255.0, pixel[3] as f32 / 255.0]
    }
}

/// What a ray met in a block: its colour (texture times tint), the face's normal in the world (for shading), and
/// how far along the ray.
pub struct Hit {
    pub distance: f64,
    pub colour: [f32; 3],
    pub normal_axis: usize,
    pub normal_sign: f64,
    pub shade: bool,
}

/// Every block state's model with its textures, the resource packs laid over.
pub struct BlockTextures {
    pub(crate) font: crate::screenshot::font::Font,
    pub(crate) skin: Option<RgbaImage>,
    assets: azaleajs_assets::Assets,
    textures: HashMap<String, Arc<Texture>>,
    models: Mutex<HashMap<u16, Arc<Vec<PreparedModel>>>>,
    /// The packs laid over vanilla's textures, as found.
    pub packs: Vec<PathBuf>,
}

fn rgb(colour: u32) -> [f32; 3] {
    [((colour >> 16) & 0xff) as f32 / 255.0, ((colour >> 8) & 0xff) as f32 / 255.0, (colour & 0xff) as f32 / 255.0]
}

/// The tint of a face with a tint index on `block` (the constants above; no biome colours).
fn tint_for(block: &str) -> [f32; 3] {
    for (name, colour) in CONSTANT_TINTS {
        if block == name {
            return rgb(colour);
        }
    }
    if block.contains("water") || block == "bubble_column" {
        rgb(WATER)
    } else if block.contains("leaves") || block == "vine" || block.contains("stem") {
        rgb(FOLIAGE)
    } else {
        rgb(GRASS)
    }
}

/// The resource packs in `folder`, in the order they are laid over vanilla (later wins): its zips by name, then the
/// folder itself when it is an unpacked pack.
pub fn resource_packs(folder: &Path) -> Vec<PathBuf> {
    let mut packs = Vec::new();
    if let Ok(entries) = std::fs::read_dir(folder) {
        let mut zips: Vec<PathBuf> = entries
            .flatten()
            .map(|entry| entry.path())
            .filter(|path| path.extension().is_some_and(|ext| ext == "zip"))
            .collect();
        zips.sort();
        packs.extend(zips);
    }
    if folder.join("assets").is_dir() {
        packs.push(folder.to_path_buf());
    }
    packs
}

/// The `minecraft` textures a pack (a folder or a zip) has, by name (`block/stone`).
fn pack_textures(pack: &Path) -> Result<Vec<(String, RgbaImage)>> {
    const PREFIX: &str = "assets/minecraft/textures/";
    let mut out = Vec::new();
    if pack.is_dir() {
        let root = pack.join(PREFIX);
        let mut stack = vec![root.clone()];
        while let Some(folder) = stack.pop() {
            for entry in std::fs::read_dir(&folder).into_iter().flatten().flatten() {
                let path = entry.path();
                if path.is_dir() {
                    stack.push(path);
                } else if path.extension().is_some_and(|ext| ext == "png") {
                    let name = path.strip_prefix(&root)?.with_extension("").to_string_lossy().replace('\\', "/");
                    let image = image::open(&path).with_context(|| format!("reading {}", path.display()))?.to_rgba8();
                    out.push((name, image));
                }
            }
        }
        return Ok(out);
    }
    let file = std::fs::File::open(pack).with_context(|| format!("opening {}", pack.display()))?;
    let mut zip = zip::ZipArchive::new(file).with_context(|| format!("reading {}", pack.display()))?;
    for index in 0..zip.len() {
        let mut entry = zip.by_index(index)?;
        let name = entry.name().to_owned();
        let Some(rest) = name.strip_prefix(PREFIX).and_then(|rest| rest.strip_suffix(".png")) else {
            continue;
        };
        let mut bytes = Vec::new();
        entry.read_to_end(&mut bytes)?;
        if let Ok(image) = image::load_from_memory(&bytes) {
            out.push((rest.to_owned(), image.to_rgba8()));
        }
    }
    Ok(out)
}

impl BlockTextures {
    /// Loads the models and textures from `assets_dir` (the `minecraft` folder of the extracted client jar, or the
    /// folder holding it) and lays `packs` over the textures.
    pub fn load(assets_dir: &Path, packs: &[PathBuf]) -> Result<BlockTextures> {
        let dir = if assets_dir.join("minecraft/blockstates").is_dir() {
            assets_dir.join("minecraft")
        } else {
            assets_dir.to_path_buf()
        };
        let assets = azaleajs_assets::load_assets(&dir, 16_384)
            .with_context(|| format!("loading assets from {}", dir.display()))?;
        let mut textures = HashMap::new();
        for (name, entry) in &assets.block_textures {
            let frame = entry.size();
            textures.insert(name.clone(), Arc::new(Texture { image: entry.data.clone(), frame }));
        }
        let mut used = Vec::new();
        for pack in packs {
            let found = pack_textures(pack)?;
            if found.is_empty() {
                continue;
            }
            for (name, image) in found {
                // An animated strip keeps its square frames.
                let frame = (image.width(), image.width().min(image.height()));
                textures.insert(name, Arc::new(Texture { image, frame }));
            }
            used.push(pack.clone());
        }
        let font = crate::screenshot::font::Font::load(&dir);
        let skin = image::open(dir.join("textures/entity/player/wide/steve.png")).ok().map(|img| img.into_rgba8());
        Ok(BlockTextures { font, skin, assets, textures, models: Mutex::new(HashMap::new()), packs: used })
    }

    fn texture(&self, model: &BlockModel, reference: &str) -> Option<Arc<Texture>> {
        let name = model.resolve_texture(reference)?;
        let name = name.strip_prefix("minecraft:").unwrap_or(name);
        self.textures.get(name).cloned()
    }

    fn prepare(&self, state: BlockState) -> Arc<Vec<PreparedModel>> {
        if let Some(found) = self.models.lock().get(&state.id()) {
            return found.clone();
        }
        let block = state.to_trait();
        let name = block.id();
        let tint = tint_for(name);
        let mut models = Vec::new();
        for variant in self.assets.get_variant_descs(state) {
            let model = &variant.model;
            let face = |face: &Option<Face>, default_uv: [f32; 4]| {
                face.as_ref().map(|face| PreparedFace {
                    texture: self.texture(model, &face.texture),
                    uv: face.uv.unwrap_or(default_uv),
                    rotation: face.rotation.rem_euclid(360),
                    tint: (face.tintindex >= 0).then_some(tint),
                })
            };
            let mut elements = Vec::new();
            for cube in &model.elements {
                elements.push(prepare_element(cube, &face));
            }
            // A block the game draws in code (water, lava, chests, signs) has no elements: a full box with its
            // particle texture.
            if elements.is_empty()
                && let Some(texture) = self.texture(model, "#particle")
            {
                let tinted = name.contains("water").then_some(tint);
                let faces = std::array::from_fn(|_| {
                    Some(PreparedFace {
                        texture: Some(texture.clone()),
                        uv: [0.0, 0.0, 16.0, 16.0],
                        rotation: 0,
                        tint: tinted,
                    })
                });
                elements.push(PreparedElement { from: [0.0; 3], to: [16.0; 3], rotation: None, faces, shade: true });
            }
            models.push(PreparedModel {
                x_turns: (variant.x_rotation.rem_euclid(360) / 90) as u32,
                y_turns: (variant.y_rotation.rem_euclid(360) / 90) as u32,
                elements,
            });
        }
        let models = Arc::new(models);
        self.models.lock().insert(state.id(), models.clone());
        models
    }

    /// Whether the state draws anything at all.
    pub fn has_model(&self, state: BlockState) -> bool {
        self.prepare(state).iter().any(|model| !model.elements.is_empty())
    }

    /// The first opaque texel a ray meets in the block at `cell`: `origin` and `direction` (unit length) in world
    /// space, distances along the ray in blocks.
    pub fn hit(&self, state: BlockState, cell: [i32; 3], origin: [f64; 3], direction: [f64; 3]) -> Option<Hit> {
        let models = self.prepare(state);
        let mut best: Option<Hit> = None;
        for model in models.iter() {
            // World to model space (16 to a block, centred on 8,8,8): undo the y turns, then the x turns.
            let to_model = |point: [f64; 3], is_point: bool| {
                let centre = if is_point { 8.0 } else { 0.0 };
                let mut p = [point[0] - centre, point[1] - centre, point[2] - centre];
                for _ in 0..model.y_turns {
                    p = [p[2], p[1], -p[0]];
                }
                for _ in 0..model.x_turns {
                    p = [p[0], -p[2], p[1]];
                }
                [p[0] + centre, p[1] + centre, p[2] + centre]
            };
            let local = [
                (origin[0] - cell[0] as f64) * 16.0,
                (origin[1] - cell[1] as f64) * 16.0,
                (origin[2] - cell[2] as f64) * 16.0,
            ];
            let ray_origin = to_model(local, true);
            let ray_direction = to_model([direction[0] * 16.0, direction[1] * 16.0, direction[2] * 16.0], false);
            for element in &model.elements {
                let (o, d) = match element.rotation {
                    Some(rotation) => (rotation.undo_point(ray_origin), rotation.undo_vector(ray_direction)),
                    None => (ray_origin, ray_direction),
                };
                let Some((t, face_index, point)) = intersect(o, d, element) else {
                    continue;
                };
                if best.as_ref().is_some_and(|hit| hit.distance <= t) {
                    continue;
                }
                let Some(face) = &element.faces[face_index] else {
                    continue;
                };
                let Some(texture) = &face.texture else {
                    continue;
                };
                let (u, v) = face_uv(face_index, point, element, face);
                let texel = texture.sample(u, v);
                if texel[3] < 0.5 {
                    continue;
                }
                let tint = face.tint.unwrap_or([1.0, 1.0, 1.0]);
                // The face's normal back in world space (its axis and sign), for the shading.
                let (axis, sign) = world_normal(face_index, model.x_turns, model.y_turns);
                best = Some(Hit {
                    distance: t,
                    colour: [texel[0] * tint[0], texel[1] * tint[1], texel[2] * tint[2]],
                    normal_axis: axis,
                    normal_sign: sign,
                    shade: element.shade,
                });
            }
        }
        best
    }
}

impl ElementRotation {
    fn undo_vector(&self, v: [f64; 3]) -> [f64; 3] {
        let mut p = v;
        // Undo z, then y, then x (the rotation was applied x, y, z).
        let [ax, ay, az] = self.angles;
        if az != 0.0 {
            let (s, c) = az.sin_cos();
            p = [p[0] * c + p[1] * s, -p[0] * s + p[1] * c, p[2]];
        }
        if ay != 0.0 {
            let (s, c) = ay.sin_cos();
            p = [p[0] * c - p[2] * s, p[1], p[0] * s + p[2] * c];
        }
        if ax != 0.0 {
            let (s, c) = ax.sin_cos();
            p = [p[0], p[1] * c + p[2] * s, -p[1] * s + p[2] * c];
        }
        p
    }

    fn undo_point(&self, point: [f64; 3]) -> [f64; 3] {
        let o = self.origin;
        let v = self.undo_vector([point[0] - o[0], point[1] - o[1], point[2] - o[2]]);
        [v[0] + o[0], v[1] + o[1], v[2] + o[2]]
    }
}

/// Prepares one face of an element from its JSON face and its default UVs.
type FaceMaker<'a> = &'a dyn Fn(&Option<Face>, [f32; 4]) -> Option<PreparedFace>;

fn prepare_element(cube: &Cube, face: FaceMaker) -> PreparedElement {
    let from = [cube.from.x as f64, cube.from.y as f64, cube.from.z as f64];
    let to = [cube.to.x as f64, cube.to.y as f64, cube.to.z as f64];
    let (fx, fy, fz) = (cube.from.x, cube.from.y, cube.from.z);
    let (tx, ty, tz) = (cube.to.x, cube.to.y, cube.to.z);
    // Vanilla's default UVs (FaceBakery.defaultFaceUV).
    let faces = [
        face(&cube.faces.down, [fx, 16.0 - tz, tx, 16.0 - fz]),
        face(&cube.faces.up, [fx, fz, tx, tz]),
        face(&cube.faces.north, [16.0 - tx, 16.0 - ty, 16.0 - fx, 16.0 - fy]),
        face(&cube.faces.south, [fx, 16.0 - ty, tx, 16.0 - fy]),
        face(&cube.faces.west, [fz, 16.0 - ty, tz, 16.0 - fy]),
        face(&cube.faces.east, [16.0 - tz, 16.0 - ty, 16.0 - fz, 16.0 - fy]),
    ];
    let rotation = cube.rotation.as_ref().map(|rotation| {
        let mut angles = [0.0; 3];
        match (&rotation.axis, rotation.angle) {
            (Some(axis), Some(angle)) => {
                let index = match axis {
                    azaleajs_assets::processed::model::Axis::X => 0,
                    azaleajs_assets::processed::model::Axis::Y => 1,
                    azaleajs_assets::processed::model::Axis::Z => 2,
                };
                angles[index] = (angle as f64).to_radians();
            }
            _ => {
                angles = [
                    rotation.x.unwrap_or(0.0) as f64,
                    rotation.y.unwrap_or(0.0) as f64,
                    rotation.z.unwrap_or(0.0) as f64,
                ]
                .map(f64::to_radians);
            }
        }
        ElementRotation {
            origin: [rotation.origin.x as f64, rotation.origin.y as f64, rotation.origin.z as f64],
            angles,
        }
    });
    PreparedElement { from, to, rotation, faces, shade: cube.shade }
}

/// The ray's entry into the element's box (in model units along `d`, which is 16 per block, so `t` is in blocks):
/// the distance, the face (down, up, north, south, west, east) and the point. A flat element (a cross plant's plane)
/// is entered through its flat side.
fn intersect(o: [f64; 3], d: [f64; 3], element: &PreparedElement) -> Option<(f64, usize, [f64; 3])> {
    let mut near = f64::NEG_INFINITY;
    let mut far = f64::INFINITY;
    let mut face = 0;
    for axis in 0..3 {
        let (lo, hi) = (element.from[axis].min(element.to[axis]), element.from[axis].max(element.to[axis]));
        if d[axis].abs() < 1e-12 {
            if o[axis] < lo || o[axis] > hi {
                return None;
            }
            continue;
        }
        let mut t1 = (lo - o[axis]) / d[axis];
        let mut t2 = (hi - o[axis]) / d[axis];
        // Entering through the low side faces the negative direction.
        let mut entering = [0, 1, 2][axis] * 2;
        if t1 > t2 {
            std::mem::swap(&mut t1, &mut t2);
            entering += 1;
        }
        if t1 > near {
            near = t1;
            face = entering;
        }
        far = far.min(t2);
        if near > far + 1e-9 {
            return None;
        }
    }
    if near < 0.0 {
        return None;
    }
    // entering: axis*2 (+1 when through the high side) -> down/up, north/south, west/east in that list.
    let index = match face {
        2 => 0, // y low: down
        3 => 1, // y high: up
        4 => 2, // z low: north
        5 => 3, // z high: south
        0 => 4, // x low: west
        _ => 5, // x high: east
    };
    let point = [o[0] + d[0] * near, o[1] + d[1] * near, o[2] + d[2] * near];
    Some((near, index, point))
}

/// Where on its texture a face was hit: the point's place on the face (as vanilla's default UVs lay a box face out)
/// mapped into the face's uv rectangle, turned by its rotation.
fn face_uv(face_index: usize, p: [f64; 3], element: &PreparedElement, face: &PreparedFace) -> (f32, f32) {
    let span = |axis: usize, value: f64| {
        let (lo, hi) = (element.from[axis].min(element.to[axis]), element.from[axis].max(element.to[axis]));
        if hi - lo < 1e-9 { 0.5 } else { ((value - lo) / (hi - lo)).clamp(0.0, 1.0) }
    };
    let (x, y, z) = (span(0, p[0]), span(1, p[1]), span(2, p[2]));
    // (fu, fv) from the face's top-left as it is seen from outside.
    let (fu, fv) = match face_index {
        0 => (x, 1.0 - z),
        1 => (x, z),
        2 => (1.0 - x, 1.0 - y),
        3 => (x, 1.0 - y),
        4 => (z, 1.0 - y),
        _ => (1.0 - z, 1.0 - y),
    };
    let (fu, fv) = match face.rotation {
        90 => (fv, 1.0 - fu),
        180 => (1.0 - fu, 1.0 - fv),
        270 => (1.0 - fv, fu),
        _ => (fu, fv),
    };
    let [u1, v1, u2, v2] = face.uv;
    (u1 + (u2 - u1) * fu as f32, v1 + (v2 - v1) * fv as f32)
}

/// A model-space face's normal turned into the world by the variant (x turns, then y turns): its axis and sign.
fn world_normal(face_index: usize, x_turns: u32, y_turns: u32) -> (usize, f64) {
    let mut n: [f64; 3] = match face_index {
        0 => [0.0, -1.0, 0.0],
        1 => [0.0, 1.0, 0.0],
        2 => [0.0, 0.0, -1.0],
        3 => [0.0, 0.0, 1.0],
        4 => [-1.0, 0.0, 0.0],
        _ => [1.0, 0.0, 0.0],
    };
    for _ in 0..x_turns {
        n = [n[0], n[2], -n[1]];
    }
    for _ in 0..y_turns {
        n = [-n[2], n[1], n[0]];
    }
    let axis = (0..3).max_by(|a, b| n[*a].abs().total_cmp(&n[*b].abs())).unwrap_or(1);
    (axis, n[axis].signum())
}

/// Where the screenshot's textures come from: the client assets (else the default cache, fetched on first use) and the
/// folder of resource packs laid over them. Set once by the CLI (mcp, drive).
static SOURCES: OnceLock<Mutex<(Option<PathBuf>, Option<PathBuf>)>> = OnceLock::new();
type Loaded = Option<Result<Arc<BlockTextures>, String>>;
static LOADED: OnceLock<Mutex<Loaded>> = OnceLock::new();

/// The assets folder to use, and the folder whose resource packs the screenshots lay over vanilla's textures.
pub fn set_sources(assets: Option<PathBuf>, packs: Option<PathBuf>) {
    *SOURCES.get_or_init(Default::default).lock() = (assets, packs);
    *LOADED.get_or_init(Default::default).lock() = None;
}

/// The textures, loaded on first use (fetching the client assets when they are not cached yet); the error when they
/// cannot be had (the screenshot then draws flat colours).
pub fn shared() -> Result<Arc<BlockTextures>, String> {
    let mut loaded = LOADED.get_or_init(Default::default).lock();
    if let Some(result) = loaded.as_ref() {
        return result.clone();
    }
    let (assets, packs_folder) = SOURCES.get_or_init(Default::default).lock().clone();
    let result = (|| -> Result<Arc<BlockTextures>> {
        let dir = match assets {
            Some(dir) => dir,
            None => azaleajs_assets::fetch(azaleajs_assets::MC_VERSION, &azaleajs_assets::default_assets_root())?,
        };
        let packs = packs_folder.as_deref().map(resource_packs).unwrap_or_default();
        Ok(Arc::new(BlockTextures::load(&dir, &packs)?))
    })()
    .map_err(|error| format!("{error:#}"));
    *loaded = Some(result.clone());
    result
}

#[cfg(test)]
mod tests {
    use super::*;
    use azalea::block::BlockState;
    use azalea::registry::builtin::BlockKind;

    fn assets() -> Option<PathBuf> {
        let root = azaleajs_assets::default_assets_root();
        azaleajs_assets::is_fetched(&root, azaleajs_assets::MC_VERSION)
            .then(|| azaleajs_assets::version_dir(&root, azaleajs_assets::MC_VERSION))
    }

    fn down(state: BlockState, textures: &BlockTextures, x: f64, z: f64) -> Option<Hit> {
        textures.hit(state, [0, 0, 0], [x, 3.0, z], [0.0, -1.0, 0.0])
    }

    // Blocks are drawn from their models and textures: a ray onto stone's top samples stone.png, grass is
    // tinted, a short-grass cross is cut out where its texture is clear, stairs have their step where the variant
    // turns it, and a resource pack's texture replaces vanilla's.
    #[test]
    fn rays_sample_block_textures_and_resource_packs() {
        let Some(dir) = assets() else {
            eprintln!("skipped: no client assets (azaleajs assets fetch)");
            return;
        };
        let textures = BlockTextures::load(&dir, &[]).unwrap();
        let stone = BlockState::from(BlockKind::Stone);
        let hit = down(stone, &textures, 0.5, 0.5).expect("stone's top");
        assert!((hit.distance - 2.0).abs() < 1e-6, "{}", hit.distance);
        assert_eq!((hit.normal_axis, hit.normal_sign), (1, 1.0));
        let png = image::open(dir.join("minecraft/textures/block/stone.png")).unwrap().to_rgba8();
        let pixel = png.get_pixel(8, 8);
        assert_eq!(hit.colour.map(|c| (c * 255.0).round() as u8), [pixel[0], pixel[1], pixel[2]]);

        let grass = down(BlockState::from(BlockKind::GrassBlock), &textures, 0.5, 0.5).expect("grass top");
        assert!(
            grass.colour[1] > grass.colour[0] && grass.colour[1] > grass.colour[2],
            "tinted green: {:?}",
            grass.colour
        );

        // Short grass: some columns are clear (cut out), some hit the plant.
        let plant = BlockState::from(BlockKind::ShortGrass);
        let hits = (0..16)
            .filter(|i| textures.hit(plant, [0, 0, 0], [*i as f64 / 16.0 + 0.03, 0.5, -1.0], [0.0, 0.0, 1.0]).is_some())
            .count();
        assert!(hits > 0 && hits < 16, "{hits} of 16 rays met the plant");

        // A bottom oak stair facing east has its step on the east half: a ray down on the west half meets the slab at
        // y 0.5 (2.5 down from 3), on the east half the step's top (2.0).
        let stairs = azalea::block::BlockStates::from(BlockKind::OakStairs)
            .set
            .into_iter()
            .find(|state| {
                let block = state.to_trait();
                block.get_property("facing") == Some("east")
                    && block.get_property("half") == Some("bottom")
                    && block.get_property("shape") == Some("straight")
            })
            .unwrap();
        assert!((down(stairs, &textures, 0.25, 0.5).unwrap().distance - 2.5).abs() < 1e-6);
        assert!((down(stairs, &textures, 0.75, 0.5).unwrap().distance - 2.0).abs() < 1e-6);
        let south = azalea::block::BlockStates::from(BlockKind::OakStairs)
            .set
            .into_iter()
            .find(|state| {
                let block = state.to_trait();
                block.get_property("facing") == Some("south")
                    && block.get_property("half") == Some("bottom")
                    && block.get_property("shape") == Some("straight")
            })
            .unwrap();
        assert!((down(south, &textures, 0.5, 0.75).unwrap().distance - 2.0).abs() < 1e-6, "y 90 turns the step south");
        assert!((down(south, &textures, 0.5, 0.25).unwrap().distance - 2.5).abs() < 1e-6);

        // An unpacked pack (assets/minecraft/...) retextures stone.
        let pack = std::env::current_dir().unwrap().join("../../run/test-resource-pack");
        let _ = std::fs::remove_dir_all(&pack);
        let folder = pack.join("assets/minecraft/textures/block");
        std::fs::create_dir_all(&folder).unwrap();
        RgbaImage::from_pixel(16, 16, image::Rgba([255, 0, 0, 255])).save(folder.join("stone.png")).unwrap();
        let packs = resource_packs(&pack);
        assert_eq!(packs, std::slice::from_ref(&pack));
        let packed = BlockTextures::load(&dir, &packs).unwrap();
        assert_eq!(packed.packs, packs);
        assert_eq!(down(stone, &packed, 0.5, 0.5).unwrap().colour, [1.0, 0.0, 0.0]);
        std::fs::remove_dir_all(&pack).unwrap();
    }

    #[test]
    fn variant_turns_carry_face_normals() {
        // observer facing down: x 90 turns its north face (front) to face down.
        assert_eq!(world_normal(2, 1, 0), (1, -1.0));
        // stairs facing south: y 90 turns east to south.
        assert_eq!(world_normal(5, 0, 1), (2, 1.0));
        assert_eq!(world_normal(1, 0, 3), (1, 1.0));
    }
}
