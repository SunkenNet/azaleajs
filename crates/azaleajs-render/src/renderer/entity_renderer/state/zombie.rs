use std::ops::Deref;

use super::humanoid::BipedRenderState;

pub struct ZombieRenderState {
    pub parent: BipedRenderState,
    pub attacking: bool,
    pub converting_in_water: bool,
}

impl ZombieRenderState {
    pub fn new(parent: BipedRenderState) -> Self {
        Self {
            parent,
            attacking: false,
            converting_in_water: false,
        }
    }
}

// Deref chains through all ancestors
impl Deref for ZombieRenderState {
    type Target = BipedRenderState;

    fn deref(&self) -> &Self::Target {
        &self.parent
    }
}
