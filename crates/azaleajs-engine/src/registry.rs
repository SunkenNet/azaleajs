//! azalea's registries as JSON for `azaleajs:registry` (blocks, items, foods, entities)
//! for the version this client speaks. Computed once per process.

use std::str::FromStr;
use std::sync::OnceLock;

use azalea::block::{BlockState, BlockStates, BlockTrait};
use azalea::registry::builtin::{BlockKind, EntityKind, ItemKind};
use azalea::registry::item::components::Tool;
use azalea::registry::item::{ItemStack, MaxStackSizeExt};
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

/// Every item with a `tool` component (pickaxes, axes, shovels, hoes, swords, shears...) and that component, from
/// azalea's default item components.
fn tools() -> &'static [(ItemKind, Tool)] {
    static TOOLS: OnceLock<Vec<(ItemKind, Tool)>> = OnceLock::new();
    TOOLS.get_or_init(|| {
        registry_all::<ItemKind>()
            .into_iter()
            .filter_map(|kind| ItemStack::new(kind, 1).get_component::<Tool>().map(|tool| (kind, tool.into_owned())))
            .collect()
    })
}

/// How fast the tool mines the block and whether the block drops with it, as vanilla's `Tool` decides: the first
/// rule naming the block with a speed gives the speed, the first naming it with `correct_for_drops` the verdict.
fn tool_on(tool: &Tool, block: BlockKind) -> (f32, Option<bool>) {
    let speed = tool
        .rules
        .iter()
        .find_map(|rule| rule.speed.filter(|_| rule.blocks.contains(block)))
        .unwrap_or(tool.default_mining_speed);
    let correct = tool.rules.iter().find_map(|rule| rule.correct_for_drops.filter(|_| rule.blocks.contains(block)));
    (speed, correct)
}

/// Whether the block drops anything when broken with `item` (None: the bare hand): it needs no tool, or the item is
/// a correct one.
pub fn drops_with(block: BlockKind, item: Option<ItemKind>) -> bool {
    let default_state = BlockState::from(block);
    let behavior = default_state.to_trait().behavior();
    if !behavior.requires_correct_tool_for_drops {
        return true;
    }
    let Some(item) = item else {
        return false;
    };
    tools().iter().find(|(kind, _)| *kind == item).is_some_and(|(_, tool)| tool_on(tool, block).1 == Some(true))
}

/// `{ block, hardness, requiresTool, tools: [{ item, speed, correct, ticks }] }` for a block name (without its
/// namespace), or None for an unknown block. `tools` are the items faster than the hand on it or correct for its drops,
/// correct ones first, then fastest; `ticks` is how long a dig takes on the ground with no effects or enchantments.
pub fn mining_json(name: &str) -> Option<Value> {
    let block = BlockKind::from_str(&format!("minecraft:{}", classify::short_name(name))).ok()?;
    let default_state = BlockState::from(block);
    let behavior = default_state.to_trait().behavior();
    let hardness = behavior.destroy_time;
    let requires = behavior.requires_correct_tool_for_drops;
    let ticks = |speed: f32, correct: bool| -> Value {
        if hardness < 0.0 {
            return Value::Null;
        }
        if hardness == 0.0 {
            return json!(0);
        }
        // vanilla's getDestroyProgress: speed / hardness / (30 with a tool that drops it, else 100) per tick
        let divisor = if correct || !requires { 30.0 } else { 100.0 };
        json!((hardness * divisor / speed).ceil() as u32)
    };
    let mut tools: Vec<(String, f32, bool)> = tools()
        .iter()
        .filter_map(|(kind, tool)| {
            let (speed, correct) = tool_on(tool, block);
            let correct = correct == Some(true);
            (speed > 1.0 || correct).then(|| (classify::short_name(&kind.to_string()).to_owned(), speed, correct))
        })
        .collect();
    tools.sort_by(|a, b| b.2.cmp(&a.2).then(b.1.total_cmp(&a.1)));
    let tools: Vec<Value> = tools
        .into_iter()
        .map(|(item, speed, correct)| json!({ "item": item, "speed": speed, "correct": correct, "ticks": ticks(speed, correct) }))
        .collect();
    Some(json!({
        "block": classify::short_name(name),
        "hardness": hardness,
        "requiresTool": requires,
        "handTicks": ticks(1.0, !requires),
        "tools": tools,
    }))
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

    // The tool table is vanilla's `tool` components: iron ore drops with a stone pickaxe, not a wooden one or a
    // hand; logs need no tool but an axe is faster; the best tool comes first.
    #[test]
    fn tools_follow_the_item_components() {
        use azalea::registry::builtin::{BlockKind, ItemKind};
        assert!(super::drops_with(BlockKind::IronOre, Some(ItemKind::StonePickaxe)));
        assert!(!super::drops_with(BlockKind::IronOre, Some(ItemKind::WoodenPickaxe)));
        assert!(!super::drops_with(BlockKind::IronOre, None));
        assert!(super::drops_with(BlockKind::OakLog, None));
        let stone = super::mining_json("stone").unwrap();
        assert_eq!(stone["requiresTool"], true);
        assert_eq!(stone["tools"][0]["correct"], true);
        assert!(
            stone["tools"].as_array().unwrap().iter().all(|tool| tool["item"].as_str().unwrap().ends_with("pickaxe"))
        );
        let log = super::mining_json("minecraft:oak_log").unwrap();
        assert_eq!(log["requiresTool"], false);
        assert!(log["tools"][0]["item"].as_str().unwrap().ends_with("_axe"), "{log}");
        assert_eq!(log["handTicks"], 60, "3 s by hand: {log}");
        assert!(super::mining_json("no_such_block").is_none());
    }
}
