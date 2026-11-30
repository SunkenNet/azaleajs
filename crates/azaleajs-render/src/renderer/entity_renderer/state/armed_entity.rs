use std::ops::Deref;

use crate::renderer::entity_renderer::{
    ArmPose, state::Arm, state::living_entity::LivingEntityRenderState,
};

#[derive(Debug, Clone)]
pub struct ArmedEntityRenderState {
    pub parent: LivingEntityRenderState,
    pub main_arm: Arm,
    pub right_arm_pose: ArmPose,
    //right_hand_item_state: ItemRenderState,
    pub left_arm_pose: ArmPose,
    //left_hand_item_state: ItemRenderState,
}

impl ArmedEntityRenderState {
    pub fn new(parent: LivingEntityRenderState) -> Self {
        Self {
            parent,
            main_arm: Arm::Right,
            left_arm_pose: ArmPose::Empty,
            right_arm_pose: ArmPose::Empty,
        }
    }
}

// Deref chains automatically through all ancestors
impl Deref for ArmedEntityRenderState {
    type Target = LivingEntityRenderState;

    fn deref(&self) -> &Self::Target {
        &self.parent
    }
}
