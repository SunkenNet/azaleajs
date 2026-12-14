//! Standing players. Resolve the profile's texture hash against a local cache, with
//! no network calls or server-selected filesystem paths.
use azalea::entity::LookDirection;
use base64::{Engine, engine::general_purpose::STANDARD};
use glam::{DQuat, DVec3 as V};
use image::RgbaImage;
use std::collections::HashMap;
use std::path::Path;

pub(super) fn texture_hash(value: &str) -> Option<String> {
    let data: serde_json::Value = serde_json::from_slice(&STANDARD.decode(value).ok()?).ok()?;
    let skin = &data["textures"]["SKIN"];
    // Only wide player geometry is supported here.
    if skin["metadata"]["model"] == "slim" {
        return None;
    }
    let url = skin["url"].as_str()?;
    let hash = url
        .strip_prefix("https://textures.minecraft.net/texture/")
        .or_else(|| url.strip_prefix("http://textures.minecraft.net/texture/"))?;
    ((56..=64).contains(&hash.len()) && hash.bytes().all(|c| c.is_ascii_hexdigit())).then(|| hash.to_owned())
}

pub(super) fn load_skin(dir: &Path, hash: &str) -> Option<RgbaImage> {
    let image = image::open(dir.join(format!("{hash}.png"))).ok()?;
    (image.width() == 64 && image.height() == 64).then(|| image.into_rgba8())
}

pub(super) struct RosterEntry {
    pub face: Option<RgbaImage>,
    pub name: Option<azalea_chat::FormattedText>,
}

// Resolve only listed rows. Drop the tab list guard before opening any
// cached files, and use the client default for profiles without a skin.
pub(super) fn roster(
    client: &azalea::Client,
    rows: &serde_json::Value,
    dir: &Path,
    fallback: Option<&RgbaImage>,
) -> HashMap<String, RosterEntry> {
    let mut out = HashMap::new();
    let Some(rows) = rows.as_array() else { return out };
    let Ok(list) = client.tab_list() else { return out };
    let wanted = rows.iter().take(80).filter_map(|row| row["name"].as_str()).collect::<std::collections::HashSet<_>>();
    let profiles = list
        .values()
        .filter(|info| wanted.contains(info.profile.name.as_str()))
        .map(|info| {
            let hash = info.profile.properties.map.get("textures").and_then(|property| texture_hash(&property.value));
            (info.profile.name.clone(), hash, info.display_name.as_deref().cloned())
        })
        .collect::<Vec<_>>();
    drop(list);
    for (key, hash, name) in profiles {
        let skin = hash.and_then(|h| load_skin(dir, &h));
        let face = skin.as_ref().or(fallback).filter(|s| s.width() >= 48 && s.height() >= 16).map(|s| {
            let mut base = image::imageops::crop_imm(s, 8, 8, 8, 8).to_image();
            let hat = image::imageops::crop_imm(s, 40, 8, 8, 8).to_image();
            image::imageops::overlay(&mut base, &hat, 0, 0);
            base
        });
        out.insert(key, RosterEntry { face, name });
    }
    out
}

pub(super) struct Player {
    local_eye: V,
    inverse: DQuat,
    pub skin: Option<RgbaImage>,
    pub layers: u8,
    pub glowing: bool,
}

impl Player {
    pub fn new(pos: V, look: LookDirection, eye: V) -> Self {
        let inverse = DQuat::from_rotation_y(f64::from(look.y_rot()).to_radians());
        Self { local_eye: inverse * (eye - pos) * 16., inverse, skin: None, layers: 0, glowing: false }
    }

    pub fn hit(&self, ray: V, skin: Option<&RgbaImage>) -> Option<(f64, usize, [f32; 3])> {
        let skin = self.skin.as_ref().or(skin);
        let d = self.inverse * ray;
        let o = self.local_eye;
        let inv = V::ONE / d;
        let bounds = |lo: V, hi: V| {
            let a = (lo - o) * inv;
            let b = (hi - o) * inv;
            let near = a.min(b);
            let t = near.max_element();
            (t >= 0. && t <= a.max(b).min_element()).then_some((t, near.max_position()))
        };
        bounds(V::new(-8.25, -0.25, -4.5), V::new(8.25, 32.5, 4.5))?;
        let mut best = None;
        // Min corner, dimensions in skin pixels and UV origin of each unfolded cuboid.
        for (x, y, z, w, h, l, u, v, outer_u, outer_v, mask) in [
            (-4, 24, -4, 8, 8, 8, 0, 0, 32, 0, 0x40),
            (-4, 12, -2, 8, 12, 4, 16, 16, 16, 32, 0x02),
            (-8, 12, -2, 4, 12, 4, 40, 16, 40, 32, 0x08),
            (4, 12, -2, 4, 12, 4, 32, 48, 48, 48, 0x04),
            (-4, 0, -2, 4, 12, 4, 0, 16, 0, 32, 0x20),
            (0, 0, -2, 4, 12, 4, 16, 48, 0, 48, 0x10),
        ] {
            let lo = V::new(x as f64, y as f64, z as f64);
            let size = V::new(w as f64, h as f64, l as f64);
            let pad = if y == 24 { 0.5 } else { 0.25 };
            for (outer, u, v, delta) in [(true, outer_u, outer_v, pad), (false, u, v, 0.)] {
                if outer && (self.layers & mask == 0 || skin.is_none()) {
                    continue;
                }
                let hi = lo + size + V::splat(delta);
                let lo = lo - V::splat(delta);
                let Some((t, axis)) = bounds(lo, hi) else { continue };
                if best.is_some_and(|(old, _, _)| old <= t / 16.) {
                    continue;
                }
                let p = ((o + d * t - lo) * size / (hi - lo)).floor().clamp(V::ZERO, size - V::ONE);
                let (a, b, c) = (p.x as u32, p.y as u32, p.z as u32);
                let (s, r) = match (axis, d[axis] < 0.) {
                    (2, true) => (l + a, l + h - 1 - b),
                    (2, false) => (2 * l + 2 * w - 1 - a, l + h - 1 - b),
                    (0, true) => (2 * l + w - 1 - c, l + h - 1 - b),
                    (0, false) => (c, l + h - 1 - b),
                    (1, true) => (l + a, c),
                    _ => (l + w + a, l - 1 - c),
                };
                let pixel = skin.and_then(|i| i.get_pixel_checked(u + s, v + r));
                if outer && pixel.is_none_or(|p| p[3] < 128) {
                    continue;
                }
                let colour = pixel.map(|px| [px[0], px[1], px[2]].map(|c| c as f32 / 255.)).unwrap_or(if y == 24 {
                    [0.7, 0.45, 0.32]
                } else {
                    [0.2, 0.45, 0.75]
                });
                best = Some((t / 16., axis, colour));
            }
        }
        best
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn profile_hash_accepts_only_texture_ids() {
        let id = "b".repeat(64);
        let read = |url: String| {
            texture_hash(&STANDARD.encode(serde_json::json!({"textures":{"SKIN":{"url":url}}}).to_string()))
        };
        assert_eq!(read(format!("https://textures.minecraft.net/texture/{id}")), Some(id.clone()));
        assert_eq!(read(format!("https://textures.minecraft.net/texture/../{id}")), None);
        assert_eq!(read(format!("https://example.org/texture/{id}")), None);
    }

    #[test]
    fn outer_pixels_show_only_where_opaque() {
        let mut skin = RgbaImage::from_pixel(64, 64, image::Rgba([0, 0, 0, 0]));
        let mut player = Player::new(V::ZERO, LookDirection::new(0., 0.), V::new(0.01, 1.75, 3.));
        let before = player.hit(-V::Z, Some(&skin)).unwrap();
        for x in 40..48 {
            for y in 8..16 {
                skin.put_pixel(x, y, image::Rgba([255, 0, 0, 255]));
            }
        }
        assert_eq!(player.hit(-V::Z, Some(&skin)).unwrap(), before);
        player.layers = 0x40;
        let after = player.hit(-V::Z, Some(&skin)).unwrap();
        assert!(after.0 < before.0);
        assert_eq!(after.2, [1., 0., 0.]);
    }

    #[test]
    fn facing_selects_the_front_or_back_of_the_head() {
        let skin = RgbaImage::from_fn(64, 64, |x, _| image::Rgba([x as u8, 0, 0, if x < 32 { 255 } else { 0 }]));
        let eye = V::new(0.01, 1.75, 3.);
        let sample = |yaw| {
            let player = Player::new(V::ZERO, LookDirection::new(yaw, 0.), eye);
            let (_, _, colour) = player.hit(-V::Z, Some(&skin)).unwrap();
            (colour[0] * 255.) as u8
        };
        assert_eq!(sample(0.), 12);
        assert!((24..32).contains(&sample(180.)));
    }
}
