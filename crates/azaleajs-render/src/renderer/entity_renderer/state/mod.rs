pub mod armed_entity;
pub mod entity;
pub mod humanoid;
pub mod living_entity;
pub mod zombie;

/// Which arm (azalea-graphics added this to azalea-core; it's only used here).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Arm {
    Left,
    Right,
}
