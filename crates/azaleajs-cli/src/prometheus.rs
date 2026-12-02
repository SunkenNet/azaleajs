//! The Prometheus exporter for `run --prometheus-port`: an HTTP server on every address at that port, one thread
//! answering one request at a time, `/metrics` with the run's metrics (metrics.rs) in Prometheus' text format and
//! anything else with a line saying where they are.

use std::io::{self, Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread::JoinHandle;
use std::time::Duration;

use azaleajs_engine::metrics::Metrics;
use azaleajs_engine::stats::Stats;

/// The exporter's content type (Prometheus' text exposition format 0.0.4).
pub const CONTENT_TYPE: &str = "text/plain; version=0.0.4; charset=utf-8";
/// What any other path answers.
pub const INDEX: &str = "azaleajs; metrics at /metrics";
/// A request's head may be at most this long.
const HEAD_MAX: usize = 16 * 1024;
const POLL: Duration = Duration::from_millis(50);
const CLIENT_TIMEOUT: Duration = Duration::from_secs(5);

/// A running exporter; dropping it stops it.
pub struct Exporter {
    pub address: SocketAddr,
    stop: Arc<AtomicBool>,
    thread: Option<JoinHandle<()>>,
}

impl Exporter {
    /// Listens on 0.0.0.0:`port` (0 picks a free port) and serves `stats`.
    pub fn start(port: u16, stats: Arc<Stats>) -> io::Result<Exporter> {
        let listener = TcpListener::bind(("0.0.0.0", port))?;
        listener.set_nonblocking(true)?;
        let address = listener.local_addr()?;
        let stop = Arc::new(AtomicBool::new(false));
        let stopped = stop.clone();
        let thread = std::thread::Builder::new().name("azaleajs-prometheus".to_owned()).spawn(move || {
            while !stopped.load(Ordering::Relaxed) {
                match listener.accept() {
                    Ok((stream, _)) => {
                        let _ = answer(stream, &stats);
                    }
                    Err(error) if error.kind() == io::ErrorKind::WouldBlock => std::thread::sleep(POLL),
                    Err(_) => std::thread::sleep(POLL),
                }
            }
        })?;
        Ok(Exporter { address, stop, thread: Some(thread) })
    }

    pub fn stop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(thread) = self.thread.take() {
            let _ = thread.join();
        }
    }
}

impl Drop for Exporter {
    fn drop(&mut self) {
        self.stop();
    }
}

/// The path of a request head's first line (`GET /metrics HTTP/1.1`), without its query.
pub fn request_path(head: &str) -> Option<&str> {
    let target = head.lines().next()?.split_whitespace().nth(1)?;
    Some(target.split(['?', '#']).next().unwrap_or(target))
}

/// The response to a request for `path`: status line, headers and body. `/metrics` and anything under it is the
/// metrics, everything else the index line.
pub fn response(path: &str, stats: &Stats) -> Vec<u8> {
    let (content_type, body) = if path.starts_with("/metrics") {
        (CONTENT_TYPE, Metrics::of(stats).prometheus())
    } else {
        ("text/plain; charset=utf-8", INDEX.to_owned())
    };
    let mut out = format!(
        "HTTP/1.1 200 OK\r\nContent-Type: {content_type}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        body.len()
    )
    .into_bytes();
    out.extend_from_slice(body.as_bytes());
    out
}

fn answer(mut stream: TcpStream, stats: &Stats) -> io::Result<()> {
    stream.set_nonblocking(false)?;
    stream.set_read_timeout(Some(CLIENT_TIMEOUT))?;
    stream.set_write_timeout(Some(CLIENT_TIMEOUT))?;
    let mut head = Vec::new();
    let mut buffer = [0u8; 2048];
    while !head.windows(4).any(|window| window == b"\r\n\r\n") && head.len() < HEAD_MAX {
        let read = stream.read(&mut buffer)?;
        if read == 0 {
            break;
        }
        head.extend_from_slice(&buffer[..read]);
    }
    let text = String::from_utf8_lossy(&head);
    let path = request_path(&text).unwrap_or("/").to_owned();
    stream.write_all(&response(&path, stats))?;
    stream.flush()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn paths_and_responses() {
        assert_eq!(request_path("GET /metrics HTTP/1.1\r\nHost: x\r\n\r\n"), Some("/metrics"));
        assert_eq!(request_path("GET /metrics?x=1 HTTP/1.1\r\n\r\n"), Some("/metrics"));
        assert_eq!(request_path(""), None);
        let stats = Stats::new();
        stats.online.store(2, Ordering::Relaxed);
        let metrics = String::from_utf8(response("/metrics", &stats)).unwrap();
        let (head, body) = metrics.split_once("\r\n\r\n").unwrap();
        assert!(head.starts_with("HTTP/1.1 200 OK\r\n"), "{head}");
        assert!(head.contains("Content-Type: text/plain; version=0.0.4; charset=utf-8"), "{head}");
        assert!(head.contains(&format!("Content-Length: {}", body.len())), "{head}");
        // The same text but for this process's CPU and memory, which move between two reads.
        let steady = |text: &str| -> Vec<String> {
            let own = |line: &&str| line.starts_with("azaleajs_cpu_percent ") || line.starts_with("azaleajs_rss_mb ");
            text.lines().filter(|line| !own(line)).map(str::to_owned).collect()
        };
        assert_eq!(steady(body), steady(&Metrics::of(&stats).prometheus()));
        assert!(body.contains("\nazaleajs_in_play 2\n"), "{body}");
        let index = String::from_utf8(response("/", &stats)).unwrap();
        assert!(index.ends_with("\r\n\r\nazaleajs; metrics at /metrics"), "{index}");
    }

    // A real request over a socket, the way Prometheus (or urllib) scrapes it.
    #[test]
    fn it_serves_metrics_over_http() {
        let stats = Arc::new(Stats::new());
        stats.connect_attempts.store(3, Ordering::Relaxed);
        let mut exporter = Exporter::start(0, stats.clone()).expect("exporter");
        let port = exporter.address.port();
        let mut stream = TcpStream::connect(("127.0.0.1", port)).expect("connect");
        stream.write_all(b"GET /metrics HTTP/1.1\r\nHost: localhost\r\nAccept: */*\r\n\r\n").unwrap();
        let mut reply = String::new();
        stream.read_to_string(&mut reply).unwrap();
        assert!(reply.starts_with("HTTP/1.1 200 OK\r\n"), "{reply}");
        assert!(
            reply.contains("# TYPE azaleajs_connect_attempts_total counter\nazaleajs_connect_attempts_total 3\n"),
            "{reply}"
        );
        exporter.stop();
        assert!(
            TcpStream::connect_timeout(&SocketAddr::from(([127, 0, 0, 1], port)), Duration::from_millis(200)).is_err()
        );
    }
}
