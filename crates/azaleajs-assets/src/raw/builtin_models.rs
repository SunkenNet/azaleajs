//! Entity layer definitions built in Rust.
//!
//! Vanilla defines entity models in Java code (not in the client jar), and
//! azalea-graphics dumped them to `entity_models.json` by running a Fabric
//! client mod. To avoid needing a modded client we build the ones the renderer
//! uses here, transcribed from vanilla's `HumanoidModel.createMesh` and
//! `PlayerModel.createMesh` (same pixel units, same texture offsets).
//!
//! An `entity_models.json` next to the assets still takes precedence for any
//! name it defines.

use std::collections::HashMap;

use glam::{Vec2, Vec3};

use super::entity_model::{CubeDefinition, LayerDefinition, PartDefinition, Transform};

fn cube(
    tex: (f32, f32),
    origin: [f32; 3],
    size: [f32; 3],
    grow: f32,
    mirror: bool,
) -> CubeDefinition {
    CubeDefinition {
        origin: Vec3::from(origin),
        dimensions: Vec3::from(size),
        grow: Vec3::splat(grow),
        mirror,
        tex_coord: Vec2::new(tex.0, tex.1),
        tex_scale: Vec2::ONE,
        visible_faces: [true; 6],
    }
}

fn part(cubes: Vec<CubeDefinition>, pivot: [f32; 3]) -> PartDefinition {
    PartDefinition {
        cubes,
        transform: Transform {
            pivot: Vec3::from(pivot),
            rotation: Vec3::ZERO,
            scale: Vec3::ONE,
        },
        children: HashMap::new(),
    }
}

fn with_child(mut parent: PartDefinition, name: &str, child: PartDefinition) -> PartDefinition {
    parent.children.insert(name.to_owned(), child);
    parent
}

/// `HumanoidModel.createMesh(CubeDeformation.NONE, 0)` as a 64x64 layer
/// (zombie, husk, drowned, skeleton-like humanoids).
pub fn humanoid() -> LayerDefinition {
    let head = with_child(
        part(
            vec![cube((0., 0.), [-4., -8., -4.], [8., 8., 8.], 0., false)],
            [0., 0., 0.],
        ),
        "hat",
        part(
            vec![cube((32., 0.), [-4., -8., -4.], [8., 8., 8.], 0.5, false)],
            [0., 0., 0.],
        ),
    );
    let mut root = part(vec![], [0., 0., 0.]);
    root.children.insert("head".to_owned(), head);
    root.children.insert(
        "body".to_owned(),
        part(
            vec![cube((16., 16.), [-4., 0., -2.], [8., 12., 4.], 0., false)],
            [0., 0., 0.],
        ),
    );
    root.children.insert(
        "right_arm".to_owned(),
        part(
            vec![cube((40., 16.), [-3., -2., -2.], [4., 12., 4.], 0., false)],
            [-5., 2., 0.],
        ),
    );
    root.children.insert(
        "left_arm".to_owned(),
        part(
            vec![cube((40., 16.), [-1., -2., -2.], [4., 12., 4.], 0., true)],
            [5., 2., 0.],
        ),
    );
    root.children.insert(
        "right_leg".to_owned(),
        part(
            vec![cube((0., 16.), [-2., 0., -2.], [4., 12., 4.], 0., false)],
            [-1.9, 12., 0.],
        ),
    );
    root.children.insert(
        "left_leg".to_owned(),
        part(
            vec![cube((0., 16.), [-2., 0., -2.], [4., 12., 4.], 0., true)],
            [1.9, 12., 0.],
        ),
    );
    LayerDefinition {
        texture_size: [64, 64],
        root,
    }
}

/// `PlayerModel.createMesh(CubeDeformation.NONE, slim = false)`: the humanoid
/// mesh with the 64x64 skin layout's separate left limbs and the outer layers.
pub fn player() -> LayerDefinition {
    let mut layer = humanoid();
    let root = &mut layer.root;
    let outer = 0.25;

    root.children.insert(
        "left_arm".to_owned(),
        with_child(
            part(
                vec![cube((32., 48.), [-1., -2., -2.], [4., 12., 4.], 0., false)],
                [5., 2., 0.],
            ),
            "left_sleeve",
            part(
                vec![cube(
                    (48., 48.),
                    [-1., -2., -2.],
                    [4., 12., 4.],
                    outer,
                    false,
                )],
                [0., 0., 0.],
            ),
        ),
    );
    root.children.insert(
        "right_arm".to_owned(),
        with_child(
            part(
                vec![cube((40., 16.), [-3., -2., -2.], [4., 12., 4.], 0., false)],
                [-5., 2., 0.],
            ),
            "right_sleeve",
            part(
                vec![cube(
                    (40., 32.),
                    [-3., -2., -2.],
                    [4., 12., 4.],
                    outer,
                    false,
                )],
                [0., 0., 0.],
            ),
        ),
    );
    root.children.insert(
        "left_leg".to_owned(),
        with_child(
            part(
                vec![cube((16., 48.), [-2., 0., -2.], [4., 12., 4.], 0., false)],
                [1.9, 12., 0.],
            ),
            "left_pants",
            part(
                vec![cube((0., 48.), [-2., 0., -2.], [4., 12., 4.], outer, false)],
                [0., 0., 0.],
            ),
        ),
    );
    root.children.insert(
        "right_leg".to_owned(),
        with_child(
            part(
                vec![cube((0., 16.), [-2., 0., -2.], [4., 12., 4.], 0., false)],
                [-1.9, 12., 0.],
            ),
            "right_pants",
            part(
                vec![cube((0., 32.), [-2., 0., -2.], [4., 12., 4.], outer, false)],
                [0., 0., 0.],
            ),
        ),
    );
    if let Some(body) = root.children.get_mut("body") {
        body.children.insert(
            "jacket".to_owned(),
            part(
                vec![cube(
                    (16., 32.),
                    [-4., 0., -2.],
                    [8., 12., 4.],
                    outer,
                    false,
                )],
                [0., 0., 0.],
            ),
        );
    }
    layer
}

/// The built-in layers, keyed the way azalea-graphics' `entity_models.json`
/// keys them (`<entity id>#<layer>`).
pub fn builtin_layers() -> Vec<(String, LayerDefinition)> {
    vec![
        ("minecraft:zombie#main".to_owned(), humanoid()),
        ("minecraft:player#main".to_owned(), player()),
    ]
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::processed::entity_model::Model;

    #[test]
    fn humanoid_bakes_every_cube() {
        // head, hat, body, two arms, two legs; 6 faces of 2 triangles each
        let model = Model::from_raw(humanoid());
        assert_eq!(model.vertices.len(), 7 * 36);
        for part in [
            "head",
            "body",
            "right_arm",
            "left_arm",
            "right_leg",
            "left_leg",
        ] {
            assert!(model.part.children.contains_key(part), "{part}");
        }
        assert!(model.part.children["head"].children.contains_key("hat"));
    }

    #[test]
    fn player_has_the_outer_layers() {
        let model = Model::from_raw(player());
        assert_eq!(model.vertices.len(), 12 * 36);
        assert!(model.part.children["body"].children.contains_key("jacket"));
        assert!(
            model.part.children["left_leg"]
                .children
                .contains_key("left_pants")
        );
    }
}
