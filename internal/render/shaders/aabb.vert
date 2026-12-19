#version 450

layout(std430, set = 0, binding = 0) readonly buffer Visible {
    uint visible[];
};

layout(set = 0, binding = 1) uniform VisibilityUniform {
    mat4 view_proj;
    vec4 grid_origin_ws;
    int radius;
    int height;
} u;

layout(location = 0) out vec4 out_color;

const int EDGE_CORNERS[24] = int[24](0, 1, 1, 2, 2, 3, 3, 0, 4, 5, 5, 6, 6, 7, 7, 4, 0, 4, 1, 5, 2, 6, 3, 7);

const vec3 UNIT_CORNERS[8] = vec3[8](
    vec3(0.0, 0.0, 0.0), vec3(1.0, 0.0, 0.0), vec3(1.0, 1.0, 0.0), vec3(0.0, 1.0, 0.0),
    vec3(0.0, 0.0, 1.0), vec3(1.0, 0.0, 1.0), vec3(1.0, 1.0, 1.0), vec3(0.0, 1.0, 1.0));

void main() {
    uint chunk = uint(gl_InstanceIndex);
    if (visible[chunk] == 0u) {
        gl_Position = vec4(2.0, 2.0, 2.0, 1.0);
        out_color = vec4(0.0);
        return;
    }

    int side = u.radius * 2 + 1;
    int layer_size = side * side;
    int y = int(chunk) / layer_size;
    int rem = int(chunk) % layer_size;
    ivec3 coord = ivec3(rem % side - u.radius, y, rem / side - u.radius);

    vec3 bmin = u.grid_origin_ws.xyz + vec3(coord) * 16.0;
    int vertex = gl_VertexIndex < 24 ? gl_VertexIndex : 0;
    vec3 world_pos = bmin + 16.0 * UNIT_CORNERS[EDGE_CORNERS[vertex]];

    gl_Position = u.view_proj * vec4(world_pos, 1.0);
    out_color = vec4(1.0, 0.0, 0.0, 1.0);
}
