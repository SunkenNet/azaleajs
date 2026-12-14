//! Standing player silhouette and vanilla wide skin layout. Cosmetic layers, poses and
//! remote profile downloads are intentionally outside the CPU review pass.
use azalea::entity::LookDirection;
use glam::{DQuat, DVec3 as V};
use image::RgbaImage;

pub(super) struct Player {
    local_eye: V,
    inverse: DQuat,
}

impl Player {
    pub fn new(pos: V, look: LookDirection, eye: V) -> Self {
        let inverse = DQuat::from_rotation_y(f64::from(look.y_rot()).to_radians());
        Self { local_eye: inverse * (eye - pos) * 16., inverse }
    }

    pub fn hit(&self, ray: V, skin: Option<&RgbaImage>) -> Option<(f64, usize, [f32; 3])> {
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
        bounds(V::new(-8., 0., -4.), V::new(8., 32., 4.))?;
        let mut best = None;
        // Min corner, dimensions in skin pixels and UV origin of each unfolded cuboid.
        for (x, y, z, w, h, l, u, v) in [
            (-4, 24, -4, 8, 8, 8, 0, 0),
            (-4, 12, -2, 8, 12, 4, 16, 16),
            (-8, 12, -2, 4, 12, 4, 32, 48),
            (4, 12, -2, 4, 12, 4, 40, 16),
            (-4, 0, -2, 4, 12, 4, 16, 48),
            (0, 0, -2, 4, 12, 4, 0, 16),
        ] {
            let lo = V::new(x as f64, y as f64, z as f64);
            let hi = lo + V::new(w as f64, h as f64, l as f64);
            let Some((t, axis)) = bounds(lo, hi) else { continue };
            if best.is_some_and(|(old, _, _)| old <= t / 16.) {
                continue;
            }
            let p = (o + d * t - lo).floor().clamp(V::ZERO, hi - lo - V::ONE);
            let (a, b, c) = (p.x as u32, p.y as u32, p.z as u32);
            let (s, r) = match (axis, d[axis] < 0.) {
                (2, true) => (l + w - 1 - a, l + h - 1 - b),
                (2, false) => (2 * l + w + a, l + h - 1 - b),
                (0, true) => (c, l + h - 1 - b),
                (0, false) => (l + w + l - 1 - c, l + h - 1 - b),
                (1, true) => (l + w - 1 - a, c),
                _ => (l + w + w - 1 - a, l - 1 - c),
            };
            let colour = skin
                .and_then(|i| i.get_pixel_checked(u + s, v + r))
                .map(|px| [px[0], px[1], px[2]].map(|c| c as f32 / 255.))
                .unwrap_or(if y == 24 { [0.7, 0.45, 0.32] } else { [0.2, 0.45, 0.75] });
            best = Some((t / 16., axis, colour));
        }
        best
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn facing_selects_the_front_or_back_of_the_head() {
        let skin = RgbaImage::from_fn(64, 64, |x, _| image::Rgba([x as u8, 0, 0, 255]));
        let eye = V::new(0.01, 1.75, 3.);
        let sample = |yaw| {
            let player = Player::new(V::ZERO, LookDirection::new(yaw, 0.), eye);
            let (_, _, colour) = player.hit(-V::Z, Some(&skin)).unwrap();
            (colour[0] * 255.) as u8
        };
        assert!((8..16).contains(&sample(0.)));
        assert!((24..32).contains(&sample(180.)));
    }
}
