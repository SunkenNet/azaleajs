#version 450

layout(set = 0, binding = 0) uniform WorldUniform {
    mat4 view_proj;
} world;

layout(std430, set = 0, binding = 1) readonly buffer Transforms {
    mat4 transforms[];
};

layout(push_constant) uniform PushConstants {
    uint texture_index;
    uint transform_offset;
} pc;

layout(location = 0) in vec3 in_pos;
layout(location = 1) in uint in_transform_id;
layout(location = 2) in vec2 in_uv;

layout(location = 0) out vec2 out_uv;
layout(location = 1) flat out uint out_texture;

void main() {
    gl_Position = world.view_proj * transforms[in_transform_id + pc.transform_offset] * vec4(in_pos, 1.0);
    out_uv = in_uv;
    out_texture = pc.texture_index;
}
