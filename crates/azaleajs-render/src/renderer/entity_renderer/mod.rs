use std::{
    collections::{HashMap, HashSet},
    sync::Arc,
};

use ash::vk;
use azalea::{ecs::entity::Entity, registry::builtin::EntityKind};
use glam::{Mat4, Vec2, Vec3};
use azaleajs_assets::Assets;
use vk_mem::MemoryUsage;

use self::{
    models::humanoid::HumanoidModel,
    pipelines::create_entity_pipeline,
    state::{
        armed_entity::ArmedEntityRenderState, entity::EntityRenderState,
        humanoid::BipedRenderState, living_entity::LivingEntityRenderState,
    },
    transform::ModelTransforms,
    types::{EntityPushConstants, EntityVertex},
};
use crate::plugin::EntitySnapshot;
use crate::renderer::{
    Uniform,
    entity_renderer::render_pass::create_entity_render_pass,
    frame_ctx::FrameCtx,
    render_targets::RenderTargets,
    texture_manager::TextureManager,
    utils::create_framebuffers,
    vulkan::{buffer::Buffer, context::VkContext, frame_sync::MAX_FRAMES_IN_FLIGHT},
};

mod models;
mod pipelines;
mod render_pass;
mod renderers;
pub mod state;
mod transform;
mod types;

#[derive(Clone, Copy)]
struct EntityModel {
    offset: u32,
    size: u32,
}

pub struct EntityRenderer {
    assets: Arc<Assets>,
    render_pass: vk::RenderPass,
    framebuffers: Vec<vk::Framebuffer>,

    entity_pipeline: vk::Pipeline,
    entity_pipeline_layout: vk::PipelineLayout,
    loaded_models: HashMap<String, EntityModel>,

    model_vertices: Buffer,
    box_model: EntityModel,
    transform_buffers: [Buffer; MAX_FRAMES_IN_FLIGHT],
    anim: HashMap<Entity, AnimState>,

    world_descriptor_layout: vk::DescriptorSetLayout,
    world_descriptor_pool: vk::DescriptorPool,
    world_descriptor_sets: [vk::DescriptorSet; MAX_FRAMES_IN_FLIGHT],
}

/// Smoothed position and walk animation of one entity.
struct AnimState {
    pos: Vec3,
    limb_pos: f32,
    limb_amp: f32,
}

/// Transforms per frame (per-part matrices for models, one per box).
const MAX_TRANSFORMS: usize = 16384;

const PATH_COLOR: [u8; 3] = [255, 214, 0];

/// The humanoid model, skin and scale for entities drawn as humanoids.
fn humanoid_model(kind: EntityKind) -> Option<(&'static str, &'static str, f32)> {
    Some(match kind {
        EntityKind::Player => (
            "minecraft:player#main",
            "textures/entity/player/wide/steve.png",
            0.9375,
        ),
        EntityKind::Zombie => (
            "minecraft:zombie#main",
            "textures/entity/zombie/zombie.png",
            1.0,
        ),
        EntityKind::Husk => (
            "minecraft:zombie#main",
            "textures/entity/zombie/husk.png",
            1.0625,
        ),
        EntityKind::Drowned => (
            "minecraft:zombie#main",
            "textures/entity/zombie/drowned.png",
            1.0,
        ),
        _ => return None,
    })
}

/// A stable colour per entity kind for the box fallback.
fn kind_color(kind: EntityKind) -> [u8; 3] {
    let name = format!("{kind:?}");
    let mut h: u32 = 2166136261;
    for b in name.bytes() {
        h = (h ^ b as u32).wrapping_mul(16777619);
    }
    let hue = (h % 360) as f32;
    let (s, v) = (0.65, 0.9);
    let c = v * s;
    let x = c * (1.0 - ((hue / 60.0) % 2.0 - 1.0).abs());
    let (r, g, b) = match (hue / 60.0) as u32 {
        0 => (c, x, 0.0),
        1 => (x, c, 0.0),
        2 => (0.0, c, x),
        3 => (0.0, x, c),
        4 => (x, 0.0, c),
        _ => (c, 0.0, x),
    };
    let m = v - c;
    [
        ((r + m) * 255.0) as u8,
        ((g + m) * 255.0) as u8,
        ((b + m) * 255.0) as u8,
    ]
}

/// Face brightness of the box texture: down, up, north, south, west, east.
const FACE_SHADE: [f32; 6] = [0.5, 1.0, 0.8, 0.8, 0.6, 0.6];

/// A 6x1 texture with one shade of `color` per box face.
fn shaded_texture(
    texture_manager: &mut TextureManager,
    frame_ctx: &mut FrameCtx,
    color: [u8; 3],
) -> u32 {
    let key = format!(
        "azaleajs:solid/{:02x}{:02x}{:02x}",
        color[0], color[1], color[2]
    );
    let mut pixels = Vec::with_capacity(6 * 4);
    for shade in FACE_SHADE {
        pixels.extend(color.map(|c| (c as f32 * shade) as u8));
        pixels.push(255);
    }
    texture_manager.get_or_create_rgba(frame_ctx, &key, 6, 1, &pixels)
}

/// A unit box from (-0.5, 0, -0.5) to (0.5, 1, 0.5); face `i` samples texel
/// `i` of a [`shaded_texture`].
fn box_vertices() -> Vec<EntityVertex> {
    let faces: [[Vec3; 4]; 6] = [
        // down
        [
            Vec3::new(-0.5, 0., -0.5),
            Vec3::new(0.5, 0., -0.5),
            Vec3::new(0.5, 0., 0.5),
            Vec3::new(-0.5, 0., 0.5),
        ],
        // up
        [
            Vec3::new(-0.5, 1., -0.5),
            Vec3::new(-0.5, 1., 0.5),
            Vec3::new(0.5, 1., 0.5),
            Vec3::new(0.5, 1., -0.5),
        ],
        // north (-z)
        [
            Vec3::new(-0.5, 0., -0.5),
            Vec3::new(-0.5, 1., -0.5),
            Vec3::new(0.5, 1., -0.5),
            Vec3::new(0.5, 0., -0.5),
        ],
        // south (+z)
        [
            Vec3::new(-0.5, 0., 0.5),
            Vec3::new(0.5, 0., 0.5),
            Vec3::new(0.5, 1., 0.5),
            Vec3::new(-0.5, 1., 0.5),
        ],
        // west (-x)
        [
            Vec3::new(-0.5, 0., -0.5),
            Vec3::new(-0.5, 0., 0.5),
            Vec3::new(-0.5, 1., 0.5),
            Vec3::new(-0.5, 1., -0.5),
        ],
        // east (+x)
        [
            Vec3::new(0.5, 0., -0.5),
            Vec3::new(0.5, 1., -0.5),
            Vec3::new(0.5, 1., 0.5),
            Vec3::new(0.5, 0., 0.5),
        ],
    ];
    let mut out = Vec::with_capacity(36);
    for (i, quad) in faces.iter().enumerate() {
        let uv = Vec2::new((i as f32 + 0.5) / 6.0, 0.5);
        for idx in [0, 1, 2, 0, 2, 3] {
            out.push(EntityVertex {
                pos: quad[idx],
                transform_id: 0,
                uv,
            });
        }
    }
    out
}

struct PendingDraw {
    vertex_offset: u32,
    vertex_count: u32,
    transform_offset: u32,
    texture: u32,
}

impl EntityRenderer {
    pub fn new(
        ctx: &VkContext,
        module: vk::ShaderModule,
        assets: Arc<Assets>,
        render_targets: &RenderTargets,
        texture_manager: &TextureManager,
        uniforms: &[Buffer; MAX_FRAMES_IN_FLIGHT],
    ) -> Self {
        let mut buf = Vec::new();

        let loaded_models = assets
            .entity_models
            .iter()
            .map(|(name, model)| {
                let start = buf.len();
                buf.extend(model.vertices.iter().map(|v| EntityVertex {
                    pos: v.pos,
                    uv: v.uv,
                    transform_id: v.transform_id,
                }));
                let end = buf.len();
                (
                    name.clone(),
                    EntityModel {
                        offset: start as u32,
                        size: (end - start) as u32,
                    },
                )
            })
            .collect();

        let box_start = buf.len();
        buf.extend(box_vertices());
        let box_model = EntityModel {
            offset: box_start as u32,
            size: (buf.len() - box_start) as u32,
        };

        let mut staging = Buffer::new_staging(
            ctx,
            (buf.len() * size_of::<EntityVertex>()) as vk::DeviceSize,
        );
        let cmd = ctx.begin_one_time_commands();

        staging.upload_data(ctx, 0, &buf);
        let model_vertices = Buffer::new(
            ctx,
            (buf.len() * size_of::<EntityVertex>()) as vk::DeviceSize,
            vk::BufferUsageFlags::TRANSFER_DST | vk::BufferUsageFlags::VERTEX_BUFFER,
            MemoryUsage::AutoPreferDevice,
            false,
        );
        staging.copy_to(ctx, &model_vertices, cmd);

        ctx.end_one_time_commands(cmd);

        staging.destroy(ctx);

        let render_pass = create_entity_render_pass(ctx, render_targets);
        let framebuffers = create_framebuffers(ctx, render_targets, render_pass);

        // Create transform buffers (storage buffers for entity transforms)
        let transform_buffers: [Buffer; MAX_FRAMES_IN_FLIGHT] = std::array::from_fn(|_| {
            Buffer::new(
                ctx,
                (MAX_TRANSFORMS * size_of::<Mat4>()) as vk::DeviceSize,
                vk::BufferUsageFlags::STORAGE_BUFFER | vk::BufferUsageFlags::TRANSFER_DST,
                MemoryUsage::AutoPreferDevice,
                false,
            )
        });

        // Descriptor set layout for world uniforms and transforms
        let world_descriptor_layout = unsafe {
            ctx.device()
                .create_descriptor_set_layout(
                    &vk::DescriptorSetLayoutCreateInfo::default().bindings(&[
                        vk::DescriptorSetLayoutBinding::default()
                            .binding(0)
                            .descriptor_type(vk::DescriptorType::UNIFORM_BUFFER)
                            .descriptor_count(1)
                            .stage_flags(vk::ShaderStageFlags::VERTEX),
                        vk::DescriptorSetLayoutBinding::default()
                            .binding(1)
                            .descriptor_type(vk::DescriptorType::STORAGE_BUFFER)
                            .descriptor_count(1)
                            .stage_flags(vk::ShaderStageFlags::VERTEX),
                    ]),
                    None,
                )
                .unwrap()
        };

        let world_descriptor_pool = unsafe {
            ctx.device()
                .create_descriptor_pool(
                    &vk::DescriptorPoolCreateInfo::default()
                        .max_sets(MAX_FRAMES_IN_FLIGHT as u32)
                        .pool_sizes(&[
                            vk::DescriptorPoolSize {
                                ty: vk::DescriptorType::UNIFORM_BUFFER,
                                descriptor_count: MAX_FRAMES_IN_FLIGHT as u32,
                            },
                            vk::DescriptorPoolSize {
                                ty: vk::DescriptorType::STORAGE_BUFFER,
                                descriptor_count: MAX_FRAMES_IN_FLIGHT as u32,
                            },
                        ]),
                    None,
                )
                .unwrap()
        };

        let layouts = [world_descriptor_layout; MAX_FRAMES_IN_FLIGHT];
        let world_descriptor_sets: [_; _] = unsafe {
            ctx.device()
                .allocate_descriptor_sets(
                    &vk::DescriptorSetAllocateInfo::default()
                        .descriptor_pool(world_descriptor_pool)
                        .set_layouts(&layouts),
                )
                .unwrap()
                .try_into()
                .unwrap()
        };

        // Update descriptor sets with uniform buffers and transform buffers
        for i in 0..MAX_FRAMES_IN_FLIGHT {
            unsafe {
                ctx.device().update_descriptor_sets(
                    &[
                        vk::WriteDescriptorSet::default()
                            .buffer_info(&[vk::DescriptorBufferInfo {
                                offset: 0,
                                range: size_of::<Uniform>() as u64,
                                buffer: uniforms[i].buffer,
                            }])
                            .descriptor_type(vk::DescriptorType::UNIFORM_BUFFER)
                            .dst_set(world_descriptor_sets[i])
                            .dst_binding(0),
                        vk::WriteDescriptorSet::default()
                            .buffer_info(&[vk::DescriptorBufferInfo {
                                offset: 0,
                                range: vk::WHOLE_SIZE,
                                buffer: transform_buffers[i].buffer,
                            }])
                            .descriptor_type(vk::DescriptorType::STORAGE_BUFFER)
                            .dst_set(world_descriptor_sets[i])
                            .dst_binding(1),
                    ],
                    &[],
                )
            };
        }

        let (entity_pipeline_layout, entity_pipeline) = create_entity_pipeline(
            ctx,
            module,
            world_descriptor_layout,
            texture_manager.descriptor_set_layout(),
            render_pass,
        );

        Self {
            assets,
            world_descriptor_layout,
            world_descriptor_pool,
            world_descriptor_sets,
            loaded_models,
            render_pass,
            framebuffers,
            model_vertices,
            box_model,
            transform_buffers,
            anim: HashMap::new(),
            entity_pipeline,
            entity_pipeline_layout,
        }
    }

    fn render_model(&self, frame_ctx: &mut FrameCtx, draw: &PendingDraw) {
        let device = frame_ctx.ctx.device();

        let push_constants = EntityPushConstants {
            tex_id: draw.texture,
            transform_offset: draw.transform_offset,
        };
        unsafe {
            device.cmd_push_constants(
                frame_ctx.cmd,
                self.entity_pipeline_layout,
                vk::ShaderStageFlags::VERTEX | vk::ShaderStageFlags::FRAGMENT,
                0,
                std::slice::from_raw_parts(
                    &push_constants as *const _ as *const u8,
                    std::mem::size_of::<EntityPushConstants>(),
                ),
            );
            device.cmd_draw(frame_ctx.cmd, draw.vertex_count, 1, draw.vertex_offset, 0)
        };
    }

    /// Draw the entities near the followed bot, and `path` as a line of thin
    /// boxes. `dt` drives the position smoothing and walk animation.
    pub fn render(
        &mut self,
        frame_ctx: &mut FrameCtx,
        texture_manager: &mut TextureManager,
        entities: &[EntitySnapshot],
        path: &[[f64; 3]],
        dt: f32,
    ) {
        let mut all_transforms: Vec<Mat4> = Vec::new();
        let mut pending: Vec<PendingDraw> = Vec::new();

        let smoothing = 1.0 - (-dt * 20.0).exp();
        let live: HashSet<Entity> = entities.iter().map(|e| e.entity).collect();
        self.anim.retain(|e, _| live.contains(e));

        for snap in entities {
            let target = Vec3::new(snap.pos[0] as f32, snap.pos[1] as f32, snap.pos[2] as f32);
            let anim = self.anim.entry(snap.entity).or_insert(AnimState {
                pos: target,
                limb_pos: 0.0,
                limb_amp: 0.0,
            });
            let prev = anim.pos;
            anim.pos = if anim.pos.distance_squared(target) > 64.0 {
                target
            } else {
                anim.pos.lerp(target, smoothing)
            };
            // vanilla-ish limb swing from horizontal speed (blocks per tick)
            let moved = Vec2::new(anim.pos.x - prev.x, anim.pos.z - prev.z).length();
            let speed = if dt > 0.0 { moved / (dt * 20.0) } else { 0.0 };
            let target_amp = (speed * 4.0).min(1.0);
            anim.limb_amp += (target_amp - anim.limb_amp) * (1.0 - (-dt * 8.0).exp());
            anim.limb_pos += anim.limb_amp * dt * 20.0;
            let pos = anim.pos;
            let (limb_pos, limb_amp) = (anim.limb_pos, anim.limb_amp);

            if all_transforms.len() + 32 > MAX_TRANSFORMS {
                break;
            }

            if let Some((model_name, texture_path, scale)) = humanoid_model(snap.kind)
                && let (Some(model_data), Some(model)) = (
                    self.assets.entity_models.get(model_name),
                    self.loaded_models.get(model_name).copied(),
                )
                && let Some(texture) = texture_manager.get_texture(frame_ctx, texture_path)
            {
                let mut state = BipedRenderState::new(ArmedEntityRenderState::new(
                    LivingEntityRenderState::new(EntityRenderState::new(snap.kind, pos)),
                ));
                state.parent.parent.body_yaw = snap.yaw;
                state.parent.parent.pitch = snap.pitch;
                state.parent.parent.limb_swing_animation_progress = limb_pos;
                state.parent.parent.limb_swing_amplitude = limb_amp;

                let mut model_transforms = ModelTransforms::new(model_data);
                HumanoidModel::new(model_data).set_angles(&mut model_transforms, &state);

                // LivingEntityRenderer: translate, rotate 180 - bodyYaw, flip,
                // scale, then shift the model so its feet are at y = 0
                let world_transform = Mat4::from_translation(pos)
                    * Mat4::from_rotation_y((180.0 - snap.yaw).to_radians())
                    * Mat4::from_scale(Vec3::new(-scale, -scale, scale))
                    * Mat4::from_translation(Vec3::new(0.0, -1.501, 0.0))
                    * Mat4::from_scale(Vec3::splat(1.0 / 16.0));

                let transform_offset = all_transforms.len() as u32;
                all_transforms.extend(model_transforms.to_transforms(model_data, world_transform));
                pending.push(PendingDraw {
                    vertex_offset: model.offset,
                    vertex_count: model.size,
                    transform_offset,
                    texture,
                });
                continue;
            }

            // anything else: a box the size of its bounding box
            let texture = shaded_texture(texture_manager, frame_ctx, kind_color(snap.kind));
            let transform_offset = all_transforms.len() as u32;
            all_transforms.push(
                Mat4::from_translation(pos)
                    * Mat4::from_rotation_y(-snap.yaw.to_radians())
                    * Mat4::from_scale(Vec3::new(snap.width, snap.height, snap.width)),
            );
            pending.push(PendingDraw {
                vertex_offset: self.box_model.offset,
                vertex_count: self.box_model.size,
                transform_offset,
                texture,
            });
        }

        // the followed bot's path: a thin box per segment and a marker per node
        if !path.is_empty() {
            let texture = shaded_texture(texture_manager, frame_ctx, PATH_COLOR);
            let points: Vec<Vec3> = path
                .iter()
                .map(|p| Vec3::new(p[0] as f32, p[1] as f32 + 0.05, p[2] as f32))
                .collect();
            for (i, &a) in points.iter().enumerate() {
                if all_transforms.len() + 2 > MAX_TRANSFORMS {
                    break;
                }
                let mut push = |m: Mat4| {
                    pending.push(PendingDraw {
                        vertex_offset: self.box_model.offset,
                        vertex_count: self.box_model.size,
                        transform_offset: all_transforms.len() as u32,
                        texture,
                    });
                    all_transforms.push(m);
                };
                push(
                    Mat4::from_translation(a - Vec3::Y * 0.1) * Mat4::from_scale(Vec3::splat(0.2)),
                );
                if let Some(&b) = points.get(i + 1) {
                    let d = b - a;
                    let len = d.length();
                    if len > 1e-4 {
                        let rot = glam::Quat::from_rotation_arc(Vec3::Y, d / len);
                        push(Mat4::from_scale_rotation_translation(
                            Vec3::new(0.06, len, 0.06),
                            rot,
                            a,
                        ));
                    }
                }
            }
        }

        if pending.is_empty() {
            return;
        }

        // Upload transforms to GPU
        frame_ctx.upload_to(
            &all_transforms,
            &self.transform_buffers[frame_ctx.frame_index],
        );

        let device = frame_ctx.ctx.device();
        self.begin(frame_ctx);

        unsafe {
            device.cmd_bind_vertex_buffers(frame_ctx.cmd, 0, &[self.model_vertices.buffer], &[0]);
            device.cmd_bind_pipeline(
                frame_ctx.cmd,
                vk::PipelineBindPoint::GRAPHICS,
                self.entity_pipeline,
            );
            device.cmd_bind_descriptor_sets(
                frame_ctx.cmd,
                vk::PipelineBindPoint::GRAPHICS,
                self.entity_pipeline_layout,
                0,
                &[
                    self.world_descriptor_sets[frame_ctx.frame_index],
                    texture_manager.get_descriptor_set(device, frame_ctx.frame_index),
                ],
                &[],
            );
        }

        // Render all entities
        for draw in pending.iter() {
            self.render_model(frame_ctx, draw);
        }

        self.end(frame_ctx);
    }

    pub fn begin(&self, frame_ctx: &FrameCtx) {
        let device = frame_ctx.ctx.device();
        let cmd = frame_ctx.cmd;
        let extent = frame_ctx.render_targets.extent();
        let clear_values = [
            vk::ClearValue {
                color: vk::ClearColorValue {
                    float32: [0.0, 0.0, 0.0, 1.0],
                },
            },
            vk::ClearValue {
                depth_stencil: vk::ClearDepthStencilValue {
                    depth: 0.0,
                    stencil: 0,
                },
            },
        ];

        let rp_info = vk::RenderPassBeginInfo::default()
            .render_pass(self.render_pass)
            .framebuffer(self.framebuffers[frame_ctx.image_index as usize])
            .render_area(vk::Rect2D {
                offset: vk::Offset2D { x: 0, y: 0 },
                extent,
            })
            .clear_values(&clear_values);

        unsafe {
            device.cmd_begin_render_pass(cmd, &rp_info, vk::SubpassContents::INLINE);
            device.cmd_set_viewport(
                cmd,
                0,
                &[vk::Viewport {
                    x: 0.0,
                    y: 0.0,
                    width: extent.width as f32,
                    height: extent.height as f32,
                    min_depth: 0.0,
                    max_depth: 1.0,
                }],
            );
            device.cmd_set_scissor(
                cmd,
                0,
                &[vk::Rect2D {
                    offset: vk::Offset2D { x: 0, y: 0 },
                    extent,
                }],
            );
        }
    }

    pub fn end(&self, frame_ctx: &FrameCtx) {
        unsafe { frame_ctx.ctx.device().cmd_end_render_pass(frame_ctx.cmd) };
    }

    pub fn recreate_swapchain(&mut self, ctx: &VkContext, render_targets: &RenderTargets) {
        for fb in self.framebuffers.drain(..) {
            unsafe {
                ctx.device().destroy_framebuffer(fb, None);
            }
        }

        self.framebuffers = create_framebuffers(ctx, render_targets, self.render_pass);
    }

    pub fn destroy(&mut self, ctx: &VkContext) {
        unsafe { ctx.device().destroy_render_pass(self.render_pass, None) };
        for framebuffer in self.framebuffers.drain(..) {
            unsafe {
                ctx.device().destroy_framebuffer(framebuffer, None);
            }
        }
        unsafe {
            ctx.device()
                .destroy_pipeline_layout(self.entity_pipeline_layout, None);
            ctx.device().destroy_pipeline(self.entity_pipeline, None);
            ctx.device()
                .destroy_descriptor_set_layout(self.world_descriptor_layout, None);
            ctx.device()
                .destroy_descriptor_pool(self.world_descriptor_pool, None);
        }
        self.model_vertices.destroy(ctx);
        for buffer in &mut self.transform_buffers {
            buffer.destroy(ctx);
        }
    }
}

#[repr(u8)]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum EntityPose {
    Standing = 0,
    Gliding = 1,
    Sleeping = 2,
    Swimming = 3,
    SpinAttack = 4,
    Crouching = 5,
    LongJumping = 6,
    Dying = 7,
    Croaking = 8,
    UsingTongue = 9,
    Sitting = 10,
    Roaring = 11,
    Sniffing = 12,
    Emerging = 13,
    Digging = 14,
    Sliding = 15,
    Shooting = 16,
    Inhaling = 17,
}

impl EntityPose {
    pub fn index(self) -> u8 {
        self as u8
    }

    pub fn from_index(value: u8) -> Option<Self> {
        match value {
            0 => Some(Self::Standing),
            1 => Some(Self::Gliding),
            2 => Some(Self::Sleeping),
            3 => Some(Self::Swimming),
            4 => Some(Self::SpinAttack),
            5 => Some(Self::Crouching),
            6 => Some(Self::LongJumping),
            7 => Some(Self::Dying),
            8 => Some(Self::Croaking),
            9 => Some(Self::UsingTongue),
            10 => Some(Self::Sitting),
            11 => Some(Self::Roaring),
            12 => Some(Self::Sniffing),
            13 => Some(Self::Emerging),
            14 => Some(Self::Digging),
            15 => Some(Self::Sliding),
            16 => Some(Self::Shooting),
            17 => Some(Self::Inhaling),
            _ => None,
        }
    }

    pub fn as_str(self) -> &'static str {
        match self {
            EntityPose::Standing => "standing",
            EntityPose::Gliding => "fall_flying",
            EntityPose::Sleeping => "sleeping",
            EntityPose::Swimming => "swimming",
            EntityPose::SpinAttack => "spin_attack",
            EntityPose::Crouching => "crouching",
            EntityPose::LongJumping => "long_jumping",
            EntityPose::Dying => "dying",
            EntityPose::Croaking => "croaking",
            EntityPose::UsingTongue => "using_tongue",
            EntityPose::Sitting => "sitting",
            EntityPose::Roaring => "roaring",
            EntityPose::Sniffing => "sniffing",
            EntityPose::Emerging => "emerging",
            EntityPose::Digging => "digging",
            EntityPose::Sliding => "sliding",
            EntityPose::Shooting => "shooting",
            EntityPose::Inhaling => "inhaling",
        }
    }
}

#[derive(Debug, Clone, Copy)]
pub enum ArmPose {
    Empty,
    Item,
    Block,
    BowAndArrow,
    ThrowSpear,
    CrossbowHold,
    Spyglass,
    TootHorn,
    Brush,
}
