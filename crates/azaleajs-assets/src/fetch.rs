//! Fetching the vanilla client assets (replaces azalea-graphics'
//! `codegen/genassets.py`).
//!
//! [`fetch`] reads Mojang's version manifest, downloads the client jar for a
//! version, checks its sha1 and extracts `assets/minecraft/**` into
//! `<dest>/<version>/`. A marker file makes repeated calls free.

use std::{
    fs,
    io::{self, Read, Write},
    path::{Path, PathBuf},
};

use anyhow::{Context, bail};
use sha1::{Digest, Sha1};

/// Mojang's version manifest.
pub const VERSION_MANIFEST_URL: &str =
    "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json";

/// The Minecraft version azalea speaks, e.g. `26.3`.
pub const MC_VERSION: &str = azalea_protocol::packets::VERSION_NAME;

/// Name of the marker file written once a version was fully extracted.
const MARKER: &str = ".azaleajs-assets-complete";

/// `~/.cache/azaleajs/assets`, the default destination for [`fetch`].
pub fn default_assets_root() -> PathBuf {
    cache_dir().join("assets")
}

/// `~/.cache/azaleajs`.
pub fn cache_dir() -> PathBuf {
    let base = std::env::var_os("XDG_CACHE_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| std::env::home_dir().map(|h| h.join(".cache")))
        .unwrap_or_else(|| PathBuf::from(".cache"));
    base.join("azaleajs")
}

/// The directory [`fetch`] extracts `version` into: `dest/<version>`.
///
/// The renderer loads from `<that>/minecraft`.
pub fn version_dir(dest: &Path, mc_version: &str) -> PathBuf {
    dest.join(mc_version)
}

/// Whether [`fetch`] already completed for this version and destination.
pub fn is_fetched(dest: &Path, mc_version: &str) -> bool {
    version_dir(dest, mc_version).join(MARKER).is_file()
}

/// Download the client jar for `mc_version`, check its sha1 and extract
/// `assets/minecraft/**` into `dest/<mc_version>/minecraft/**`.
///
/// Returns `dest/<mc_version>`. Does nothing (and returns the same path) if a
/// previous call already completed.
pub fn fetch(mc_version: &str, dest: &Path) -> anyhow::Result<PathBuf> {
    let out = version_dir(dest, mc_version);
    if is_fetched(dest, mc_version) {
        return Ok(out);
    }

    let (url, sha1) = client_jar_info(mc_version)?;
    tracing::info!("downloading the {mc_version} client jar from {url}");
    let jar = download_checked(&url, &sha1)?;

    // extract into a temporary dir first so a crash never leaves a half
    // extracted tree that looks complete
    fs::create_dir_all(dest).with_context(|| format!("creating {}", dest.display()))?;
    let tmp = dest.join(format!(".{mc_version}.partial"));
    if tmp.exists() {
        fs::remove_dir_all(&tmp)?;
    }
    let count = extract_assets(&jar, &tmp)?;
    if out.exists() {
        fs::remove_dir_all(&out)?;
    }
    fs::rename(&tmp, &out)?;
    fs::write(
        out.join(MARKER),
        format!("version={mc_version}\nsha1={sha1}\nfiles={count}\n"),
    )?;
    tracing::info!("extracted {count} asset files into {}", out.display());
    Ok(out)
}

/// The client jar's download URL and sha1 for `mc_version`, read from the
/// version manifest.
pub fn client_jar_info(mc_version: &str) -> anyhow::Result<(String, String)> {
    download_info(mc_version, "client")
}

/// The download URL and sha1 of `kind` (`client` or `server`) for
/// `mc_version`, read from the version manifest.
pub fn download_info(mc_version: &str, kind: &str) -> anyhow::Result<(String, String)> {
    let manifest: serde_json::Value = get_json(VERSION_MANIFEST_URL)?;
    let version_url = manifest["versions"]
        .as_array()
        .context("version manifest has no versions")?
        .iter()
        .find(|v| v["id"].as_str() == Some(mc_version))
        .and_then(|v| v["url"].as_str())
        .with_context(|| format!("version {mc_version} is not in the version manifest"))?
        .to_owned();
    let version: serde_json::Value = get_json(&version_url)?;
    let download = &version["downloads"][kind];
    let url = download["url"]
        .as_str()
        .with_context(|| format!("version {mc_version} has no {kind} download"))?;
    let sha1 = download["sha1"]
        .as_str()
        .with_context(|| format!("version {mc_version} has no {kind} sha1"))?;
    Ok((url.to_owned(), sha1.to_owned()))
}

/// Download `url` into memory and fail unless its sha1 is `sha1`.
pub fn download_checked(url: &str, sha1: &str) -> anyhow::Result<Vec<u8>> {
    let mut bytes = Vec::new();
    ureq::get(url)
        .call()
        .with_context(|| format!("GET {url}"))?
        .into_body()
        .into_with_config()
        .limit(1 << 30)
        .reader()
        .read_to_end(&mut bytes)
        .with_context(|| format!("reading {url}"))?;
    let actual = hex::encode(Sha1::digest(&bytes));
    if !actual.eq_ignore_ascii_case(sha1) {
        bail!("sha1 mismatch for {url}: expected {sha1}, got {actual}");
    }
    Ok(bytes)
}

fn get_json(url: &str) -> anyhow::Result<serde_json::Value> {
    let body = ureq::get(url)
        .call()
        .with_context(|| format!("GET {url}"))?
        .into_body()
        .read_to_string()
        .with_context(|| format!("reading {url}"))?;
    serde_json::from_str(&body).with_context(|| format!("parsing {url}"))
}

/// Extract every `assets/minecraft/**` entry of the jar into `out/minecraft/**`.
fn extract_assets(jar: &[u8], out: &Path) -> anyhow::Result<usize> {
    let mut zip = zip::ZipArchive::new(io::Cursor::new(jar)).context("opening the client jar")?;
    let mut count = 0;
    for i in 0..zip.len() {
        let mut entry = zip.by_index(i)?;
        if entry.is_dir() {
            continue;
        }
        // enclosed_name rejects absolute paths and `..`
        let Some(name) = entry.enclosed_name() else {
            continue;
        };
        let Ok(rel) = name.strip_prefix("assets") else {
            continue;
        };
        if !rel.starts_with("minecraft") {
            continue;
        }
        let path = out.join(rel);
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent)?;
        }
        let mut buf = Vec::with_capacity(entry.size() as usize);
        entry.read_to_end(&mut buf)?;
        fs::File::create(&path)
            .with_context(|| format!("creating {}", path.display()))?
            .write_all(&buf)?;
        count += 1;
    }
    if count == 0 {
        bail!("the client jar has no assets/minecraft entries");
    }
    Ok(count)
}
