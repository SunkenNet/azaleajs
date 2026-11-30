//! Script reloading: a scripts folder is watched (polled every 500 ms), and when a script in it changes, appears or
//! goes, the GOAP domain is loaded again into every running GOAP brain (azaleajs:goap's `__azaleajs_reloadScripts`):
//! its scripted goals, actions, sensors and controllers are replaced, and the brain plans afresh with them.
//!
//! `run --watch` watches its `--scripts` folders on the live run; `mcp` (unless `--no-watch`) watches its scripts
//! folder and reloads into every run it has going.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread::JoinHandle;
use std::time::{Duration, SystemTime};

use anyhow::Result;
use azaleajs_js::Host;
use serde_json::json;

/// How often the folders are looked at.
pub const POLL: Duration = Duration::from_millis(500);
/// How deep under a folder scripts are looked for (a scripts folder has archetypes/, scenarios/, azaleajs/).
const DEPTH: usize = 4;

/// What changed between two looks.
#[derive(Debug, Default, PartialEq, Eq)]
pub struct Changes {
    pub changed: Vec<PathBuf>,
    pub removed: Vec<PathBuf>,
}

impl Changes {
    pub fn is_empty(&self) -> bool {
        self.changed.is_empty() && self.removed.is_empty()
    }
}

fn is_script(path: &Path) -> bool {
    let name = path.file_name().and_then(|name| name.to_str()).unwrap_or_default();
    !name.ends_with(".d.ts") && [".ts", ".mts", ".js", ".mjs"].iter().any(|extension| name.ends_with(extension))
}

fn scan_into(folder: &Path, depth: usize, out: &mut BTreeMap<PathBuf, SystemTime>) {
    let Ok(entries) = std::fs::read_dir(folder) else {
        return;
    };
    for entry in entries.flatten() {
        let path = entry.path();
        let Ok(metadata) = entry.metadata() else {
            continue;
        };
        if metadata.is_dir() {
            if depth > 0 {
                scan_into(&path, depth - 1, out);
            }
        } else if is_script(&path) {
            out.insert(path, metadata.modified().unwrap_or(SystemTime::UNIX_EPOCH));
        }
    }
}

/// Every script under the folders, with when it last changed.
pub fn scan(folders: &[PathBuf]) -> BTreeMap<PathBuf, SystemTime> {
    let mut out = BTreeMap::new();
    for folder in folders {
        scan_into(folder, DEPTH, &mut out);
    }
    out
}

pub fn diff(before: &BTreeMap<PathBuf, SystemTime>, after: &BTreeMap<PathBuf, SystemTime>) -> Changes {
    let mut changes = Changes::default();
    for (path, time) in after {
        if before.get(path) != Some(time) {
            changes.changed.push(path.clone());
        }
    }
    for path in before.keys() {
        if !after.contains_key(path) {
            changes.removed.push(path.clone());
        }
    }
    changes
}

/// A watch on some folders; it stops when dropped.
pub struct Watcher {
    stop: Arc<AtomicBool>,
    thread: Option<JoinHandle<()>>,
}

impl Drop for Watcher {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

/// Watches `folders`, calling `on_change` from its own thread with what changed since the last look.
pub fn watch(folders: Vec<PathBuf>, mut on_change: impl FnMut(&Changes) + Send + 'static) -> Result<Watcher> {
    let stop = Arc::new(AtomicBool::new(false));
    let stopping = stop.clone();
    let thread = std::thread::Builder::new().name("azaleajs-script-watcher".to_owned()).spawn(move || {
        let mut known = scan(&folders);
        while !stopping.load(Ordering::Relaxed) {
            std::thread::sleep(POLL);
            let now = scan(&folders);
            let changes = diff(&known, &now);
            known = now;
            if !changes.is_empty() {
                on_change(&changes);
            }
        }
    })?;
    Ok(Watcher { stop, thread: Some(thread) })
}

/// Loads the changed scripts again on every runtime of `host` and rebuilds the domain of every GOAP brain there.
/// Returns how many brains took it.
pub fn reload_into(host: &Host, changes: &Changes) -> Result<u64> {
    let paths = |list: &[PathBuf]| list.iter().map(|path| path.to_string_lossy().into_owned()).collect::<Vec<_>>();
    let argument = json!({ "changed": paths(&changes.changed), "removed": paths(&changes.removed) });
    let mut updated = 0;
    for index in 0..host.runtimes.len() {
        host.call(index, "__azaleajs_import", json!({ "specifier": "azaleajs:goap" }), Duration::from_secs(30))?;
        let answer = host.call(index, "__azaleajs_reloadScripts", argument.clone(), Duration::from_secs(60))?;
        updated += answer["updated"].as_u64().unwrap_or(0);
    }
    Ok(updated)
}

/// The line printed once the scripts were applied.
pub fn applied_line(changes: &Changes, brains: u64) -> String {
    format!(
        "scripts: {} changed, {} removed; applied to {brains} GOAP brain(s)",
        changes.changed.len(),
        changes.removed.len()
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_look_finds_new_changed_and_removed_scripts() {
        let folder = std::env::current_dir().unwrap().join("../../run/test-watch");
        let _ = std::fs::remove_dir_all(&folder);
        std::fs::create_dir_all(folder.join("archetypes")).unwrap();
        std::fs::write(folder.join("a.ts"), "export class A {}").unwrap();
        std::fs::write(folder.join("types.d.ts"), "").unwrap();
        std::fs::write(folder.join("notes.txt"), "").unwrap();
        let before = scan(std::slice::from_ref(&folder));
        assert_eq!(before.len(), 1, "{before:?}");
        std::fs::write(folder.join("archetypes/b.js"), "export {}").unwrap();
        std::fs::remove_file(folder.join("a.ts")).unwrap();
        let after = scan(std::slice::from_ref(&folder));
        let changes = diff(&before, &after);
        assert_eq!(changes.changed, [folder.join("archetypes/b.js")]);
        assert_eq!(changes.removed, [folder.join("a.ts")]);
        assert!(diff(&after, &after).is_empty());
        std::fs::remove_dir_all(&folder).unwrap();
    }
}
