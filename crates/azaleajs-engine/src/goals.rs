//! azalea's path finder goals, described as JSON by the scripts (`azaleajs:client`'s goal classes), as one [`Goal`].
//!
//! `{ "type": "block" | "near" | "nearXZ" | "xz" | "y" | "invert" | "any" | "all", ... }`. `GoalFollow` is not a
//! goal here: the script side re-targets a `near` goal on the entity as it moves.

use anyhow::{Result, anyhow};
use azalea::BlockPos;
use azalea::Vec3;
use azalea::pathfinder::goals::{BlockPosGoal, Goal, RadiusGoal, XZGoal, YGoal};
use serde_json::Value;

#[derive(Debug, Clone)]
pub enum JsonGoal {
    Block(BlockPosGoal),
    Near(RadiusGoal),
    NearXz { x: f64, z: f64, range: f64 },
    Xz(XZGoal),
    Y(YGoal),
    Invert(Box<JsonGoal>),
    Any(Vec<JsonGoal>),
    All(Vec<JsonGoal>),
}

fn number(value: &Value, key: &str) -> Result<f64> {
    value
        .get(key)
        .and_then(Value::as_f64)
        .ok_or_else(|| anyhow!("goal needs a number `{key}`: {value}"))
}

fn number_or(value: &Value, key: &str, default: f64) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(default)
}

impl JsonGoal {
    pub fn parse(value: &Value) -> Result<JsonGoal> {
        let kind = value.get("type").and_then(Value::as_str).unwrap_or("");
        let goal = match kind {
            "block" => JsonGoal::Block(BlockPosGoal(BlockPos::new(
                number(value, "x")?.floor() as i32,
                number(value, "y")?.floor() as i32,
                number(value, "z")?.floor() as i32,
            ))),
            "near" => {
                let x = number(value, "x")?.floor() + 0.5;
                let y = number(value, "y")?.floor() + 0.5;
                let z = number(value, "z")?.floor() + 0.5;
                let range = number_or(value, "range", 1.0).max(0.5);
                JsonGoal::Near(RadiusGoal::new(Vec3::new(x, y, z), range as f32))
            }
            "nearXZ" => JsonGoal::NearXz {
                x: number(value, "x")?.floor() + 0.5,
                z: number(value, "z")?.floor() + 0.5,
                range: number_or(value, "range", 1.0).max(0.5),
            },
            "xz" => JsonGoal::Xz(XZGoal {
                x: number(value, "x")?.floor() as i32,
                z: number(value, "z")?.floor() as i32,
            }),
            "y" => JsonGoal::Y(YGoal { y: number(value, "y")?.floor() as i32 }),
            "invert" => {
                let inner = value.get("goal").ok_or_else(|| anyhow!("invert goal needs `goal`"))?;
                JsonGoal::Invert(Box::new(JsonGoal::parse(inner)?))
            }
            "any" | "all" => {
                let list = value
                    .get("goals")
                    .and_then(Value::as_array)
                    .ok_or_else(|| anyhow!("{kind} goal needs `goals`"))?;
                let mut goals = Vec::with_capacity(list.len());
                for item in list {
                    goals.push(JsonGoal::parse(item)?);
                }
                if kind == "any" { JsonGoal::Any(goals) } else { JsonGoal::All(goals) }
            }
            other => return Err(anyhow!("unknown goal type `{other}`")),
        };
        Ok(goal)
    }

    /// Where the goal is, for scripts that want to know the destination (None for goals with no point).
    pub fn target(&self) -> Option<Vec3> {
        match self {
            JsonGoal::Block(goal) => Some(goal.0.center()),
            JsonGoal::Near(goal) => Some(goal.pos),
            JsonGoal::NearXz { x, z, .. } => Some(Vec3::new(*x, f64::NAN, *z)),
            JsonGoal::Xz(goal) => Some(Vec3::new(goal.x as f64 + 0.5, f64::NAN, goal.z as f64 + 0.5)),
            _ => None,
        }
    }

    /// Whether a player standing at `position` has reached the goal (the same test the pathfinder uses on blocks).
    pub fn reached(&self, position: Vec3) -> bool {
        let block = BlockPos::new(position.x.floor() as i32, (position.y + 0.1).floor() as i32, position.z.floor() as i32);
        self.success(block)
    }
}

impl Goal for JsonGoal {
    fn heuristic(&self, n: BlockPos) -> f32 {
        match self {
            JsonGoal::Block(goal) => goal.heuristic(n),
            JsonGoal::Near(goal) => goal.heuristic(n),
            JsonGoal::NearXz { x, z, .. } => {
                XZGoal { x: x.floor() as i32, z: z.floor() as i32 }.heuristic(n)
            }
            JsonGoal::Xz(goal) => goal.heuristic(n),
            JsonGoal::Y(goal) => goal.heuristic(n),
            JsonGoal::Invert(goal) => -goal.heuristic(n),
            JsonGoal::Any(goals) => goals.iter().map(|goal| goal.heuristic(n)).fold(f32::INFINITY, f32::min),
            JsonGoal::All(goals) => goals.iter().map(|goal| goal.heuristic(n)).fold(0.0, f32::max),
        }
    }

    fn success(&self, n: BlockPos) -> bool {
        match self {
            JsonGoal::Block(goal) => goal.success(n),
            JsonGoal::Near(goal) => goal.success(n),
            JsonGoal::NearXz { x, z, range } => {
                let center = n.center();
                let dx = center.x - x;
                let dz = center.z - z;
                dx * dx + dz * dz <= range * range
            }
            JsonGoal::Xz(goal) => goal.success(n),
            JsonGoal::Y(goal) => goal.success(n),
            JsonGoal::Invert(goal) => !goal.success(n),
            JsonGoal::Any(goals) => goals.iter().any(|goal| goal.success(n)),
            JsonGoal::All(goals) => goals.iter().all(|goal| goal.success(n)),
        }
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    #[test]
    fn near_and_composites() {
        let near = JsonGoal::parse(&json!({ "type": "near", "x": 10, "y": 64, "z": 10, "range": 2 })).unwrap();
        assert!(near.success(BlockPos::new(11, 64, 10)));
        assert!(!near.success(BlockPos::new(14, 64, 10)));
        let any = JsonGoal::parse(&json!({ "type": "any", "goals": [
            { "type": "block", "x": 0, "y": 0, "z": 0 }, { "type": "y", "y": 70 }
        ] }))
        .unwrap();
        assert!(any.success(BlockPos::new(5, 70, 5)));
        let invert = JsonGoal::parse(&json!({ "type": "invert", "goal": { "type": "nearXZ", "x": 0, "z": 0, "range": 4 } })).unwrap();
        assert!(!invert.success(BlockPos::new(1, 0, 1)));
        assert!(invert.success(BlockPos::new(10, 0, 1)));
    }
}
