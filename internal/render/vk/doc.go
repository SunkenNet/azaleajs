// Package vk is a hand-written Vulkan 1.1 binding for the renderer: the structs, constants and commands it uses,
// called through purego (no cgo), so a CGO_ENABLED=0 build can render. Without the render build tag it is empty.
// Structs follow the C layout on 64-bit targets; pointer fields are Go pointers, kept alive by the struct for the
// length of the call.
package vk
