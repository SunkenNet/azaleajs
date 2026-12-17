//! Private per-player RPC endpoint for the CPU Bedrock backend.
use std::fs::{self, File};
use std::io::{BufRead, BufReader, Write};
use std::net::{Ipv4Addr, TcpStream};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::thread;
use std::time::{Duration, Instant};

use anyhow::{Context, Result, bail, ensure};
use base64::Engine;
use serde_json::{Value, json};

fn cache() -> Result<PathBuf> {
    let root = std::env::var_os("XDG_CACHE_HOME")
        .map(PathBuf::from)
        .or_else(|| {
            std::env::var_os("HOME")
                .or_else(|| std::env::var_os("USERPROFILE"))
                .map(|home| PathBuf::from(home).join(".cache"))
        })
        .context("set XDG_CACHE_HOME or HOME for Bedrock")?;
    Ok(root.join("azaleajs/bedrock"))
}

pub fn binary() -> Result<PathBuf> {
    let path = match std::env::var_os("AZALEAJS_BEDROCK_CLIENT") {
        Some(path) => PathBuf::from(path),
        None => PathBuf::from(
            fs::read_to_string(cache()?.join("headless-path"))
                .context("Bedrock needs scripts/build-bedrock.sh or AZALEAJS_BEDROCK_CLIENT")?
                .trim(),
        ),
    };
    ensure!(path.is_file(), "missing Bedrock client at {}", path.display());
    Ok(path)
}

struct ChildGuard(Child);
impl Drop for ChildGuard {
    fn drop(&mut self) {
        if self.0.try_wait().ok().flatten().is_none() {
            let _ = self.0.kill();
            let _ = self.0.wait();
        }
    }
}

pub struct Control {
    stream: BufReader<TcpStream>,
    sequence: u64,
    token: String,
    child: ChildGuard,
    profile: tempfile::TempDir,
    log_path: PathBuf,
}

impl Control {
    pub fn launch(binary: &Path, name: &str, address: &str, stop: &std::sync::atomic::AtomicBool) -> Result<Self> {
        let root = cache()?;
        fs::create_dir_all(&root)?;
        let profile = tempfile::Builder::new().prefix("bot-").tempdir_in(fs::canonicalize(&root)?)?;
        let endpoint = profile.path().join("endpoint.json");
        let log_path = root.join(format!("{}.log", profile.path().file_name().unwrap().to_string_lossy()));
        let log = File::create(&log_path)?;
        let mut command = Command::new(binary);
        let mut child = ChildGuard(
            command
                .args(["-address", address, "-name", name])
                .arg("-endpoint")
                .arg(&endpoint)
                .stdin(Stdio::null())
                .stdout(log.try_clone()?)
                .stderr(log)
                .spawn()
                .with_context(|| format!("launching {}", binary.display()))?,
        );
        let deadline = Instant::now() + Duration::from_secs(60);
        while !endpoint.exists() {
            ensure!(!stop.load(std::sync::atomic::Ordering::Relaxed), "cancelled");
            if let Some(status) = child.0.try_wait()? {
                bail!("Bedrock exited ({status}), see {}", log_path.display());
            }
            ensure!(Instant::now() < deadline, "no Bedrock control endpoint, see {}", log_path.display());
            thread::sleep(Duration::from_millis(50));
        }
        let file: Value = serde_json::from_slice(&fs::read(&endpoint)?)?;
        ensure!(file["pid"] == child.0.id(), "unexpected Bedrock endpoint owner");
        let port = u16::try_from(file["port"].as_u64().context("missing port")?)?;
        let token = file["token"].as_str().context("missing control token")?.to_owned();
        let stream = TcpStream::connect((Ipv4Addr::LOCALHOST, port))?;
        stream.set_nodelay(true)?;
        stream.set_read_timeout(Some(Duration::from_secs(30)))?;
        stream.set_write_timeout(Some(Duration::from_secs(5)))?;
        Ok(Self { stream: BufReader::new(stream), sequence: 0, token, child, profile, log_path })
    }

    pub fn call(&mut self, request: Value) -> Result<Value> {
        self.exchange(request).with_context(|| format!("Bedrock control, see {}", self.log_path.display()))
    }

    fn exchange(&mut self, mut request: Value) -> Result<Value> {
        self.sequence += 1;
        request["id"] = json!(self.sequence);
        request["token"] = json!(self.token);
        writeln!(self.stream.get_mut(), "{request}")?;
        let mut line = String::new();
        ensure!(self.stream.read_line(&mut line)? > 0, "Bedrock control channel closed");
        let mut reply: Value = serde_json::from_str(&line)?;
        ensure!(reply["id"] == self.sequence, "Bedrock reply out of sequence");
        ensure!(reply["ok"] == true, "Bedrock: {}", reply["error"]);
        Ok(reply["result"].take())
    }

    pub fn screenshot(&mut self, args: &Value) -> Result<Value> {
        let raw = self.profile.path().join("frame.png");
        let shot = self.call(json!({"cmd":"screenshot","path":raw,"trace":args["trace"] == true}))?;
        let bytes = fs::read(raw)?;
        let image = image::load_from_memory(&bytes)?;
        let width = args["width"].as_u64().unwrap_or(image.width() as u64).clamp(16, 1920) as u32;
        let height = args["height"].as_u64().unwrap_or(image.height() as u64).clamp(16, 1080) as u32;
        let png = if (width, height) == (image.width(), image.height()) {
            bytes
        } else {
            let mut buf = std::io::Cursor::new(Vec::new());
            image
                .resize_exact(width, height, image::imageops::FilterType::Triangle)
                .write_to(&mut buf, image::ImageFormat::Png)?;
            buf.into_inner()
        };
        let path = args["path"].as_str();
        if let Some(path) = path {
            let path = Path::new(path);
            ensure!(path.extension().is_some_and(|e| e == "png"), "expected a .png path");
            if let Some(parent) = path.parent() {
                fs::create_dir_all(parent)?;
            }
            fs::write(path, &png)?;
        }
        Ok(json!({"png":base64::engine::general_purpose::STANDARD.encode(png),
            "width":width,"height":height,"path":path,"textured":true,"renderer":"bedrock","actors":shot["actors"]}))
    }
}

impl Drop for Control {
    fn drop(&mut self) {
        let _ = self.stream.get_ref().set_read_timeout(Some(Duration::from_secs(1)));
        if self.call(json!({"cmd":"quit"})).is_ok() {
            let until = Instant::now() + Duration::from_secs(4);
            while Instant::now() < until && matches!(self.child.0.try_wait(), Ok(None)) {
                thread::sleep(Duration::from_millis(40));
            }
        }
    }
}
