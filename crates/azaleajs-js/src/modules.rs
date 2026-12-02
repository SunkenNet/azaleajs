//! Where `import` finds modules.
//!
//! Resolution order for a specifier:
//! 1. A few package names are aliases of bundled `azaleajs:` modules: Node's `events`, `fs` and `path`.
//! 2. `azaleajs:<path>` is a bundled module: `azaleajs:archetypes/<x>` and `azaleajs:scenarios/<x>` are `js/archetypes/<x>` and
//!    `js/scenarios/<x>`; anything else is `js/azaleajs/<path>`. Each `--scripts` folder is searched first, with the
//!    same layout (`<dir>/archetypes/miner.js` overrides `azaleajs:archetypes/miner`, `<dir>/azaleajs/player.js` overrides
//!    `azaleajs:player`), so a user can replace any bundled module.
//! 3. Relative (`./x`, `../x`) and absolute paths are files on disk, relative to the importing module. A missing
//!    extension tries `.js`, `.mjs`, `.ts`, `.mts`, then `/index.js`.
//!
//! TypeScript (`.ts`, `.mts`) is stripped to JavaScript as it loads; `.json` files load as a default export.

use std::path::{Path, PathBuf};
use std::sync::Arc;

use include_dir::{Dir, include_dir};
use parking_lot::RwLock;
use rquickjs::loader::{ImportAttributes, Loader, Resolver};
use rquickjs::module::Declared;
use rquickjs::{Ctx, Error, Module, Result};

use crate::ts;

/// Every bundled script, compiled into the binary.
pub static BUNDLED: Dir<'_> = include_dir!("$CARGO_MANIFEST_DIR/../../js");

const EXTENSIONS: &[&str] = &["", ".js", ".mjs", ".ts", ".mts", "/index.js", "/index.mjs", "/index.ts"];

/// Package names that map to bundled modules.
pub fn alias(name: &str) -> Option<&'static str> {
    Some(match name {
        "events" | "node:events" => "azaleajs:events",
        "fs" | "node:fs" => "azaleajs:fs",
        "path" | "node:path" => "azaleajs:path",
        _ => return None,
    })
}

/// The bundled path of a `azaleajs:` specifier (without extension), e.g. `archetypes/miner` or `azaleajs/player`.
pub fn bundled_path(specifier: &str) -> Option<String> {
    let rest = specifier.strip_prefix("azaleajs:")?;
    if rest.starts_with("archetypes/")
        || rest.starts_with("scenarios/")
        || rest.starts_with("goals/")
        || rest.starts_with("reactions/")
        || rest.starts_with("classes/")
        || rest.starts_with("types/")
        || rest.starts_with("examples/")
    {
        return Some(rest.to_owned());
    }
    Some(format!("azaleajs/{rest}"))
}

/// Reads a bundled file by its path relative to `js/` with any of the known extensions.
pub fn bundled_source(path: &str) -> Option<(String, String)> {
    for extension in EXTENSIONS {
        let candidate = format!("{path}{extension}");
        if let Some(file) = BUNDLED.get_file(&candidate)
            && let Some(text) = file.contents_utf8()
        {
            return Some((candidate, text.to_owned()));
        }
    }
    None
}

/// Every bundled script under a folder of `js/` (e.g. `archetypes`, `goals` with its facet folders), as (path without
/// extension, source). Files that are not scripts (`goals/unreached.txt`) are left out.
pub fn bundled_folder(folder: &str) -> Vec<(String, String)> {
    fn walk(dir: &Dir<'static>, out: &mut Vec<(String, String)>) {
        for file in dir.files() {
            let path = file.path().to_string_lossy().to_string();
            if ![".js", ".mjs", ".ts", ".mts"].iter().any(|extension| path.ends_with(extension))
                || path.ends_with(".d.ts")
            {
                continue;
            }
            let Some(text) = file.contents_utf8() else {
                continue;
            };
            let stem = path.rsplit_once('.').map(|(stem, _)| stem.to_owned()).unwrap_or(path.clone());
            out.push((stem, text.to_owned()));
        }
        for sub in dir.dirs() {
            walk(sub, out);
        }
    }
    let mut out = Vec::new();
    if let Some(dir) = BUNDLED.get_dir(folder) {
        walk(dir, &mut out);
    }
    out.sort();
    out
}

/// A bundled text file by its path relative to `js/` (`goals/unreached.txt`), or None.
pub fn bundled_text(path: &str) -> Option<String> {
    BUNDLED.get_file(path).and_then(|file| file.contents_utf8()).map(str::to_owned)
}

fn existing_file(base: &Path) -> Option<PathBuf> {
    for extension in EXTENSIONS {
        let candidate = PathBuf::from(format!("{}{extension}", base.display()));
        if candidate.is_file() {
            return Some(candidate);
        }
    }
    None
}

/// The folders searched before the bundled scripts (shared so the MCP can add one at run time).
#[derive(Clone, Default)]
pub struct ScriptDirs(pub Arc<RwLock<Vec<PathBuf>>>);

/// Resolves specifiers to module names: `azaleajs:<path>` for bundled modules (or the overriding file's absolute
/// path), and absolute file paths for files.
pub struct ScriptResolver {
    pub dirs: ScriptDirs,
    pub cwd: PathBuf,
}

impl ScriptResolver {
    pub fn resolve_name(&self, base: &str, name: &str) -> std::result::Result<String, String> {
        // `<file>?reload=<n>`: the file under a new module name, so a changed script loads again (QuickJS keeps a
        // module by its name); the watcher's reload asks for it (azaleajs:goap `reloadScripts`).
        if let Some((file, reload)) = name.split_once("?reload=")
            && reload.bytes().all(|byte| byte.is_ascii_digit())
        {
            return Ok(format!("{}?reload={reload}", self.resolve_name(base, file)?));
        }
        let name = alias(name).unwrap_or(name);
        if let Some(path) = bundled_path(name) {
            for dir in self.dirs.0.read().iter() {
                if let Some(file) = existing_file(&dir.join(&path)) {
                    return Ok(file.to_string_lossy().to_string());
                }
            }
            if bundled_source(&path).is_some() {
                return Ok(format!("azaleajs:{}", path.strip_prefix("azaleajs/").unwrap_or(&path)));
            }
            return Err(format!("no bundled module `{name}`"));
        }
        let path = Path::new(name);
        let candidate = if path.is_absolute() {
            path.to_path_buf()
        } else if name.starts_with("./") || name.starts_with("../") {
            let base_dir = if base.starts_with("azaleajs:") || base.is_empty() || base == "<eval>" {
                self.cwd.clone()
            } else {
                Path::new(base).parent().map(Path::to_path_buf).unwrap_or(self.cwd.clone())
            };
            base_dir.join(name)
        } else {
            return Err(format!(
                "cannot import `{name}`: only `azaleajs:` modules, `events`, `fs`, `path` and file paths can be imported"
            ));
        };
        match existing_file(&candidate) {
            Some(file) => Ok(normalize(&file).to_string_lossy().to_string()),
            None => Err(format!("no module `{name}` (looked for {})", candidate.display())),
        }
    }
}

fn normalize(path: &Path) -> PathBuf {
    std::fs::canonicalize(path).unwrap_or_else(|_| path.to_path_buf())
}

impl Resolver for ScriptResolver {
    fn resolve<'js>(
        &mut self,
        ctx: &Ctx<'js>,
        base: &str,
        name: &str,
        _attributes: Option<ImportAttributes<'js>>,
    ) -> Result<String> {
        self.resolve_name(base, name).map_err(|message| {
            let _ = ctx;
            Error::new_resolving_message(base, name, message)
        })
    }
}

/// Loads module source for a resolved name, stripping TypeScript and wrapping JSON.
pub struct ScriptLoader;

/// The JavaScript source of a resolved module name.
pub fn module_source(name: &str) -> std::result::Result<String, String> {
    let name = name.split_once("?reload=").map(|(file, _)| file).unwrap_or(name);
    let (path, text) = if let Some(rest) = name.strip_prefix("azaleajs:") {
        let bundled = bundled_path(name).unwrap_or_else(|| format!("azaleajs/{rest}"));
        bundled_source(&bundled).ok_or_else(|| format!("no bundled module `{name}`"))?
    } else {
        let text = std::fs::read_to_string(name).map_err(|error| format!("could not read {name}: {error}"))?;
        (name.to_owned(), text)
    };
    if path.ends_with(".json") {
        return Ok(format!("export default {};", text));
    }
    if ts::is_typescript(&path) {
        return ts::strip_types(&path, &text).map_err(|error| format!("{error:#}"));
    }
    Ok(text)
}

impl Loader for ScriptLoader {
    fn load<'js>(
        &mut self,
        ctx: &Ctx<'js>,
        name: &str,
        _attributes: Option<ImportAttributes<'js>>,
    ) -> Result<Module<'js, Declared>> {
        let source = module_source(name).map_err(|message| Error::new_loading_message(name, message))?;
        Module::declare(ctx.clone(), name, source)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bundled_names() {
        assert_eq!(bundled_path("azaleajs:player").as_deref(), Some("azaleajs/player"));
        assert_eq!(bundled_path("azaleajs:archetypes/miner").as_deref(), Some("archetypes/miner"));
        assert_eq!(alias("node:fs"), Some("azaleajs:fs"));
        assert_eq!(alias("mineflayer"), None, "there is no mineflayer layer: scripts use azaleajs:client");
        assert!(bundled_source("azaleajs/runtime").is_some(), "the runtime module is bundled");
    }

    #[test]
    fn a_reload_is_the_same_file_under_a_new_name() {
        let dir = std::env::current_dir().unwrap().join("../../run/test-reload");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(dir.join("domain.ts"), "export const x: number = 1;").unwrap();
        let resolver = ScriptResolver { dirs: ScriptDirs::default(), cwd: dir.clone() };
        let file = resolver.resolve_name("", "./domain.ts").unwrap();
        let reloaded = resolver.resolve_name("", &format!("{file}?reload=3")).unwrap();
        assert_eq!(reloaded, format!("{file}?reload=3"));
        assert_eq!(module_source(&reloaded).unwrap(), module_source(&file).unwrap());
        // A relative import from the reloaded module resolves beside it.
        assert_eq!(resolver.resolve_name(&reloaded, "./domain.ts").unwrap(), file);
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn overrides_come_first() {
        let dir = std::env::temp_dir().join(format!("azaleajs-js-override-{}", std::process::id()));
        std::fs::create_dir_all(dir.join("archetypes")).unwrap();
        std::fs::write(dir.join("archetypes/idler.js"), "export default 1;").unwrap();
        let resolver = ScriptResolver { dirs: ScriptDirs(Arc::new(RwLock::new(vec![dir.clone()]))), cwd: dir.clone() };
        let resolved = resolver.resolve_name("", "azaleajs:archetypes/idler").unwrap();
        assert!(resolved.ends_with("archetypes/idler.js"), "{resolved}");
        let bundled = resolver.resolve_name("", "azaleajs:archetypes/wanderer").unwrap();
        assert_eq!(bundled, "azaleajs:archetypes/wanderer");
        assert!(resolver.resolve_name("", "left-pad").is_err());
        std::fs::remove_dir_all(dir).unwrap();
    }
}
