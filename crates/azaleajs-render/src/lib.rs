//! azaleajs-render: an optional Vulkan window that follows azaleajs bots.
//!
//! Ported from azalea-graphics (<https://github.com/urisinger/azalea-graphics>,
//! MIT, commit b4cd817a; see `LICENSE-azalea-graphics.md`) and brought forward
//! to the vendored azalea (MC 26.3, bevy 0.20).
//!
//! Without the `render` feature this crate only has the HUD data types, so a
//! headless build needs neither Vulkan nor rust-gpu.

mod hud;
pub use hud::{HudBoard, HudInfo, RenderOptions};

#[cfg(feature = "render")]
mod app;
#[cfg(feature = "render")]
mod plugin;
// The Vulkan renderer copied from azalea-graphics keeps helpers and render
// state fields the fork kept for later (dead code), and its Vulkan setup
// functions take many arguments; allow those style lints for that module only.
#[cfg(feature = "render")]
#[allow(
    dead_code,
    clippy::too_many_arguments,
    clippy::type_complexity,
    clippy::needless_range_loop
)]
mod renderer;

#[cfg(feature = "render")]
pub use app::{RenderHandle, render_plugin, run_window};
#[cfg(feature = "render")]
pub use plugin::RenderPlugin;
