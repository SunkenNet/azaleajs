//! What a bot sees, drawn on the CPU from the blocks and entities its client knows: one ray per pixel through the
//! voxel grid (no GPU), each block drawn from its model and textures (textures.rs: the vanilla client assets with the
//! resource packs laid over), with face shading and distance fog. Project display text against the
//! voxel depths. Players use cached profile skins and other entities use boxes. Without cached client
//! assets or a network connection the blocks fall back to flat colours and text is unavailable.
mod display;
pub(crate) mod font;
mod player;
mod terrain;

use std::collections::HashMap;
use std::io::Cursor;

use anyhow::{Result, anyhow};
use azalea::Client;
use azalea::Vec3;
use azalea::block::{BlockState, BlockTrait};
use azalea::entity::{EntityKindComponent, Position, dimensions::EntityDimensions};
use azalea::world::WorldName;
use display::Camera;
use image::{ImageBuffer, Rgb};
use serde_json::{Value, json};

use crate::classify;

const SKY: [f32; 3] = [0.53, 0.71, 0.96];

fn colour_of(name: &str) -> Option<[f32; 3]> {
    let exact: &[(&str, [f32; 3])] = &[
        ("grass_block", [0.36, 0.62, 0.23]),
        ("dirt", [0.53, 0.38, 0.26]),
        ("coarse_dirt", [0.47, 0.33, 0.23]),
        ("podzol", [0.40, 0.28, 0.16]),
        ("sand", [0.86, 0.81, 0.62]),
        ("red_sand", [0.75, 0.40, 0.15]),
        ("gravel", [0.52, 0.50, 0.49]),
        ("stone", [0.49, 0.49, 0.49]),
        ("cobblestone", [0.45, 0.45, 0.45]),
        ("deepslate", [0.30, 0.30, 0.32]),
        ("bedrock", [0.20, 0.20, 0.20]),
        ("water", [0.20, 0.35, 0.80]),
        ("lava", [0.90, 0.40, 0.05]),
        ("snow", [0.95, 0.97, 0.98]),
        ("snow_block", [0.95, 0.97, 0.98]),
        ("ice", [0.60, 0.75, 0.95]),
        ("clay", [0.62, 0.64, 0.70]),
        ("mud", [0.24, 0.22, 0.24]),
        ("short_grass", [0.40, 0.65, 0.25]),
        ("tall_grass", [0.40, 0.65, 0.25]),
        ("fern", [0.35, 0.60, 0.25]),
        ("glass", [0.75, 0.85, 0.90]),
        ("obsidian", [0.08, 0.06, 0.12]),
        ("netherrack", [0.45, 0.17, 0.17]),
        ("end_stone", [0.86, 0.87, 0.62]),
        ("andesite", [0.53, 0.53, 0.53]),
        ("diorite", [0.75, 0.75, 0.75]),
        ("granite", [0.58, 0.41, 0.34]),
        ("tuff", [0.42, 0.43, 0.39]),
        ("calcite", [0.86, 0.87, 0.85]),
        ("terracotta", [0.60, 0.37, 0.27]),
        ("moss_block", [0.35, 0.43, 0.18]),
        ("vine", [0.25, 0.50, 0.15]),
    ];
    for (key, colour) in exact {
        if *key == name {
            return Some(*colour);
        }
    }
    let partial: &[(&str, [f32; 3])] = &[
        ("leaves", [0.22, 0.50, 0.15]),
        ("log", [0.42, 0.32, 0.20]),
        ("wood", [0.42, 0.32, 0.20]),
        ("stem", [0.45, 0.25, 0.35]),
        ("planks", [0.66, 0.53, 0.33]),
        ("ore", [0.55, 0.52, 0.47]),
        ("wool", [0.85, 0.85, 0.85]),
        ("concrete", [0.6, 0.6, 0.6]),
        ("brick", [0.60, 0.33, 0.27]),
        ("flower", [0.85, 0.30, 0.40]),
        ("tulip", [0.90, 0.40, 0.30]),
        ("glass", [0.75, 0.85, 0.90]),
        ("sandstone", [0.85, 0.79, 0.58]),
        ("copper", [0.75, 0.45, 0.30]),
        ("slab", [0.55, 0.55, 0.55]),
        ("stairs", [0.55, 0.55, 0.55]),
        ("wall", [0.50, 0.50, 0.50]),
        ("fence", [0.60, 0.48, 0.30]),
        ("door", [0.60, 0.48, 0.30]),
        ("chest", [0.65, 0.47, 0.20]),
        ("mushroom", [0.75, 0.25, 0.20]),
    ];
    for (key, colour) in partial {
        if name.contains(key) {
            return Some(*colour);
        }
    }
    None
}

fn hashed_colour(name: &str) -> [f32; 3] {
    let mut hash: u32 = 2_166_136_261;
    for byte in name.bytes() {
        hash = (hash ^ byte as u32).wrapping_mul(16_777_619);
    }
    [
        0.35 + ((hash & 0xff) as f32 / 255.0) * 0.4,
        0.35 + (((hash >> 8) & 0xff) as f32 / 255.0) * 0.4,
        0.35 + (((hash >> 16) & 0xff) as f32 / 255.0) * 0.4,
    ]
}

struct EntityBox {
    min: Vec3,
    max: Vec3,
    colour: [f32; 3],
}

fn ray_box(origin: Vec3, direction: Vec3, min: Vec3, max: Vec3) -> Option<(f64, usize)> {
    let mut near = f64::NEG_INFINITY;
    let mut far = f64::INFINITY;
    let mut axis = 0;
    for index in 0..3 {
        let (o, d, lo, hi) = match index {
            0 => (origin.x, direction.x, min.x, max.x),
            1 => (origin.y, direction.y, min.y, max.y),
            _ => (origin.z, direction.z, min.z, max.z),
        };
        if d.abs() < 1e-12 {
            if o < lo || o > hi {
                return None;
            }
            continue;
        }
        let mut t1 = (lo - o) / d;
        let mut t2 = (hi - o) / d;
        if t1 > t2 {
            std::mem::swap(&mut t1, &mut t2);
        }
        if t1 > near {
            near = t1;
            axis = index;
        }
        far = far.min(t2);
        if near > far {
            return None;
        }
    }
    if near < 0.0 { None } else { Some((near, axis)) }
}

/// A screenshot: the PNG, and how its blocks were drawn.
pub struct Shot {
    pub png: Vec<u8>,
    pub review: Value,
    /// The block textures were drawn (else flat colours, and why in `note`).
    pub textured: bool,
    pub note: Option<String>,
    /// The workspace resource packs laid over vanilla's textures.
    pub packs: Vec<std::path::PathBuf>,
}

/// A PNG of what the bot sees: `width` x `height`, horizontal field of view in degrees, up to `reach` blocks.
pub fn screenshot(client: &Client, width: u32, height: u32, fov_degrees: f64, reach: f64) -> Result<Shot> {
    capture(client, width, height, fov_degrees, reach, &Value::Null)
}

pub(crate) fn capture(
    client: &Client,
    width: u32,
    height: u32,
    fov_degrees: f64,
    reach: f64,
    hud: &Value,
) -> Result<Shot> {
    anyhow::ensure!(
        width > 0 && width <= 1920 && height > 0 && height <= 1080 && fov_degrees.is_finite() && reach.is_finite(),
        "invalid screenshot dimensions or camera"
    );
    let reach = reach.clamp(1., 512.);
    let fov_degrees = fov_degrees.clamp(1., 179.9);
    let textures = crate::textures::shared();
    let me = client.entity;
    let eye = client.entity().eye_position().map_err(|error| anyhow!("{error}"))?;
    let look = client.direction().map_err(|error| anyhow!("{error}"))?;
    let yaw = (look.y_rot() as f64).to_radians();
    let pitch = (look.x_rot() as f64).to_radians();
    let cam = Camera::new(display::vec(eye), yaw, pitch, width, fov_degrees);
    let mut labels = Vec::new();
    let mut players = Vec::new();
    let mut profiles = Vec::new();
    let mut boxes = Vec::new();
    {
        let mut ecs = client.ecs.write();
        let my_world = ecs.get::<WorldName>(me).cloned();
        let mut query = ecs.query::<(
            azalea::ecs::entity::Entity,
            &Position,
            &EntityKindComponent,
            &WorldName,
            Option<&EntityDimensions>,
        )>();
        for (entity, position, kind, world_name, dimensions) in query.iter(&ecs) {
            if entity == me || Some(world_name) != my_world.as_ref() || position.distance_to(eye) > reach {
                continue;
            }
            let e = ecs.entity(entity);
            if e.get::<azalea::entity::LoadedBy>().is_some_and(|by| !by.0.contains(&me))
                || e.get::<azalea::entity::metadata::Invisible>().is_some_and(|i| i.0)
            {
                continue;
            }
            if e.contains::<azalea::entity::metadata::Text>() {
                if let Some(label) = display::Label::read(e, display::vec(**position), &cam) {
                    labels.push(label)
                }
                continue;
            }
            let dimensions = dimensions.cloned().unwrap_or(EntityDimensions::new(0.6, 1.8));
            let half = dimensions.width as f64 / 2.0;
            let name = kind.0.to_string();
            if name == "player" || name == "minecraft:player" {
                let look = e.get::<azalea::entity::LookDirection>().copied().unwrap_or_default();
                profiles.push(
                    e.get::<azalea_client::player::GameProfileComponent>()
                        .and_then(|p| p.properties.map.get("textures"))
                        .and_then(|property| player::texture_hash(&property.value)),
                );
                let mut player = player::Player::new(display::vec(**position), look, display::vec(eye));
                player.layers = e.get::<azalea::entity::metadata::PlayerModeCustomisation>().map_or(0, |parts| parts.0);
                player.glowing = e.get::<azalea::entity::metadata::CurrentlyGlowing>().is_some_and(|flag| flag.0);
                players.push(player);
                continue;
            }
            if half <= 0. || dimensions.height <= 0. || name.ends_with("interaction") {
                continue;
            }
            let colour = match classify::entity_category(&name) {
                "player" => [0.20, 0.35, 0.85],
                "hostile" => [0.80, 0.15, 0.15],
                "animal" => [0.95, 0.75, 0.35],
                "object" => [0.85, 0.85, 0.30],
                _ => [0.70, 0.40, 0.80],
            };
            boxes.push(EntityBox {
                min: Vec3::new(position.x - half, position.y, position.z - half),
                max: Vec3::new(position.x + half, position.y + dimensions.height as f64, position.z + half),
                colour,
            });
        }
    }

    // Read local files only after dropping the ECS lock.
    let dir = std::env::var_os("AZALEAJS_SKIN_CACHE")
        .map(std::path::PathBuf::from)
        .unwrap_or_else(|| azaleajs_assets::fetch::cache_dir().join("skins"));
    for (player, hash) in players.iter_mut().zip(&profiles) {
        player.skin = hash.as_ref().and_then(|h| player::load_skin(&dir, h));
    }
    let loaded_skins = players.iter().filter(|p| p.skin.is_some()).count();
    let world = client.world().map_err(|error| anyhow!("{error}"))?;
    let min_y = world.read().chunks.min_y();
    let partial = client.partial_world().map_err(|e| anyhow!("{e}"))?;
    let mut world = terrain::Terrain::capture(&partial.read().chunks, min_y, eye, reach);
    world.inspect();
    let mut depths = vec![f64::INFINITY; (width * height) as usize];
    let mut palette: HashMap<u16, Option<[f32; 3]>> = HashMap::new();
    let mut colour_for = |state: BlockState| -> Option<[f32; 3]> {
        *palette.entry(state.id()).or_insert_with(|| {
            if state.is_air() {
                return None;
            }
            let block: &dyn BlockTrait = state.to_trait();
            let name = block.id();
            if name == "cave_air"
                || name == "void_air"
                || name == "light"
                || name == "barrier"
                || name == "structure_void"
            {
                return None;
            }
            Some(colour_of(name).unwrap_or_else(|| hashed_colour(name)))
        })
    };

    let aspect = height as f64 / width as f64;
    let half_width = (fov_degrees.to_radians() / 2.0).tan();
    let half_height = half_width * aspect;
    let mut image: ImageBuffer<Rgb<u8>, Vec<u8>> = ImageBuffer::new(width, height);
    // Vanilla outlines are visible even behind solid geometry. Keep their silhouette
    // separate from the depth test used for the actual player texture.
    let glowing = players.iter().filter(|p| p.glowing).count();
    let mut mask = if glowing == 0 { Vec::new() } else { vec![false; depths.len()] };
    for py in 0..height {
        for px in 0..width {
            let sx = ((px as f64 + 0.5) / width as f64 * 2.0 - 1.0) * half_width;
            let sy = (1.0 - (py as f64 + 0.5) / height as f64 * 2.0) * half_height;
            let raw = cam.forward + cam.right * sx + cam.up * sy;
            let length = raw.length();
            let ray = raw / length;
            let direction = Vec3::new(ray.x, ray.y, ray.z);

            // Voxel traversal (Amanatides & Woo).
            let mut cell = [eye.x.floor() as i32, eye.y.floor() as i32, eye.z.floor() as i32];
            let dir = [direction.x, direction.y, direction.z];
            let origin = [eye.x, eye.y, eye.z];
            let mut step = [0i32; 3];
            let mut next = [f64::INFINITY; 3];
            let mut delta = [f64::INFINITY; 3];
            for axis in 0..3 {
                if dir[axis] > 0.0 {
                    step[axis] = 1;
                    next[axis] = ((cell[axis] as f64 + 1.0) - origin[axis]) / dir[axis];
                    delta[axis] = 1.0 / dir[axis];
                } else if dir[axis] < 0.0 {
                    step[axis] = -1;
                    next[axis] = (origin[axis] - cell[axis] as f64) / -dir[axis];
                    delta[axis] = 1.0 / -dir[axis];
                }
            }
            let mut hit: Option<(f64, usize, [f32; 3])> = None;
            let mut distance = 0.0;
            let mut face_axis = 1;
            while distance <= reach {
                let state = world.block(cell);
                match (&textures, state) {
                    (Ok(textures), Some(state)) if !state.is_air() => {
                        if let Some(found) = textures.hit(state, cell, origin, dir) {
                            // Vanilla's face shading: top 1, bottom 0.5, north/south 0.8, east/west 0.6.
                            let shade = match (found.shade, found.normal_axis, found.normal_sign > 0.0) {
                                (false, _, _) | (true, 1, true) => 1.0,
                                (true, 1, false) => 0.5,
                                (true, 2, _) => 0.8,
                                _ => 0.6,
                            };
                            hit = Some((found.distance, usize::MAX, found.colour.map(|c| c * shade)));
                            break;
                        }
                    }
                    (Err(_), Some(state)) => {
                        if let Some(colour) = colour_for(state) {
                            hit = Some((distance, face_axis, colour));
                            break;
                        }
                    }
                    _ => {}
                }
                let axis = if next[0] < next[1] && next[0] < next[2] {
                    0
                } else if next[1] < next[2] {
                    1
                } else {
                    2
                };
                distance = next[axis];
                next[axis] += delta[axis];
                cell[axis] += step[axis];
                face_axis = axis;
            }
            for entity in &boxes {
                if let Some((t, axis)) = ray_box(eye, direction, entity.min, entity.max)
                    && hit.is_none_or(|(d, _, _)| t < d)
                {
                    hit = Some((t, axis, entity.colour));
                }
            }
            for player in &players {
                if let Some((t, axis, colour)) = player.hit(ray, textures.as_ref().ok().and_then(|t| t.skin.as_ref())) {
                    if player.glowing {
                        mask[(py * width + px) as usize] = true;
                    }
                    if hit.is_none_or(|(d, _, _)| t < d) {
                        hit = Some((t, axis, colour));
                    }
                }
            }
            let colour = match hit {
                Some((t, axis, base)) => {
                    depths[(py * width + px) as usize] = t / length;
                    let shade = match axis {
                        // Already shaded by its face (a textured block).
                        usize::MAX => 1.0,
                        1 => {
                            if direction.y < 0.0 {
                                1.0
                            } else {
                                0.55
                            }
                        }
                        0 => 0.8,
                        _ => 0.68,
                    };
                    let fog = ((t / reach).powi(2)).min(1.0) as f32;
                    [
                        base[0] * shade * (1.0 - fog) + SKY[0] * fog,
                        base[1] * shade * (1.0 - fog) + SKY[1] * fog,
                        base[2] * shade * (1.0 - fog) + SKY[2] * fog,
                    ]
                }
                None => {
                    let horizon = (direction.y.max(0.0) as f32).min(1.0);
                    [SKY[0] * (1.0 - 0.3 * horizon), SKY[1] * (1.0 - 0.2 * horizon), SKY[2]]
                }
            };
            image.put_pixel(
                px,
                py,
                Rgb([(colour[0] * 255.0) as u8, (colour[1] * 255.0) as u8, (colour[2] * 255.0) as u8]),
            );
        }
    }
    if glowing > 0 {
        outline(&mut image, &mask);
    }
    let font = textures.as_ref().ok().map(|t| &t.font).filter(|f| f.available());
    let mut displays = Vec::new();
    let mut regions = Vec::new();
    let mut tab_gap = None;
    if let Some(font) = font {
        displays = display::draw(&cam, &mut labels, font, &mut image, &depths);
        let roster =
            player::roster(client, &hud["tab"]["players"], &dir, textures.as_ref().ok().and_then(|t| t.skin.as_ref()));
        (regions, tab_gap) = display::hud(&mut image, font, hud, &roster);
    }
    let review = json!({"reach":reach,"horizontalFov":fov_degrees,"loadedColumns":world.loaded,
        "nearestMissingColumnChebyshevChunks":world.nearest_missing,
        "tabBossGapPixels":tab_gap,"potentialOverlaps":display::overlaps(&displays,&regions),"solidLeafPlanes":world.planes,"inspectSectionOrigins":world.samples,
        "bitmapFont":font.is_some(),"nearbyTextDisplays":labels.len(),"onScreen":displays,
        "glowingPlayers":glowing,"defaultSkinPlayers":players.len()-loaded_skins,"cachedSkinPlayers":loaded_skins,
        "outerSkinPlayers":players.iter().filter(|p| p.skin.is_some() && p.layers & 0x7e == 0x7e).count(),
        "profileSkinPlayers":profiles.iter().flatten().count()});
    let mut bytes = Vec::new();
    image.write_to(&mut Cursor::new(&mut bytes), image::ImageFormat::Png)?;
    Ok(match textures {
        Ok(textures) => Shot { review, png: bytes, textured: true, note: None, packs: textures.packs.clone() },
        Err(error) => Shot {
            review,
            png: bytes,
            textured: false,
            note: Some(format!("flat colours: no block textures ({error})")),
            packs: Vec::new(),
        },
    })
}

/// One screen pixel around the opaque silhouette, using the default Java outline colour.
fn outline(image: &mut image::RgbImage, mask: &[bool]) {
    let (w, h) = image.dimensions();
    for (x, y, pixel) in image.enumerate_pixels_mut() {
        let i = (y * w + x) as usize;
        if !mask[i]
            && ((x > 0 && mask[i - 1])
                || (x + 1 < w && mask[i + 1])
                || (y > 0 && mask[i - w as usize])
                || (y + 1 < h && mask[i + w as usize]))
        {
            *pixel = Rgb([255; 3]);
        }
    }
}
