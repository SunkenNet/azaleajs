use std::{collections::BTreeMap, path::PathBuf, sync::Arc};

use parking_lot::RwLock;

/// How the render window is opened.
#[derive(Clone, Debug)]
pub struct RenderOptions {
    /// The extracted client assets: the directory `azaleajs_assets::fetch`
    /// returned (it contains `minecraft/`), or that `minecraft/` directory.
    pub assets_dir: PathBuf,
    /// Save a PNG of the frame here once `exit_after_frames` frames were
    /// drawn, then close the window.
    pub screenshot: Option<PathBuf>,
    /// Close the window after this many frames. Defaults to 300 when only
    /// `screenshot` is set.
    pub exit_after_frames: Option<u32>,
    pub width: u32,
    pub height: u32,
}

/// What the HUD shows for one bot.
#[derive(Clone, Default, Debug)]
pub struct HudInfo {
    pub name: String,
    pub archetype: String,
    pub step: String,
    pub health: f32,
    pub food: u32,
    pub perception: Vec<String>,
    /// The bot's current path, drawn as a line in the world.
    pub path: Vec<[f64; 3]>,
}

/// HUD info for every bot, keyed by bot username. The engine writes it; the
/// render window reads the entry of the bot it follows.
pub type HudBoard = Arc<RwLock<BTreeMap<String, HudInfo>>>;
