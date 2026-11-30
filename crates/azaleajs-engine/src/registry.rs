//! azalea's registries as JSON for `azaleajs:registry` (blocks, items, foods, entities)
//! for the version this client speaks. Computed once per process.

use std::sync::OnceLock;

use azalea::block::{BlockState, BlockStates, BlockTrait};
use azalea::registry::builtin::{BlockKind, EntityKind, ItemKind};
use azalea::registry::item::MaxStackSizeExt;
use serde_json::{Value, json};

use crate::classify;

fn registry_all<R: azalea::registry::Registry>() -> Vec<R> {
    let mut out = Vec::new();
    let mut id = 0u32;
    while let Some(value) = R::from_u32(id) {
        out.push(value);
        id += 1;
    }
    out
}

fn display(name: &str) -> String {
    let mut out = String::new();
    for (index, word) in name.split('_').enumerate() {
        if index > 0 {
            out.push(' ');
        }
        let mut characters = word.chars();
        if let Some(first) = characters.next() {
            out.extend(first.to_uppercase());
            out.push_str(characters.as_str());
        }
    }
    out
}

/// `{ version, blocks: [...], items: [...], foods: [...], entities: [...] }` as JSON text.
pub fn registry_json() -> &'static str {
    static JSON: OnceLock<String> = OnceLock::new();
    JSON.get_or_init(|| {
        let mut blocks = Vec::new();
        for kind in registry_all::<BlockKind>() {
            let states = BlockStates::from(kind);
            let min = states.set.iter().map(|state| state.id()).min().unwrap_or(0);
            let max = states.set.iter().map(|state| state.id()).max().unwrap_or(0);
            let default_state = BlockState::from(kind);
            let block: &dyn BlockTrait = default_state.to_trait();
            let name = block.id();
            let behavior = block.behavior();
            let empty = azalea::physics::collision::BlockWithShape::is_collision_shape_empty(&default_state);
            blocks.push(json!({
                "id": azalea::registry::Registry::to_u32(&kind),
                "name": name,
                "displayName": display(name),
                "hardness": behavior.destroy_time,
                "resistance": behavior.explosion_resistance,
                "diggable": behavior.destroy_time >= 0.0,
                "boundingBox": if empty { "empty" } else { "block" },
                "minStateId": min,
                "maxStateId": max,
                "defaultState": default_state.id(),
                "transparent": empty,
                "requiresTool": behavior.requires_correct_tool_for_drops,
            }));
        }
        let mut items = Vec::new();
        let mut foods = Vec::new();
        for kind in registry_all::<ItemKind>() {
            let full = kind.to_string();
            let name = classify::short_name(&full).to_owned();
            let id = azalea::registry::Registry::to_u32(&kind);
            let max_stack = kind.max_stack_size();
            items.push(json!({ "id": id, "name": name, "displayName": display(&name), "stackSize": max_stack }));
            if let Some(points) = classify::food_points(&name) {
                foods.push(json!({ "id": id, "name": name, "displayName": display(&name), "foodPoints": points, "stackSize": max_stack }));
            }
        }
        let mut entities = Vec::new();
        for kind in registry_all::<EntityKind>() {
            let full = kind.to_string();
            let name = classify::short_name(&full).to_owned();
            entities.push(json!({
                "id": azalea::registry::Registry::to_u32(&kind),
                "name": name,
                "displayName": display(&name),
                "category": classify::entity_category(&name),
            }));
        }
        let value: Value = json!({
            "version": azalea::protocol::packets::VERSION_NAME,
            "protocol": azalea::protocol::packets::PROTOCOL_VERSION,
            "blocks": blocks,
            "items": items,
            "foods": foods,
            "entities": entities,
        });
        value.to_string()
    })
}

/// Whether `name` is an item of this version, given as the id without its namespace (`cobblestone`).
pub fn is_item_name(name: &str) -> bool {
    registry_all::<ItemKind>().iter().any(|kind| classify::short_name(&kind.to_string()) == name)
}

#[cfg(test)]
mod item_tests {
    #[test]
    fn build_items_are_item_ids_without_their_namespace() {
        assert!(super::is_item_name("cobblestone"));
        assert!(super::is_item_name("oak_planks"));
        assert!(!super::is_item_name("minecraft:cobblestone"));
        assert!(!super::is_item_name("cobble"));
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn has_common_entries() {
        let value: serde_json::Value = serde_json::from_str(super::registry_json()).unwrap();
        let blocks = value["blocks"].as_array().unwrap();
        assert!(blocks.iter().any(|block| block["name"] == "stone"));
        assert!(value["items"].as_array().unwrap().iter().any(|item| item["name"] == "diamond_sword"));
        assert!(value["foods"].as_array().unwrap().iter().any(|item| item["name"] == "bread"));
        assert!(value["entities"].as_array().unwrap().iter().any(|entity| entity["name"] == "zombie"));
    }
}
