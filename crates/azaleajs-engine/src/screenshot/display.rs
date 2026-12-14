//! Project text displays with the same camera and depth buffer as the voxel pass.
use super::font::{self, Font, Letter};
use azalea::entity::{LookDirection, Quaternion, metadata as m};
use glam::{DQuat, DVec3 as V};
use image::{RgbImage, RgbaImage};
use serde_json::{Value, json};

pub(super) fn vec(p: azalea::Vec3) -> V {
    V::new(p.x, p.y, p.z)
}
fn rotation(q: &Quaternion) -> DQuat {
    let r = DQuat::from_xyzw(q.x.into(), q.y.into(), q.z.into(), q.w.into());
    if r.is_finite() && r.length_squared() > 1e-10 { r.normalize() } else { DQuat::IDENTITY }
}

pub(super) struct Camera {
    eye: V,
    yaw: f64,
    pitch: f64,
    pub forward: V,
    pub right: V,
    pub up: V,
    focal: f64,
}

impl Camera {
    pub fn new(eye: V, yaw: f64, pitch: f64, width: u32, fov: f64) -> Self {
        let forward = V::new(-yaw.sin() * pitch.cos(), -pitch.sin(), yaw.cos() * pitch.cos());
        let right = V::new(-yaw.cos(), 0., -yaw.sin());
        let up = right.cross(forward);
        Self { eye, yaw, pitch, forward, right, up, focal: width as f64 * 0.5 / (fov.to_radians() * 0.5).tan() }
    }
    // Homogeneous screen coordinates, with positive depth in front of the eye.
    fn project(&self, p: V, w: f64, h: f64) -> V {
        let d = p - self.eye;
        let z = d.dot(self.forward);
        V::new(w * 0.5 * z + self.focal * d.dot(self.right), h * 0.5 * z - self.focal * d.dot(self.up), z)
    }
}

pub(super) struct Label {
    anchor: V,
    right: V,
    up: V,
    text: Vec<Letter>,
    name: String,
    flags: u8,
    bg: u32,
    alpha: u8,
    limit: i32,
}

impl Label {
    pub fn read(e: bevy_ecs::world::EntityRef<'_>, pos: V, cam: &Camera) -> Option<Self> {
        let text = &e.get::<m::Text>()?.0;
        if pos.distance(cam.eye) > 64. * f64::from(e.get::<m::ViewRange>()?.0) {
            return None;
        }
        let flags = e.get::<m::StyleFlags>()?.0;
        let bg = if flags & 4 != 0 { 0x40000000 } else { e.get::<m::BackgroundColor>()?.0 as u32 };
        let alpha = e.get::<m::TextOpacity>()?.0;
        let t = &e.get::<m::Translation>()?.0;
        let s = &e.get::<m::Scale>()?.0;
        let scale = V::new(s.x.into(), s.y.into(), s.z.into());
        let look = e.get::<LookDirection>().copied().unwrap_or_default();
        let billboard = e.get::<m::BillboardRenderConstraints>()?.0;
        let yaw =
            if billboard & 1 != 0 { cam.yaw + std::f64::consts::PI } else { f64::from(look.y_rot()).to_radians() };
        let pitch = if billboard & 2 != 0 { -cam.pitch } else { f64::from(look.x_rot()).to_radians() };
        let facing = DQuat::from_rotation_y(-yaw) * DQuat::from_rotation_x(pitch);
        let left = facing * rotation(&e.get::<m::LeftRotation>()?.0);
        let right = rotation(&e.get::<m::RightRotation>()?.0);
        let axis = |v| left * (scale * (right * v)) * 0.025;
        let anchor = pos + facing * V::new(t.x.into(), t.y.into(), t.z.into());
        let name = text.to_string().chars().take(96).collect::<String>();
        if name.trim().is_empty() || alpha == 0 {
            return None;
        }
        Some(Self {
            anchor,
            right: axis(V::X),
            up: axis(V::Y),
            text: font::styled(text),
            name,
            flags,
            bg,
            alpha,
            limit: e.get::<m::LineWidth>()?.0,
        })
    }
}

fn blend(dst: &mut image::Rgb<u8>, src: image::Rgba<u8>) {
    let alpha = u32::from(src[3]);
    for i in 0..3 {
        dst[i] = ((u32::from(src[i]) * alpha + u32::from(dst[i]) * (255 - alpha) + 127) / 255) as u8;
    }
}

pub(super) fn draw(cam: &Camera, labels: &mut [Label], font: &Font, img: &mut RgbImage, depth: &[f64]) -> Vec<Value> {
    labels.sort_by(|a, b| b.anchor.distance_squared(cam.eye).total_cmp(&a.anchor.distance_squared(cam.eye)));
    let mut report = Vec::new();
    let (w, h) = (f64::from(img.width()), f64::from(img.height()));
    for label in labels {
        let tile = font.raster(&label.text, label.limit, label.flags, label.bg, label.alpha);
        let (tw, th) = (tile.width() as f64, tile.height() as f64);
        let origin = label.anchor - label.right * tw * 0.5 + label.up * th;
        let a = cam.project(origin, w, h);
        let u = cam.project(origin + label.right, w, h) - a;
        let v = cam.project(origin - label.up, w, h) - a;
        let mut corners = [a, a + u * tw, a + v * th, a + u * tw + v * th];
        if corners.iter().any(|p| !p.is_finite() || p.z < 0.01) {
            continue;
        }
        for p in &mut corners {
            *p /= p.z
        }
        let lo = corners.iter().copied().fold(V::MAX, V::min).floor();
        let hi = corners.iter().copied().fold(V::MIN, V::max).ceil();
        if hi.x <= 0. || hi.y <= 0. || lo.x >= w || lo.y >= h {
            continue;
        }
        // Inverse perspective mapping also handles a fixed board seen at an oblique angle.
        let plane = glam::DMat3::from_cols(u, v, a);
        if plane.determinant().abs() < 1e-10 {
            continue;
        }
        let inverse = plane.inverse();
        let (mut pixels, mut visible) = (0, 0);
        for y in lo.y as u32..(hi.y.min(h) as u32) {
            for x in lo.x as u32..(hi.x.min(w) as u32) {
                let uv = inverse * V::new(x as f64 + 0.5, y as f64 + 0.5, 1.);
                if uv.z <= 0. || uv.x < 0. || uv.y < 0. {
                    continue;
                }
                let Some(px) = tile.get_pixel_checked((uv.x / uv.z) as u32, (uv.y / uv.z) as u32) else { continue };
                if px[3] == 0 {
                    continue;
                }
                pixels += 1;
                if label.flags & 2 == 0 && 1. / uv.z > depth[(y * img.width() + x) as usize] + 0.001 {
                    continue;
                }
                visible += 1;
                blend(img.get_pixel_mut(x, y), *px)
            }
        }
        if report.len() < 64 {
            report.push(json!({"text":label.name,"bounds":[lo.x as i32,lo.y as i32,hi.x as i32,hi.y as i32],
                "clipped":lo.x<0.||lo.y<0.||hi.x>w||hi.y>h,"sampled":pixels,"visible":visible}));
        }
    }
    report
}

fn blit(img: &mut RgbImage, tile: &RgbaImage, x: i32, y: i32, scale: i32) {
    for (u, v, px) in tile.enumerate_pixels() {
        for j in 0..scale {
            for i in 0..scale {
                if let Some(dest) =
                    img.get_pixel_mut_checked((x + u as i32 * scale + i) as u32, (y + v as i32 * scale + j) as u32)
                {
                    blend(dest, *px)
                }
            }
        }
    }
}

type Rect = [i32; 4];
type Roster = std::collections::HashMap<String, super::player::RosterEntry>;

// The plain HUD strings omit bold advances and colour, so measuring those can
// miss a real collision. Use the wire component when one was supplied.
fn letters(component: &Value, fallback: &str) -> Vec<Letter> {
    serde_json::from_value::<azalea_chat::FormattedText>(component.clone())
        .map(|text| font::styled(&text))
        .unwrap_or_else(|_| font::plain(fallback))
}

pub(super) fn hud(img: &mut RgbImage, font: &Font, data: &Value, profiles: &Roster) -> (Vec<Rect>, Option<i32>) {
    let mut regions = Vec::new();
    let (w, h) = (img.width() as i32, img.height() as i32);
    let scale = (w / 320).min(h / 240).max(1);
    let line = |s: &str| font.raster(&font::plain(s), 1024, 1, 0, 255);
    let board = &data["sidebar"];
    if let Some(rows) = board["lines"].as_array() {
        let title = letters(&board["titleComponent"], board["title"].as_str().unwrap_or_default());
        let mut lines = vec![font.raster(&title, 1024, 1, 0, 255)];
        for row in rows.iter().take(15) {
            let text = row["text"].as_str().unwrap_or_default();
            let score = &row["score"];
            let number =
                score.as_str().map(str::to_owned).or_else(|| score.as_i64().map(|n| n.to_string())).unwrap_or_default();
            let mut label = letters(&row["component"], text);
            if !number.is_empty() {
                label.extend(font::plain(&format!("  {number}")));
            }
            lines.push(font.raster(&label, 1024, 1, 0, 255));
        }
        let width = lines.iter().map(|l| l.width() as i32).max().unwrap_or(0);
        let top = h / 2 - ((lines.len() as i32 - 1) * 6 + 9) * scale;
        let left = w - (width + 2) * scale;
        regions.push([left - scale, top, w - scale, top + lines.len() as i32 * 9 * scale]);
        for (i, tile) in lines.iter().enumerate() {
            let y = top + i as i32 * 9 * scale;
            let bg = RgbaImage::from_pixel(width as u32 + 2, 9, image::Rgba([0, 0, 0, if i == 0 { 102 } else { 77 }]));
            blit(img, &bg, left - scale, y, scale);
            blit(
                img,
                tile,
                if i == 0 { left + (width - tile.width() as i32) * scale / 2 } else { left },
                y - scale,
                scale,
            );
        }
    }
    let mut boss_bottom = None;
    for (i, bar) in data["bossBars"].as_array().into_iter().flatten().take(8).enumerate() {
        let y = (12 + i as i32 * 19) * scale;
        if y > h / 3 {
            break;
        }
        let tile = line(bar["title"].as_str().unwrap_or_default());
        blit(img, &tile, (w - tile.width() as i32 * scale) / 2, y - 10 * scale, scale);
        let fill = (bar["progress"].as_f64().unwrap_or(0.).clamp(0., 1.) * 182.) as u32;
        let rgb = match bar["colour"].as_str().unwrap_or_default().to_ascii_lowercase().as_str() {
            "blue" => [70, 112, 255],
            "green" => [83, 220, 40],
            "yellow" => [255, 210, 48],
            "red" => [235, 42, 42],
            "white" => [240, 240, 240],
            "purple" => [156, 56, 221],
            _ => [225, 60, 166],
        };
        let strip = RgbaImage::from_fn(182, 5, |x, _| {
            let [r, g, b] = rgb.map(|c| if x < fill { c } else { c / 3 });
            image::Rgba([r, g, b, 255])
        });
        let half = 91.max(tile.width() as i32 / 2) * scale;
        regions.push([w / 2 - half, y - 10 * scale, w / 2 + half, y + 5 * scale]);
        boss_bottom = Some(y + 5 * scale);
        blit(img, &strip, w / 2 - 91 * scale, y, scale)
    }
    let top = data["tab"]["players"]
        .as_array()
        .map(|rows| roster(img, font, &data["tab"], &rows[..rows.len().min(80)], scale, profiles));
    (regions, top.zip(boss_bottom).map(|(first, bottom)| first - bottom))
}

// Transparent spacer rows intentionally sit behind the boss bars. Measure
// from the first painted glyph, or from the roster if the header is empty.
fn first_ink(header: &RgbaImage) -> Option<i32> {
    header.enumerate_pixels().find(|(_, _, p)| p[3] != 0).map(|(_, y, _)| y as i32)
}

// Tab covers the scene by design. Only check it against the boss stack.
fn roster(img: &mut RgbImage, font: &Font, tab: &Value, rows: &[Value], scale: i32, profiles: &Roster) -> i32 {
    let w = img.width() as i32 / scale;
    let limit = (w - 50).max(20);
    let frame = |name: &str, component: &str| {
        let raw = tab[name].as_str().unwrap_or_default();
        let text = letters(&tab[component], raw);
        (!text.is_empty()).then(|| font.tab(&text, limit))
    };
    let header = frame("header", "headerComponent");
    let footer = frame("footer", "footerComponent");
    let entry = |row: &Value| profiles.get(row["name"].as_str()?);
    let face_width = if profiles.values().any(|p| p.face.is_some()) { 9 } else { 0 };
    let names: Vec<_> = rows
        .iter()
        .map(|row| {
            let text = entry(row)
                .and_then(|p| p.name.as_ref())
                .map(font::styled)
                .unwrap_or_else(|| font::plain(row["shown"].as_str().unwrap_or_default()));
            font.raster(&text, 1024, 1, 0, 255)
        })
        .collect();
    let columns = rows.len().div_ceil(20).max(1);
    let count = rows.len().div_ceil(columns).max(1);
    let cell = (names.iter().map(|n| n.width() as i32).max().unwrap_or(0) + face_width + 14)
        .min((limit / columns as i32 - 5).max(face_width + 12));
    let grid = (cell + 5) * columns as i32 - 5;
    let width = header.iter().chain(footer.iter()).map(|i| i.width() as i32).fold(grid, i32::max);
    let panel = |img: &mut RgbImage, y: i32, height: i32| {
        let bg = RgbaImage::from_pixel((width + 2) as u32, height as u32, image::Rgba([0, 0, 0, 136]));
        blit(img, &bg, ((w - width) / 2 - 1) * scale, y * scale, scale);
    };
    let mut y = 10;
    let first = header.as_ref().and_then(first_ink).map(|ink| y + ink - 1);
    if let Some(tile) = header {
        panel(img, y, tile.height() as i32 - 1);
        blit(img, &tile, (w - tile.width() as i32) * scale / 2, (y - 1) * scale, scale);
        y += tile.height() as i32;
    }
    let top = first.unwrap_or(y) * scale;
    panel(img, y, 9 * count as i32);
    let bg = RgbaImage::from_pixel(cell as u32, 8, image::Rgba([255, 255, 255, 32]));
    for (i, name) in names.iter().enumerate() {
        let x = ((w - grid) / 2 + (i / count) as i32 * (cell + 5)) * scale;
        let top = (y + (i % count) as i32 * 9) * scale;
        blit(img, &bg, x, top, scale);
        if let Some(face) = entry(&rows[i]).and_then(|p| p.face.as_ref()) {
            blit(img, face, x, top, scale);
        }
        let name_width = ((cell - face_width - 11) as u32).min(name.width());
        let clipped = image::imageops::crop_imm(name, 0, 0, name_width, 9).to_image();
        blit(img, &clipped, x + face_width * scale, top - scale, scale);
        let Some(ms) = rows[i]["ping"].as_i64() else { continue };
        let bars = match ms {
            ..0 => 0,
            0..150 => 5,
            150..300 => 4,
            300..600 => 3,
            600..1000 => 2,
            _ => 1,
        };
        let icon = RgbaImage::from_fn(10, 8, |u, v| {
            if u % 2 == 1 || v < 6 - u / 2 {
                image::Rgba([0; 4])
            } else if u / 2 < bars {
                image::Rgba([80, 255, 80, 255])
            } else {
                image::Rgba([30, 30, 30, 255])
            }
        });
        blit(img, &icon, x + (cell - 10) * scale, top, scale);
    }
    if let Some(tile) = footer {
        y += 9 * count as i32 + 1;
        panel(img, y, tile.height() as i32 - 1);
        blit(img, &tile, (w - tile.width() as i32) * scale / 2, (y - 1) * scale, scale);
    }
    top
}

// Report intersections of the projected rectangles as candidates. The pixels within them
// can be transparent. Visibility counts are measured against terrain before HUD composition.
pub(super) fn overlaps(displays: &[Value], hud: &[Rect]) -> Vec<[String; 2]> {
    let mut pairs = Vec::new();
    let mut seen: Vec<(Rect, String)> = hud.iter().map(|&r| (r, "HUD".into())).collect();
    for entry in displays {
        if entry["visible"] == 0 {
            continue;
        }
        let Ok(r) = serde_json::from_value::<Rect>(entry["bounds"].clone()) else { continue };
        let name = entry["text"].as_str().unwrap_or_default().to_owned();
        for (other, label) in &seen {
            if other[0] < r[2] && r[0] < other[2] && other[1] < r[3] && r[1] < other[3] {
                pairs.push([label.clone(), name.clone()]);
                if pairs.len() == 32 {
                    return pairs;
                }
            }
        }
        seen.push((r, name));
    }
    pairs
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn potential_overlaps_ignore_hidden_displays_and_touching_edges() {
        let labels = json!([
            {"text":"hidden","bounds":[1,1,100,100],"visible":0},
            {"text":"A","bounds":[10,10,20,14],"visible":6},
            {"text":"B","bounds":[12,12,22,16],"visible":4}
        ]);
        let hits = overlaps(labels.as_array().unwrap(), &[[20, 10, 100, 25]]);
        assert_eq!(hits, vec![["HUD", "B"], ["A", "B"]]);
    }

    #[test]
    fn upright_at_level_and_vertical_pitches() {
        for pitch in [0., std::f64::consts::FRAC_PI_2, -std::f64::consts::FRAC_PI_2] {
            let c = Camera::new(V::ZERO, 0., pitch, 200, 90.);
            assert_eq!(c.right, -V::X);
            let top = c.project(c.forward * 3. + c.up, 200., 100.);
            assert!(top.y / top.z < 50.);
            assert!((c.up.length() - 1.).abs() < 1e-8);
            if pitch == 0. {
                assert_eq!(c.up, V::Y)
            }
        }
    }

    #[test]
    fn walls_occlude_text_except_see_through() {
        let cam = Camera::new(V::ZERO, 0., 0., 200, 90.);
        let font = Font::default();
        let mut img = RgbImage::new(200, 100);
        let mut labels = [Label {
            anchor: V::Z * 4.,
            right: -V::X * 0.1,
            up: V::Y * 0.1,
            text: font::plain("A"),
            name: "A".into(),
            flags: 0,
            bg: 0xffff0000,
            alpha: 255,
            limit: 64,
        }];
        let mut depth = vec![2.; 20000];
        for row in depth.as_chunks_mut::<200>().0 {
            row[100..].fill(5.)
        }
        let result = draw(&cam, &mut labels, &font, &mut img, &depth);
        assert_eq!(result[0]["visible"].as_u64().unwrap() * 2, result[0]["sampled"].as_u64().unwrap());
        assert_eq!(img.get_pixel(97, 43).0, [0, 0, 0]);
        assert_eq!(img.get_pixel(103, 43).0, [255, 0, 0]);
        labels[0].flags = 2;
        draw(&cam, &mut labels, &font, &mut img, &depth);
        assert_eq!(img.get_pixel(97, 43).0, [255, 0, 0]);
        labels[0].anchor = -V::Z;
        assert!(draw(&cam, &mut labels, &font, &mut img, &depth).is_empty());
    }
}
