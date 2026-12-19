#version 450

layout(set = 1, binding = 0) uniform sampler2D textures[1024];

layout(location = 0) in vec2 in_uv;
layout(location = 1) flat in uint in_texture;

layout(location = 0) out vec4 frag_color;

void main() {
    // The index comes from a push constant, so it is dynamically uniform.
    vec4 tex_color = texture(textures[in_texture], in_uv);
    if (tex_color.a < 0.1) {
        discard;
    }
    frag_color = tex_color;
}
