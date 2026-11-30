//! The window side: [`render_plugin`] makes the ECS plugin and the handle,
//! [`run_window`] runs winit on the main thread until the window closes.

use std::{
    path::PathBuf,
    sync::{
        Arc,
        atomic::{AtomicBool, AtomicU32, Ordering},
    },
    time::{Duration, Instant},
};

use anyhow::Context;
use azalea::core::position::{ChunkPos, ChunkSectionPos};
use crossbeam::channel::{Receiver, unbounded};
use parking_lot::{Mutex, RwLock};
use raw_window_handle::{HasDisplayHandle, HasWindowHandle};
use winit::{
    application::ApplicationHandler,
    dpi::PhysicalSize,
    event::{DeviceEvent, DeviceId, ElementState, MouseButton, WindowEvent},
    event_loop::{ActiveEventLoop, ControlFlow, EventLoop},
    keyboard::{KeyCode, PhysicalKey},
    window::{CursorGrabMode, Window, WindowId},
};

use crate::{
    HudBoard, RenderOptions,
    plugin::{RenderPlugin, Scene, Shared},
    renderer::{FrameInput, Renderer, SurfaceTarget},
};

/// Frames drawn before the screenshot when only `screenshot` is set.
const DEFAULT_SCREENSHOT_FRAMES: u32 = 300;

pub enum WorldUpdate {
    ChunkAdded(ChunkPos),
    SectionChange(ChunkSectionPos),
    WorldAdded(Arc<RwLock<azalea::world::World>>),
}

/// Renderer settings that aren't part of the public [`RenderOptions`].
pub struct RendererArgs {
    /// Enable the Vulkan validation layers (`AZALEAJS_RENDER_DEBUG=1`).
    pub debug: bool,
    /// Collect GPU timestamps (`AZALEAJS_RENDER_TIMESTAMPS=1`).
    pub timestamps: bool,
    /// The `minecraft` asset directory.
    pub assets: PathBuf,
}

/// The window half of the renderer, returned by [`render_plugin`] and passed
/// to [`run_window`].
pub struct RenderHandle {
    shared: Arc<Shared>,
    world_rx: Receiver<WorldUpdate>,
    opts: RenderOptions,
}

/// Make the ECS plugin and the window handle. Add the plugin to the bot
/// engine's App before `start_ecs_runner`, then call [`run_window`] with the
/// handle on the main thread.
pub fn render_plugin(opts: &RenderOptions, hud: HudBoard) -> (RenderPlugin, RenderHandle) {
    let (world_tx, world_rx) = unbounded();
    let shared = Arc::new(Shared {
        world_tx,
        scene: Mutex::new(Scene::default()),
        follow_cycle: AtomicU32::new(0),
        closed: AtomicBool::new(false),
        hud,
    });
    (
        RenderPlugin {
            shared: shared.clone(),
        },
        RenderHandle {
            shared,
            world_rx,
            opts: opts.clone(),
        },
    )
}

/// Open the window and render until it is closed, or until
/// `exit_after_frames` frames were drawn (saving `screenshot` first, if set).
///
/// Must be called on the main thread (winit). Returns an error if Vulkan,
/// the window or the assets fail, or if the screenshot can't be written.
///
/// Without a display (`DISPLAY` and `WAYLAND_DISPLAY` unset), or with
/// `AZALEAJS_RENDER_HEADLESS=1`, a run with `screenshot` or `exit_after_frames`
/// renders headless instead: same renderer, presenting to a
/// `VK_EXT_headless_surface` instead of a window.
pub fn run_window(handle: RenderHandle) -> anyhow::Result<()> {
    let assets = resolve_assets_dir(&handle.opts.assets_dir)?;
    let exit_after = handle.opts.exit_after_frames.or(handle
        .opts
        .screenshot
        .as_ref()
        .map(|_| DEFAULT_SCREENSHOT_FRAMES));
    let args = RendererArgs {
        debug: env_flag("AZALEAJS_RENDER_DEBUG"),
        timestamps: env_flag("AZALEAJS_RENDER_TIMESTAMPS"),
        assets,
    };

    let has_display = ["WAYLAND_DISPLAY", "DISPLAY"]
        .iter()
        .any(|v| std::env::var_os(v).is_some_and(|v| !v.is_empty()));
    if env_flag("AZALEAJS_RENDER_HEADLESS") || !has_display {
        let Some(frames) = exit_after else {
            anyhow::bail!(
                "no display (DISPLAY and WAYLAND_DISPLAY are unset): a headless render needs a screenshot path or a frame count"
            );
        };
        let result = run_headless(&handle, args, frames);
        handle.shared.closed.store(true, Ordering::Relaxed);
        return result;
    }

    let event_loop = EventLoop::new().context("creating the winit event loop")?;
    event_loop.set_control_flow(ControlFlow::Poll);

    let mut app = WindowApp {
        window: None,
        renderer: None,
        shared: handle.shared.clone(),
        world_rx: handle.world_rx,
        args,
        size: PhysicalSize::new(handle.opts.width.max(1), handle.opts.height.max(1)),
        screenshot: handle.opts.screenshot.clone(),
        exit_after,
        frames: 0,
        last_frame_time: Instant::now(),
        mouse_grabbed: false,
        error: None,
    };
    let run = event_loop.run_app(&mut app);
    handle.shared.closed.store(true, Ordering::Relaxed);
    if let Some(err) = app.error.take() {
        return Err(err);
    }
    run.context("running the winit event loop")?;
    Ok(())
}

fn env_flag(name: &str) -> bool {
    std::env::var(name).is_ok_and(|v| !v.is_empty() && v != "0")
}

/// Accept either the directory `azaleajs_assets::fetch` returned or its
/// `minecraft/` child.
fn resolve_assets_dir(dir: &std::path::Path) -> anyhow::Result<PathBuf> {
    for candidate in [dir.join("minecraft"), dir.to_path_buf()] {
        if candidate.join("blockstates").is_dir() {
            return Ok(candidate);
        }
    }
    anyhow::bail!(
        "{} doesn't contain the client assets (expected minecraft/blockstates); run `azaleajs assets fetch`",
        dir.display()
    )
}

/// Read the scene the ECS published and draw one frame of it.
fn draw_one_frame(
    renderer: &mut Renderer,
    shared: &Shared,
    world_rx: &Receiver<WorldUpdate>,
    window: Option<&Window>,
    dt: Duration,
    capture: bool,
) -> Option<image::RgbaImage> {
    let scene = shared.scene.lock().clone();
    let hud = scene
        .followed
        .as_ref()
        .and_then(|f| shared.hud.read().get(&f.name).cloned());

    renderer.update(dt, &scene);
    renderer.maybe_recreate();
    renderer.run_ui(window, &scene, hud.as_ref(), dt.as_secs_f64() * 1000.0);
    let captured = renderer.draw_frame(
        world_rx,
        FrameInput {
            scene: &scene,
            hud: hud.as_ref(),
            capture,
        },
    );
    renderer.maybe_recreate();
    captured
}

fn save_screenshot(
    captured: Option<image::RgbaImage>,
    path: &std::path::Path,
) -> anyhow::Result<()> {
    let img = captured.context("the last frame could not be captured")?;
    if let Some(dir) = path.parent()
        && !dir.as_os_str().is_empty()
    {
        std::fs::create_dir_all(dir)?;
    }
    img.save(path)
        .with_context(|| format!("writing {}", path.display()))?;
    tracing::info!("saved screenshot to {}", path.display());
    Ok(())
}

/// Render `frames` frames without a window, at about 60 per second, then
/// save the screenshot (if any).
fn run_headless(handle: &RenderHandle, args: RendererArgs, frames: u32) -> anyhow::Result<()> {
    let size = PhysicalSize::new(handle.opts.width.max(1), handle.opts.height.max(1));
    let mut renderer = Renderer::new(SurfaceTarget::Headless, size, None, &args)
        .context("creating the headless renderer")?;
    let frame_time = Duration::from_micros(16_667);
    let mut last = Instant::now();
    let mut captured = None;
    for frame in 1..=frames {
        let now = Instant::now();
        let dt = now - last;
        last = now;
        let capture = frame == frames && handle.opts.screenshot.is_some();
        captured = draw_one_frame(
            &mut renderer,
            &handle.shared,
            &handle.world_rx,
            None,
            dt,
            capture,
        );
        if let Some(rest) = frame_time.checked_sub(now.elapsed()) {
            std::thread::sleep(rest);
        }
    }
    renderer.destroy();
    if let Some(path) = &handle.opts.screenshot {
        save_screenshot(captured, path)?;
    }
    Ok(())
}

struct WindowApp {
    window: Option<Window>,
    renderer: Option<Renderer>,
    shared: Arc<Shared>,
    world_rx: Receiver<WorldUpdate>,
    args: RendererArgs,
    size: PhysicalSize<u32>,
    screenshot: Option<PathBuf>,
    exit_after: Option<u32>,
    frames: u32,
    last_frame_time: Instant,
    mouse_grabbed: bool,
    error: Option<anyhow::Error>,
}

impl WindowApp {
    fn fail(&mut self, event_loop: &ActiveEventLoop, err: anyhow::Error) {
        tracing::error!("render window: {err:#}");
        self.error = Some(err);
        self.close(event_loop);
    }

    fn close(&mut self, event_loop: &ActiveEventLoop) {
        self.shared.closed.store(true, Ordering::Relaxed);
        if let Some(renderer) = &mut self.renderer {
            renderer.destroy();
        }
        self.renderer = None;
        self.window = None;
        event_loop.exit();
    }

    fn redraw(&mut self, event_loop: &ActiveEventLoop) {
        let (Some(renderer), Some(window)) = (&mut self.renderer, &self.window) else {
            return;
        };
        let now = Instant::now();
        let dt = now - self.last_frame_time;
        self.last_frame_time = now;

        self.frames += 1;
        let last_frame = self.exit_after.is_some_and(|n| self.frames >= n);
        let capture = last_frame && self.screenshot.is_some();
        let captured = draw_one_frame(
            renderer,
            &self.shared,
            &self.world_rx,
            Some(window),
            dt,
            capture,
        );

        if last_frame {
            if let Some(path) = &self.screenshot
                && let Err(e) = save_screenshot(captured, path)
            {
                return self.fail(event_loop, e);
            }
            self.close(event_loop);
        }
    }
}

impl ApplicationHandler for WindowApp {
    fn resumed(&mut self, event_loop: &ActiveEventLoop) {
        if self.window.is_some() {
            return;
        }
        let attrs = Window::default_attributes()
            .with_title("azaleajs")
            .with_inner_size(self.size);
        let window = match event_loop.create_window(attrs) {
            Ok(w) => w,
            Err(e) => {
                return self.fail(
                    event_loop,
                    anyhow::Error::new(e).context("creating the window"),
                );
            }
        };

        let renderer = (|| {
            let window_handle = window.window_handle()?;
            let display_handle = window.display_handle()?;
            Renderer::new(
                SurfaceTarget::Window {
                    window: &window_handle,
                    display: &display_handle,
                },
                window.inner_size(),
                Some(event_loop),
                &self.args,
            )
        })();
        match renderer {
            Ok(r) => {
                self.renderer = Some(r);
                self.window = Some(window);
            }
            Err(e) => self.fail(event_loop, e.context("creating the renderer")),
        }
    }

    fn suspended(&mut self, _: &ActiveEventLoop) {
        if let Some(renderer) = &mut self.renderer {
            renderer.destroy();
        }
        self.renderer = None;
        self.window = None;
    }

    fn window_event(&mut self, event_loop: &ActiveEventLoop, _: WindowId, event: WindowEvent) {
        let mut egui_consumed = false;
        if let (Some(renderer), Some(window)) = (&mut self.renderer, &self.window)
            && !self.mouse_grabbed
        {
            egui_consumed = renderer.handle_egui_event(window, &event);
        }
        if egui_consumed {
            return;
        }

        match event {
            WindowEvent::CloseRequested => self.close(event_loop),
            WindowEvent::Resized(size) => {
                if let Some(renderer) = &mut self.renderer {
                    renderer.resize(size);
                }
            }
            WindowEvent::RedrawRequested => self.redraw(event_loop),
            WindowEvent::KeyboardInput { event, .. } => {
                let PhysicalKey::Code(code) = event.physical_key else {
                    return;
                };
                if event.state == ElementState::Pressed && !event.repeat {
                    match code {
                        KeyCode::Tab => {
                            self.shared.follow_cycle.fetch_add(1, Ordering::Relaxed);
                            return;
                        }
                        KeyCode::Escape => {
                            if let Some(window) = &self.window
                                && window.set_cursor_grab(CursorGrabMode::None).is_ok()
                            {
                                window.set_cursor_visible(true);
                                self.mouse_grabbed = false;
                            }
                            return;
                        }
                        _ => {}
                    }
                }
                if let Some(renderer) = &mut self.renderer {
                    renderer.process_keyboard(code, event.state);
                }
            }
            WindowEvent::MouseWheel { delta, .. } => {
                if let Some(renderer) = &mut self.renderer {
                    renderer.handle_mouse_scroll(&delta);
                }
            }
            WindowEvent::MouseInput { state, button, .. } => {
                if let Some(window) = &self.window
                    && button == MouseButton::Left
                    && state == ElementState::Pressed
                    && window
                        .set_cursor_grab(CursorGrabMode::Locked)
                        .or_else(|_| window.set_cursor_grab(CursorGrabMode::Confined))
                        .is_ok()
                {
                    self.mouse_grabbed = true;
                    window.set_cursor_visible(false);
                }
            }
            _ => {}
        }
    }

    fn device_event(&mut self, _: &ActiveEventLoop, _: DeviceId, event: DeviceEvent) {
        if !self.mouse_grabbed {
            return;
        }
        if let (Some(renderer), DeviceEvent::MouseMotion { delta }) = (&mut self.renderer, event) {
            renderer.handle_mouse(delta.0, delta.1);
        }
    }

    fn about_to_wait(&mut self, _: &ActiveEventLoop) {
        if let Some(window) = &self.window {
            window.request_redraw();
        }
    }

    fn exiting(&mut self, _: &ActiveEventLoop) {
        self.shared.closed.store(true, Ordering::Relaxed);
        if let Some(renderer) = &mut self.renderer {
            renderer.destroy();
            self.renderer = None;
        }
    }
}
