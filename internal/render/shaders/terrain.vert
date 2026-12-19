#version 450

layout(set = 0, binding = 1) uniform WorldUniform {
    mat4 view_proj;
} world;

layout(location = 0) in vec3 in_pos;
layout(location = 1) in float in_ao;
layout(location = 2) in vec2 in_uv;
layout(location = 3) in vec3 in_tint;

layout(location = 0) out vec2 out_uv;
layout(location = 1) out float out_ao;
layout(location = 2) out vec3 out_tint;

void main() {
    gl_Position = world.view_proj * vec4(in_pos, 1.0);
    out_uv = in_uv;
    out_ao = in_ao / 3.0;
    out_tint = in_tint;
}
