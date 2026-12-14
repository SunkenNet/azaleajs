//! Read the player's cached vanilla bitmap providers. No copied font or generated substitute.
use azalea_chat::FormattedText;
use image::{Rgba, RgbaImage};
use serde_json::Value;
use std::{cell::Cell, collections::HashMap, path::Path};

struct Glyph {
    ink: Vec<(i32, i32)>,
    advance: i32,
}
#[derive(Default)]
pub(crate) struct Font(HashMap<char, Glyph>);

#[derive(Clone, Copy)]
pub(super) struct Letter {
    ch: char,
    rgb: u32,
    bold: bool,
}

pub(super) fn styled(text: &FormattedText) -> Vec<Letter> {
    let pen = Cell::new((0xffffff, false));
    let mut out = Vec::new();
    text.to_custom_format(
        |_, style| {
            pen.set((style.color.as_ref().map_or(0xffffff, |c| c.value), style.bold.unwrap_or(false)));
            Default::default()
        },
        |s| {
            let (rgb, bold) = pen.get();
            out.extend(s.chars().take(2048usize.saturating_sub(out.len())).map(|ch| Letter { ch, rgb, bold }));
            String::new()
        },
        |_| String::new(),
        &Default::default(),
    );
    out
}

pub(super) fn plain(text: &str) -> Vec<Letter> {
    text.chars().take(256).map(|ch| Letter { ch, rgb: 0xffffff, bold: false }).collect()
}

impl Font {
    pub(crate) fn load(dir: &Path) -> Self {
        let mut font = Self::default();
        let Ok(json) = std::fs::read(dir.join("font/include/default.json")) else { return font };
        let Ok(v) = serde_json::from_slice::<Value>(&json) else { return font };
        for p in v["providers"].as_array().into_iter().flatten() {
            let Some(path) = p["file"].as_str().and_then(|s| s.strip_prefix("minecraft:font/")) else { continue };
            if path.contains(['/', '\\']) {
                continue;
            }
            let Some(rows) = p["chars"].as_array().filter(|a| !a.is_empty()) else { continue };
            let Ok(bitmap) = image::open(dir.join("textures/font").join(path)) else { continue };
            let map = bitmap.into_rgba8();
            let h = map.height() / rows.len() as u32;
            if h == 0 {
                continue;
            }
            let size = p["height"].as_i64().unwrap_or(8).clamp(1, 32) as i32;
            let offset = 7 - p["ascent"].as_i64().unwrap_or(7).clamp(-32, 32) as i32;
            for (row, chars) in rows.iter().enumerate() {
                let Some(chars) = chars.as_str() else { continue };
                let w = map.width() / chars.chars().count().max(1) as u32;
                for (col, ch) in chars.chars().enumerate() {
                    if ch == '\0' || font.0.contains_key(&ch) {
                        continue;
                    }
                    let mut ink = Vec::new();
                    let mut advance = 1;
                    for y in 0..h {
                        for x in 0..w {
                            if map.get_pixel(w * col as u32 + x, h * row as u32 + y).0[3] != 0 {
                                let u = x as i32 * size / h as i32;
                                ink.push((u, offset + y as i32 * size / h as i32));
                                advance = advance.max(u + 2);
                            }
                        }
                    }
                    if !ink.is_empty() {
                        font.0.insert(ch, Glyph { ink, advance });
                    }
                }
            }
        }
        font
    }

    pub(super) fn available(&self) -> bool {
        self.0.contains_key(&'A')
    }
    fn advance(&self, l: Letter) -> i32 {
        let width = if l.ch == ' ' { 4 } else { self.0.get(&l.ch).map_or(6, |g| g.advance) };
        width + i32::from(l.bold)
    }

    pub(super) fn raster(&self, text: &[Letter], limit: i32, flags: u8, bg: u32, alpha: u8) -> RgbaImage {
        self.layout(text, limit, flags, bg, alpha, 10)
    }

    // Tab uses the GUI font line height. Text displays have an extra pixel
    // of leading per line, which otherwise inflates intentional blank rows.
    pub(super) fn tab(&self, text: &[Letter], limit: i32) -> RgbaImage {
        self.layout(text, limit, 1, 0, 255, 9)
    }

    fn layout(&self, text: &[Letter], limit: i32, flags: u8, bg: u32, alpha: u8, pitch: u32) -> RgbaImage {
        let limit = limit.clamp(1, 1024);
        let mut lines = Vec::new();
        let (mut start, mut x, mut space) = (0, 0, None);
        let mut i = 0;
        while i < text.len() && lines.len() < 64 {
            let l = text[i];
            let w = self.advance(l);
            if l.ch == '\n' || (i > start && x + w > limit) {
                let end = if l.ch == '\n' { i } else { space.unwrap_or(i) };
                lines.push(&text[start..end]);
                start = end + usize::from(text[end].ch.is_whitespace());
                i = start;
                space = None;
                x = 0;
                continue;
            }
            if l.ch == ' ' {
                space = Some(i)
            }
            x += w;
            i += 1;
        }
        lines.push(&text[start..i]);
        let widths: Vec<i32> = lines.iter().map(|l| l.iter().map(|&c| self.advance(c)).sum()).collect();
        let width = widths.iter().copied().max().unwrap_or(0);
        let mut img =
            RgbaImage::from_pixel((width + 2) as u32, lines.len() as u32 * pitch + 1, colour(bg, (bg >> 24) as u8));
        for (row, (line, len)) in lines.iter().zip(widths).enumerate() {
            let mut x = 1 + if flags & 8 != 0 {
                0
            } else if flags & 16 != 0 {
                width - len
            } else {
                (width - len) / 2
            };
            for &l in *line {
                if l.ch != ' ' {
                    let glyph = self.0.get(&l.ch).or_else(|| self.0.get(&'?'));
                    if let Some(glyph) = glyph {
                        for shadow in (0..=i32::from(flags & 1 != 0)).rev() {
                            let rgb = if shadow == 1 { (l.rgb & 0xfcfcfc) >> 2 } else { l.rgb };
                            for &(u, v) in &glyph.ink {
                                for bold in 0..=i32::from(l.bold) {
                                    if let Some(px) = img.get_pixel_mut_checked(
                                        (x + u + bold + shadow) as u32,
                                        (1 + row as i32 * pitch as i32 + v + shadow) as u32,
                                    ) {
                                        *px = colour(rgb, alpha)
                                    }
                                }
                            }
                        }
                    }
                }
                x += self.advance(l)
            }
        }
        img
    }
}
fn colour(rgb: u32, alpha: u8) -> Rgba<u8> {
    Rgba([(rgb >> 16) as u8, (rgb >> 8) as u8, rgb as u8, alpha])
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn component_colour_bold_and_shadow_survive_rasterization() {
        let mut font = Font::default();
        font.0.insert('A', Glyph { ink: vec![(0, 0)], advance: 2 });
        let mut component = FormattedText::from("A");
        let FormattedText::Text(text) = &mut component else { unreachable!() };
        text.base.style.bold = Some(true);
        text.base.style.color = Some(azalea_chat::style::TextColor { value: 0xff8800, name: None });
        let image = font.raster(&styled(&component), 100, 1, 0, 200);
        assert_eq!(image.get_pixel(1, 1).0, [255, 136, 0, 200]);
        assert_eq!(image.get_pixel(2, 1).0, [255, 136, 0, 200]);
        assert_eq!(image.get_pixel(3, 2).0, [63, 34, 0, 200]);
        assert_eq!(image.get_pixel(4, 2).0, [0; 4]);
    }

    #[test]
    fn line_breaks_and_bounded_wrap() {
        let font = Font::default();
        assert_eq!(font.raster(&plain("Hi\nA"), 200, 0, 0, 255).dimensions(), (14, 21));
        assert_eq!(font.raster(&plain("foo bar"), 20, 0, 0, 255).dimensions(), (20, 21));
        assert!(font.raster(&plain("a".repeat(256).as_str()), 1, 0, 0, 255).height() <= 651);
    }
}
