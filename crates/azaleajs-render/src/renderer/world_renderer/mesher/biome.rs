//! Biome colours read from the registry NBT the server sends.
//!
//! azalea-graphics patched azalea-core to deserialize the biome registry into
//! a struct; upstream azalea keeps unknown registries as NBT in
//! `RegistryHolder::extra`, so we read the few fields the mesher needs here
//! instead of patching core.

use azalea::{Identifier, registry::registry_holder::RegistryHolder};
use simdnbt::owned::{NbtCompound, NbtTag};

/// The parts of a biome the mesher tints with.
#[derive(Clone, Debug)]
pub struct WorldTypeElement {
    pub temperature: f32,
    pub downfall: f32,
    pub effects: BiomeEffects,
}

#[derive(Clone, Debug)]
pub struct BiomeEffects {
    pub water_color: i32,
    pub foliage_color: Option<i32>,
    pub grass_color: Option<i32>,
}

impl Default for WorldTypeElement {
    fn default() -> Self {
        // plains
        Self {
            temperature: 0.8,
            downfall: 0.4,
            effects: BiomeEffects {
                water_color: 0x3f76e4,
                foliage_color: None,
                grass_color: None,
            },
        }
    }
}

/// A colour is an int, or a `#rrggbb` string in newer data packs.
fn color(tag: Option<&NbtTag>) -> Option<i32> {
    match tag? {
        NbtTag::Int(i) => Some(*i),
        NbtTag::Long(l) => Some(*l as i32),
        NbtTag::String(s) => {
            let s = s.to_str();
            let s = s.trim_start_matches('#');
            i64::from_str_radix(s, 16).ok().map(|v| v as i32)
        }
        _ => None,
    }
}

fn float(c: &NbtCompound, name: &str) -> Option<f32> {
    match c.get(name)? {
        NbtTag::Float(f) => Some(*f),
        NbtTag::Double(d) => Some(*d as f32),
        _ => None,
    }
}

impl WorldTypeElement {
    fn from_nbt(c: &NbtCompound) -> Self {
        let default = Self::default();
        let effects = c.compound("effects");
        Self {
            temperature: float(c, "temperature").unwrap_or(default.temperature),
            downfall: float(c, "downfall").unwrap_or(default.downfall),
            effects: BiomeEffects {
                water_color: effects
                    .and_then(|e| color(e.get("water_color")))
                    .unwrap_or(default.effects.water_color),
                foliage_color: effects.and_then(|e| color(e.get("foliage_color"))),
                grass_color: effects.and_then(|e| color(e.get("grass_color"))),
            },
        }
    }
}

/// The biome registry in protocol id order.
pub fn biome_registry(registries: &RegistryHolder) -> Vec<WorldTypeElement> {
    registries
        .extra
        .get(&Identifier::new("minecraft:worldgen/biome"))
        .map(|reg| reg.map.values().map(WorldTypeElement::from_nbt).collect())
        .unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use simdnbt::owned::{NbtCompound, NbtTag};

    use super::*;

    #[test]
    fn reads_int_and_string_colors() {
        let effects = NbtCompound::from_values(vec![
            ("water_color".into(), NbtTag::Int(0x3f76e4)),
            ("grass_color".into(), NbtTag::String("#91bd59".into())),
        ]);
        let biome = NbtCompound::from_values(vec![
            ("temperature".into(), NbtTag::Float(0.5)),
            ("downfall".into(), NbtTag::Float(0.8)),
            ("effects".into(), NbtTag::Compound(effects)),
        ]);
        let parsed = WorldTypeElement::from_nbt(&biome);
        assert_eq!(parsed.temperature, 0.5);
        assert_eq!(parsed.downfall, 0.8);
        assert_eq!(parsed.effects.water_color, 0x3f76e4);
        assert_eq!(parsed.effects.grass_color, Some(0x91bd59));
        assert_eq!(parsed.effects.foliage_color, None);
    }
}
