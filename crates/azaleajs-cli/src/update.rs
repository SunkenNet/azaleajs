//! Updates from the project's GitHub releases: a notice on stderr when a newer release is out (checked at most once a
//! day, in the background, never delaying a command), and `azaleajs update`, which replaces this binary with the
//! release's build for the same target after checking it against the release's `SHA256SUMS`.
//!
//! The check is off when `AZALEAJS_NO_UPDATE_CHECK` is set, under CI (`CI`), when stderr is not a terminal, and for
//! the commands that speak a protocol on stdio (`mcp`, `mcp-bridge`, `drive`). A private repository needs a token:
//! `AZALEAJS_GITHUB_TOKEN`, `GITHUB_TOKEN` or `GH_TOKEN`.

use std::io::{IsTerminal, Read};
use std::path::{Path, PathBuf};
use std::thread::JoinHandle;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{Context, Result, bail};
use semver::Version;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

/// The GitHub repository releases come from, `owner/name`.
pub const REPO: &str = env!("AZALEAJS_REPO");
/// The target triple this binary was built for.
pub const TARGET: &str = env!("AZALEAJS_TARGET");
pub const VERSION: &str = env!("CARGO_PKG_VERSION");

const CHECK_EVERY: Duration = Duration::from_secs(24 * 60 * 60);
const CHECK_TIMEOUT: Duration = Duration::from_secs(4);
/// How long a command that ends before the day's check waits for it (once a day, so a quick command stays quick).
const CHECK_GRACE: Duration = Duration::from_millis(1200);
const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(300);
const SUMS: &str = "SHA256SUMS";

/// The release asset that holds this target's binary.
pub fn asset_name() -> String {
    asset_name_for(TARGET)
}

fn asset_name_for(target: &str) -> String {
    let suffix = if target.contains("windows") { ".exe" } else { "" };
    format!("azaleajs-{target}{suffix}")
}

#[derive(Deserialize)]
struct Release {
    tag_name: String,
    html_url: String,
    #[serde(default)]
    assets: Vec<Asset>,
}

#[derive(Deserialize)]
struct Asset {
    name: String,
    /// The API URL, which serves the bytes with `Accept: application/octet-stream` (and takes a token).
    url: String,
}

impl Release {
    fn version(&self) -> Result<Version> {
        parse_version(&self.tag_name)
    }

    fn asset(&self, name: &str) -> Result<&Asset> {
        self.assets
            .iter()
            .find(|asset| asset.name == name)
            .with_context(|| format!("release {} has no {name} (no build for this platform)", self.tag_name))
    }
}

fn parse_version(tag: &str) -> Result<Version> {
    Version::parse(tag.trim_start_matches('v')).with_context(|| format!("release tag {tag} is not a version"))
}

fn current() -> Version {
    Version::parse(VERSION).expect("the package version is semver")
}

fn token() -> Option<String> {
    ["AZALEAJS_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"]
        .iter()
        .find_map(|name| std::env::var(name).ok().filter(|value| !value.trim().is_empty()))
}

fn agent(timeout: Duration) -> ureq::Agent {
    ureq::Agent::config_builder().timeout_global(Some(timeout)).user_agent(format!("azaleajs/{VERSION}")).build().into()
}

fn get(agent: &ureq::Agent, url: &str, accept: &str) -> Result<ureq::http::Response<ureq::Body>> {
    let mut request = agent.get(url).header("Accept", accept).header("X-GitHub-Api-Version", "2022-11-28");
    if let Some(token) = token() {
        request = request.header("Authorization", format!("Bearer {}", token.trim()));
    }
    request.call().with_context(|| format!("GET {url}"))
}

fn release(agent: &ureq::Agent, tag: Option<&str>) -> Result<Release> {
    let url = match tag {
        Some(tag) => {
            let tag = if tag.starts_with('v') { tag.to_owned() } else { format!("v{tag}") };
            format!("https://api.github.com/repos/{REPO}/releases/tags/{tag}")
        }
        None => format!("https://api.github.com/repos/{REPO}/releases/latest"),
    };
    let body = get(agent, &url, "application/vnd.github+json")?.into_body().read_to_string()?;
    serde_json::from_str(&body).with_context(|| format!("parsing {url}"))
}

fn download(agent: &ureq::Agent, asset: &Asset) -> Result<Vec<u8>> {
    let mut bytes = Vec::new();
    get(agent, &asset.url, "application/octet-stream")?
        .into_body()
        .into_with_config()
        .limit(1 << 30)
        .reader()
        .read_to_end(&mut bytes)
        .with_context(|| format!("downloading {}", asset.name))?;
    Ok(bytes)
}

/// The checksum `SHA256SUMS` lists for `name` (`<hex>  <name>` lines, as sha256sum writes them).
fn expected_sum(sums: &str, name: &str) -> Option<String> {
    sums.lines().find_map(|line| {
        let (hash, file) = line.split_once(char::is_whitespace)?;
        (file.trim().trim_start_matches('*') == name).then(|| hash.to_ascii_lowercase())
    })
}

// ---- the notice ----

#[derive(Serialize, Deserialize, Default)]
struct Cache {
    checked_at: u64,
    latest: Option<String>,
}

/// The folder for what azaleajs keeps between runs (the update check, the shell's history).
pub fn cache_dir() -> Option<PathBuf> {
    let base = if cfg!(windows) {
        std::env::var_os("LOCALAPPDATA").map(PathBuf::from)
    } else {
        std::env::var_os("XDG_CACHE_HOME")
            .filter(|dir| !dir.is_empty())
            .map(PathBuf::from)
            .or_else(|| std::env::home_dir().map(|home| home.join(".cache")))
    };
    Some(base?.join("azaleajs"))
}

fn cache_path() -> Option<PathBuf> {
    Some(cache_dir()?.join("update-check.json"))
}

fn now() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|elapsed| elapsed.as_secs()).unwrap_or(0)
}

fn read_cache(path: &Path) -> Cache {
    std::fs::read_to_string(path).ok().and_then(|text| serde_json::from_str(&text).ok()).unwrap_or_default()
}

fn write_cache(path: &Path, cache: &Cache) {
    if let Some(dir) = path.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    if let Ok(text) = serde_json::to_string(cache) {
        let _ = std::fs::write(path, text);
    }
}

/// A background check started with a command, reported when it ends.
pub struct Notice {
    started: Instant,
    cached: Option<Version>,
    fresh: Option<JoinHandle<Option<Version>>>,
}

impl Notice {
    /// Starts the check unless it is off (see the module docs) or ran in the last day.
    pub fn start(interactive: bool) -> Option<Notice> {
        remove_replaced_binary();
        let off = std::env::var_os("AZALEAJS_NO_UPDATE_CHECK").is_some_and(|value| !value.is_empty())
            || std::env::var_os("CI").is_some_and(|value| !value.is_empty())
            || !interactive
            || !std::io::stderr().is_terminal()
            || REPO.is_empty();
        if off {
            return None;
        }
        let path = cache_path()?;
        let cache = read_cache(&path);
        let cached = cache.latest.as_deref().and_then(|latest| Version::parse(latest).ok());
        let due = now().saturating_sub(cache.checked_at) >= CHECK_EVERY.as_secs();
        let fresh = due.then(|| {
            std::thread::spawn(move || {
                let latest = release(&agent(CHECK_TIMEOUT), None).and_then(|release| release.version()).ok();
                // A failed check still counts, so an offline machine is not asked again on every command.
                write_cache(&path, &Cache { checked_at: now(), latest: latest.as_ref().map(ToString::to_string) });
                latest
            })
        });
        Some(Notice { started: Instant::now(), cached, fresh })
    }

    /// Prints the notice when a newer release is known: from this check if it finishes within the grace, else from the
    /// last one (an unfinished check is tried again next time).
    pub fn finish(self) {
        if let Some(handle) = &self.fresh {
            while !handle.is_finished() && self.started.elapsed() < CHECK_GRACE {
                std::thread::sleep(Duration::from_millis(20));
            }
        }
        let fresh = self.fresh.filter(|handle| handle.is_finished()).and_then(|handle| handle.join().ok().flatten());
        if let Some(latest) = fresh.or(self.cached)
            && latest > current()
        {
            eprintln!("\nazaleajs {latest} is available (this is {VERSION}): run `azaleajs update`");
        }
    }
}

// ---- azaleajs update ----

/// `azaleajs update`: `check` only reports; `version` picks a release (default the latest); `force` installs it
/// even when it is not newer.
pub fn update_command(check: bool, version: Option<&str>, force: bool) -> Result<i32> {
    if REPO.is_empty() {
        bail!("this build does not know where its releases are (built without a repository)");
    }
    let agent = agent(DOWNLOAD_TIMEOUT);
    let release = release(&agent, version).context(
        "could not read the release from GitHub (a private repository needs AZALEAJS_GITHUB_TOKEN or GITHUB_TOKEN)",
    )?;
    let target = release.version()?;
    let installed = current();
    if check {
        if target > installed {
            println!("azaleajs {target} is available (this is {installed}): {}", release.html_url);
        } else {
            println!("azaleajs {installed} is up to date");
        }
        return Ok(0);
    }
    if target <= installed && !force && version.is_none() {
        println!("azaleajs {installed} is up to date");
        return Ok(0);
    }

    let name = asset_name();
    let binary = download(&agent, release.asset(&name)?)?;
    let sums = String::from_utf8(download(&agent, release.asset(SUMS)?)?).context("SHA256SUMS is not text")?;
    let expected = expected_sum(&sums, &name).with_context(|| format!("{SUMS} has no line for {name}"))?;
    let actual = hex::encode(Sha256::digest(&binary));
    if actual != expected {
        bail!("checksum mismatch for {name}: {SUMS} says {expected}, the download is {actual}; nothing was changed");
    }

    let exe = std::env::current_exe().and_then(|path| path.canonicalize()).context("finding this binary")?;
    replace(&exe, &binary).with_context(|| {
        format!("replacing {} (if it is not yours to write, run the install script again or use sudo)", exe.display())
    })?;
    println!("azaleajs {installed} -> {target} ({})", exe.display());
    Ok(0)
}

/// Writes the new binary beside the old one and swaps it in. A running binary can be renamed on every platform (Windows
/// included), so the old one is moved aside first where it cannot be overwritten; `<exe>.old` is removed on the next
/// start.
fn replace(exe: &Path, binary: &[u8]) -> Result<()> {
    let dir = exe.parent().context("the binary has no directory")?;
    let staged = dir.join(format!(".azaleajs-update-{}", std::process::id()));
    std::fs::write(&staged, binary)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&staged, std::fs::Permissions::from_mode(0o755))?;
    }
    let result = if cfg!(windows) {
        let old = replaced_path(exe);
        let _ = std::fs::remove_file(&old);
        std::fs::rename(exe, &old).and_then(|()| std::fs::rename(&staged, exe))
    } else {
        std::fs::rename(&staged, exe)
    };
    if result.is_err() {
        let _ = std::fs::remove_file(&staged);
    }
    Ok(result?)
}

fn replaced_path(exe: &Path) -> PathBuf {
    let mut name = exe.as_os_str().to_owned();
    name.push(".old");
    PathBuf::from(name)
}

fn remove_replaced_binary() {
    if cfg!(windows)
        && let Ok(exe) = std::env::current_exe()
    {
        let _ = std::fs::remove_file(replaced_path(&exe));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn asset_names_follow_the_target() {
        assert_eq!(asset_name_for("x86_64-unknown-linux-gnu"), "azaleajs-x86_64-unknown-linux-gnu");
        assert_eq!(asset_name_for("x86_64-pc-windows-msvc"), "azaleajs-x86_64-pc-windows-msvc.exe");
        assert!(asset_name().starts_with("azaleajs-"));
    }

    #[test]
    fn sums_are_found_by_name() {
        let sums = "aa11  azaleajs-x86_64-unknown-linux-gnu\nBB22 *azaleajs-x86_64-pc-windows-msvc.exe\n";
        assert_eq!(expected_sum(sums, "azaleajs-x86_64-unknown-linux-gnu").as_deref(), Some("aa11"));
        assert_eq!(expected_sum(sums, "azaleajs-x86_64-pc-windows-msvc.exe").as_deref(), Some("bb22"));
        assert_eq!(expected_sum(sums, "azaleajs-aarch64-apple-darwin"), None);
    }

    #[test]
    fn tags_parse_with_or_without_v() {
        assert_eq!(parse_version("v1.2.3").unwrap(), Version::new(1, 2, 3));
        assert_eq!(parse_version("0.2.0").unwrap(), Version::new(0, 2, 0));
        assert!(parse_version("nightly").is_err());
        assert!(parse_version("v0.10.0").unwrap() > parse_version("v0.9.9").unwrap());
    }

    #[test]
    fn replace_swaps_the_binary_in_place() {
        let dir =
            Path::new(env!("CARGO_MANIFEST_DIR")).join("../../target/update-test").join(std::process::id().to_string());
        std::fs::create_dir_all(&dir).unwrap();
        let exe = dir.join(if cfg!(windows) { "azaleajs.exe" } else { "azaleajs" });
        std::fs::write(&exe, b"old").unwrap();
        replace(&exe, b"new").unwrap();
        assert_eq!(std::fs::read(&exe).unwrap(), b"new");
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(std::fs::metadata(&exe).unwrap().permissions().mode() & 0o777, 0o755);
        }
        let leftovers: Vec<_> = std::fs::read_dir(&dir)
            .unwrap()
            .filter_map(|entry| entry.ok())
            .filter(|entry| entry.file_name().to_string_lossy().starts_with(".azaleajs-update"))
            .collect();
        assert!(leftovers.is_empty());
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn the_build_knows_its_repository_and_target() {
        assert!(REPO.contains('/'), "{REPO}");
        assert!(!TARGET.is_empty());
    }
}
