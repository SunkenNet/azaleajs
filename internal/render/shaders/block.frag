#version 450

layout(set = 0, binding = 0) uniform sampler2D block_atlas;

layout(location = 0) in vec2 in_uv;
layout(location = 1) in float in_ao;
layout(location = 2) in vec3 in_tint;

layout(location = 0) out vec4 frag_color;

void main() {
    vec4 tex_color = texture(block_atlas, in_uv);
    if (tex_color.a < 0.1) {
        discard;
    }
    frag_color = vec4(tex_color.rgb * in_tint * in_ao, tex_color.a);
}
