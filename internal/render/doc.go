// Package render is the Go port of azaleajs-render: a Vulkan view of the world one bot sees, with the bots'
// entities, their paths and a HUD.
//
// The Vulkan side is behind the "render" build tag (go build -tags render), as Rust's renderer is behind the
// render feature; it still builds with CGO_ENABLED=0, loading the Vulkan loader at run time through purego. Without
// the tag, Run returns ErrNoRenderer.
//
// Use it like Rust's render_plugin and run_window:
//
//	hud := render.NewHudBoard()
//	h := render.NewHandle(render.Options{AssetsDir: dir, Width: 1280, Height: 720}, hud, eng)
//	// start bots on eng, from other goroutines
//	err := render.Run(h) // on the main goroutine; returns when the window closes
//
// eng is an *engine.Engine (any Source): NewHandle sets its observer to forward chunk and block updates to the
// mesher. The window follows the bots by name (Tab: next bot, F5: third person, first person, free camera; F1: debug
// panel; F2: section outlines; F3: wireframe; F4: visibility culling off; click grabs the mouse, Esc frees it).
//
// Run renders offscreen, with no window, when AZALEAJS_RENDER_HEADLESS=1 or when DISPLAY and WAYLAND_DISPLAY are
// unset on Linux; that needs Screenshot or ExitAfterFrames. AZALEAJS_RENDER_DEBUG=1 enables the validation layer,
// AZALEAJS_RENDER_TIMESTAMPS=1 the GPU timings in the debug panel, and AZALEAJS_VULKAN_LIBRARY names the loader.
//
// The shaders are GLSL in the shaders package, compiled to committed SPIR-V by a pinned glslang (go generate).
package render
