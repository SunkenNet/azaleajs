//! The game data the bots plan with, from the vanilla server jar: recipes, loot tables, tags, advancements and
//! villager trades (`data/minecraft/**`), the biome and structure ids, and the English names
//! (`assets/minecraft/lang/en_us.json`). Modern servers no longer send recipes to the client, so the jar is the only
//! source.
//!
//! [`fetch_server_data`] writes one file per version, `<dest>/<version>/server-data.json`, the first time it is asked
//! for; later calls read nothing from the network. The server jar comes from the cache `scripts/server.sh` keeps
//! (`~/.cache/azaleajs/server/<version>/server.jar`), else from Mojang's version manifest (sha1-checked), and is left
//! in that cache.
//!
//! The file keeps the jar's JSON as it is (minified), keyed by its path under `data/minecraft/` without `.json`
//! (`recipe/stick`, `tags/item/planks`, `loot_table/blocks/stone`); what it means is the engine's business
//! (`azaleajs_engine::gamedata`).

use std::{
    fs,
    io::{self, Read},
    path::{Path, PathBuf},
};

use anyhow::{Context, bail};
use serde_json::{Map, Value, json};

use crate::fetch::{cache_dir, download_checked, download_info};

/// Bumped when the file's layout changes, so an old file is built again.
pub const SERVER_DATA_FORMAT: u64 = 1;

/// The folders under `data/minecraft/` kept whole.
const KEPT: &[&str] =
    &["recipe/", "loot_table/", "tags/", "advancement/", "predicate/", "villager_trade/", "trade_set/"];

/// The folders under `data/minecraft/` kept as a list of ids only.
const IDS: &[(&str, &str)] = &[("worldgen/biome/", "biomes"), ("worldgen/structure/", "structures")];

/// `~/.cache/azaleajs/data`, the default destination for [`fetch_server_data`].
pub fn default_data_root() -> PathBuf {
    cache_dir().join("data")
}

/// The file [`fetch_server_data`] writes for `mc_version` under `dest`.
pub fn server_data_file(dest: &Path, mc_version: &str) -> PathBuf {
    dest.join(mc_version).join("server-data.json")
}

/// Where the server jar of `mc_version` is cached: the folder `scripts/server.sh` uses (`$AZALEAJS_CACHE`, else
/// `~/.cache/azaleajs`), so a test server's jar is not downloaded twice.
pub fn server_jar_path(mc_version: &str) -> PathBuf {
    let base =
        std::env::var_os("AZALEAJS_CACHE").map(PathBuf::from).filter(|p| p.is_absolute()).unwrap_or_else(cache_dir);
    base.join("server").join(mc_version).join("server.jar")
}

/// The server jar of `mc_version` from the cache, else downloaded (sha1-checked) and cached.
pub fn server_jar(mc_version: &str) -> anyhow::Result<Vec<u8>> {
    let path = server_jar_path(mc_version);
    let folder = path.parent().context("the server jar's folder")?.to_owned();
    // server.sh writes `.complete` once its download is whole; a jar without it may be half written.
    if path.is_file() && folder.join(".complete").is_file() {
        return fs::read(&path).with_context(|| format!("reading {}", path.display()));
    }
    let (url, sha1) = download_info(mc_version, "server")?;
    tracing::info!("downloading the {mc_version} server jar from {url}");
    let jar = download_checked(&url, &sha1)?;
    fs::create_dir_all(&folder).with_context(|| format!("creating {}", folder.display()))?;
    // per process, so two runs fetching at once do not write into one file
    let partial = folder.join(format!("server.jar.{}.part", std::process::id()));
    fs::write(&partial, &jar)?;
    fs::rename(&partial, &path)?;
    fs::write(folder.join(".complete"), "")?;
    Ok(jar)
}

/// The game data of `mc_version` (the file [`server_data_file`] names), built from the server jar the first time.
/// Returns the file's path.
pub fn fetch_server_data(mc_version: &str, dest: &Path) -> anyhow::Result<PathBuf> {
    let file = server_data_file(dest, mc_version);
    if is_current(&file) {
        return Ok(file);
    }
    let jar = server_jar(mc_version)?;
    let data = extract_server_data(&jar)?;
    let folder = file.parent().context("the data file's folder")?;
    fs::create_dir_all(folder).with_context(|| format!("creating {}", folder.display()))?;
    // Written whole and renamed, so a crash never leaves a file that looks complete (one name per process, so two
    // runs building it at once do not write into one file).
    let partial = folder.join(format!(".server-data.json.{}.partial", std::process::id()));
    fs::write(&partial, serde_json::to_vec(&data)?)?;
    fs::rename(&partial, &file)?;
    tracing::info!("wrote the {mc_version} game data to {}", file.display());
    Ok(file)
}

/// Whether the file exists in this build's format (its first bytes say so; the file is not parsed).
fn is_current(file: &Path) -> bool {
    let Ok(mut opened) = fs::File::open(file) else {
        return false;
    };
    let mut head = [0u8; 64];
    let read = opened.read(&mut head).unwrap_or(0);
    String::from_utf8_lossy(&head[..read]).starts_with(&format!("{{\"format\":{SERVER_DATA_FORMAT},"))
}

/// The game data in a server jar (a bundler jar with the server under `META-INF/versions/`, or a plain server jar):
/// `{ format, version, files: { "<path>": <json> }, biomes: [...], structures: [...], lang: { key: text } }`.
pub fn extract_server_data(jar: &[u8]) -> anyhow::Result<Value> {
    let inner = inner_server_jar(jar)?;
    let bytes = inner.as_deref().unwrap_or(jar);
    let mut zip = zip::ZipArchive::new(io::Cursor::new(bytes)).context("opening the server jar")?;
    let mut files = Map::new();
    let mut ids: Vec<(&str, Vec<String>)> = IDS.iter().map(|(_, key)| (*key, Vec::new())).collect();
    let mut lang = Value::Null;
    let mut version = Value::Null;
    for index in 0..zip.len() {
        let mut entry = zip.by_index(index)?;
        if entry.is_dir() {
            continue;
        }
        let name = entry.name().to_owned();
        if name == "version.json" {
            version = read_json(&mut entry, &name)?.get("id").cloned().unwrap_or(Value::Null);
            continue;
        }
        if name == "assets/minecraft/lang/en_us.json" {
            lang = read_json(&mut entry, &name)?;
            continue;
        }
        let Some(path) = name.strip_prefix("data/minecraft/").and_then(|path| path.strip_suffix(".json")) else {
            continue;
        };
        if let Some(index) = IDS.iter().position(|(prefix, _)| path.starts_with(prefix)) {
            ids[index].1.push(path[IDS[index].0.len()..].to_owned());
            continue;
        }
        if KEPT.iter().any(|prefix| path.starts_with(prefix)) {
            files.insert(path.to_owned(), read_json(&mut entry, &name)?);
        }
    }
    if !files.keys().any(|path| path.starts_with("recipe/")) {
        bail!("the server jar has no data/minecraft/recipe entries");
    }
    // `format` first: is_current reads it from the file's first bytes.
    let mut out = Map::new();
    out.insert("format".to_owned(), json!(SERVER_DATA_FORMAT));
    out.insert("version".to_owned(), version);
    out.insert("files".to_owned(), Value::Object(files));
    for (key, mut list) in ids {
        list.sort();
        out.insert(key.to_owned(), json!(list));
    }
    out.insert("lang".to_owned(), lang);
    Ok(Value::Object(out))
}

/// The server jar inside a bundler jar (`META-INF/versions.list` names it), or None for a jar that is the server.
fn inner_server_jar(jar: &[u8]) -> anyhow::Result<Option<Vec<u8>>> {
    let mut zip = zip::ZipArchive::new(io::Cursor::new(jar)).context("opening the server jar")?;
    let listed = match zip.by_name("META-INF/versions.list") {
        Ok(mut entry) => {
            let mut text = String::new();
            entry.read_to_string(&mut text)?;
            // `<sha256>\t<id>\t<path under META-INF/versions/>`
            text.lines().find_map(|line| line.split('\t').nth(2)).map(|path| format!("META-INF/versions/{path}"))
        }
        Err(_) => None,
    };
    let Some(path) = listed else {
        return Ok(None);
    };
    let mut entry = zip.by_name(&path).with_context(|| format!("the bundler jar has no {path}"))?;
    let mut bytes = Vec::with_capacity(entry.size() as usize);
    entry.read_to_end(&mut bytes)?;
    Ok(Some(bytes))
}

fn read_json(entry: &mut impl Read, name: &str) -> anyhow::Result<Value> {
    let mut bytes = Vec::new();
    entry.read_to_end(&mut bytes)?;
    serde_json::from_slice(&bytes).with_context(|| format!("parsing {name}"))
}
