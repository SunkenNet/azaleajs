//! Diagnostics for scale runs (`AZALEAJS_DIAG=1`): every 5 s a line on stderr with the queues between the engines and
//! the runtimes and where the runtimes' time goes. Off, every hook is one relaxed load.

use std::cell::RefCell;
use std::collections::HashMap;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::{Duration, Instant};

use parking_lot::Mutex;

pub fn enabled() -> bool {
    static ENABLED: OnceLock<bool> = OnceLock::new();
    *ENABLED.get_or_init(|| std::env::var_os("AZALEAJS_DIAG").is_some())
}

/// azalea events waiting in the bots' event channels (the sum of each bot's last seen backlog).
pub static EVENT_BACKLOG: AtomicI64 = AtomicI64::new(0);
pub static EVENT_BACKLOG_MAX: AtomicU64 = AtomicU64::new(0);
/// azalea events the converters read.
pub static EVENTS_READ: AtomicU64 = AtomicU64::new(0);
/// The longest `Update` and `GameTick` schedule runs since the last line (microseconds).
pub static UPDATE_MAX_US: AtomicU64 = AtomicU64::new(0);
pub static TICK_MAX_US: AtomicU64 = AtomicU64::new(0);

type QueueLen = Box<dyn Fn() -> usize + Send + Sync>;
/// Per message kind: count and nanoseconds.
type KindTimes = HashMap<&'static str, (u64, u64)>;

struct RuntimeSlot {
    queue: QueueLen,
    busy_ns: AtomicU64,
}

#[derive(Default)]
struct Registry {
    runtimes: Vec<Arc<RuntimeSlot>>,
    /// Per message kind: count and nanoseconds spent handling it on the runtimes.
    kinds: KindTimes,
}

fn registry() -> &'static Mutex<Registry> {
    static REGISTRY: OnceLock<Mutex<Registry>> = OnceLock::new();
    REGISTRY.get_or_init(|| {
        start_reporter();
        Mutex::new(Registry::default())
    })
}

/// A runtime thread's handle for its numbers.
#[derive(Clone)]
pub struct RuntimeDiag(Option<Arc<RuntimeSlot>>);

impl RuntimeDiag {
    pub fn register(queue: QueueLen) -> RuntimeDiag {
        if !enabled() {
            return RuntimeDiag(None);
        }
        let slot = Arc::new(RuntimeSlot { queue, busy_ns: AtomicU64::new(0) });
        registry().lock().runtimes.push(slot.clone());
        RuntimeDiag(Some(slot))
    }

    pub fn busy(&self, spent: Duration) {
        if let Some(slot) = &self.0 {
            slot.busy_ns.fetch_add(spent.as_nanos() as u64, Ordering::Relaxed);
        }
    }

    /// One message handled on this runtime.
    pub fn handled(&self, kind: &'static str, spent: Duration) {
        if self.0.is_none() {
            return;
        }
        thread_local! {
            static LOCAL: RefCell<(KindTimes, Option<Instant>)> = RefCell::new((HashMap::new(), None));
        }
        LOCAL.with(|local| {
            let mut local = local.borrow_mut();
            let entry = local.0.entry(kind).or_default();
            entry.0 += 1;
            entry.1 += spent.as_nanos() as u64;
            let flush = local.1.is_none_or(|at| at.elapsed() > Duration::from_millis(500));
            if flush {
                local.1 = Some(Instant::now());
                let mut registry = registry().lock();
                for (kind, (count, nanos)) in local.0.drain() {
                    let entry = registry.kinds.entry(kind).or_default();
                    entry.0 += count;
                    entry.1 += nanos;
                }
            }
        });
    }
}

/// A bot's event channel backlog changed from `before` to `now`.
pub fn event_backlog(before: usize, now: usize) {
    EVENT_BACKLOG.fetch_add(now as i64 - before as i64, Ordering::Relaxed);
    EVENT_BACKLOG_MAX.fetch_max(now as u64, Ordering::Relaxed);
    EVENTS_READ.fetch_add(1, Ordering::Relaxed);
}

fn start_reporter() {
    let _ = std::thread::Builder::new().name("azaleajs-diag".to_owned()).spawn(|| {
        let started = Instant::now();
        let mut last = Instant::now();
        let mut last_read = 0;
        loop {
            std::thread::sleep(Duration::from_secs(5));
            let now = Instant::now();
            let dt = now.duration_since(last).as_secs_f64();
            last = now;
            let read = EVENTS_READ.load(Ordering::Relaxed);
            let (queues, busy, mut kinds) = {
                let mut registry = registry().lock();
                let queues: Vec<usize> = registry.runtimes.iter().map(|slot| (slot.queue)()).collect();
                let busy: Vec<u64> = registry.runtimes.iter().map(|slot| slot.busy_ns.swap(0, Ordering::Relaxed)).collect();
                let kinds: Vec<(&'static str, (u64, u64))> = registry.kinds.drain().collect();
                (queues, busy, kinds)
            };
            kinds.sort_by_key(|(_, (_, nanos))| std::cmp::Reverse(*nanos));
            let total_queue: usize = queues.iter().sum();
            let max_queue = queues.iter().copied().max().unwrap_or(0);
            let busy_pct: Vec<String> = busy.iter().map(|nanos| format!("{:.0}", *nanos as f64 / 1e9 / dt * 100.0)).collect();
            let top: Vec<String> = kinds
                .iter()
                .take(12)
                .map(|(kind, (count, nanos))| format!("{kind}={:.0}/s,{:.0}ms/s", *count as f64 / dt, *nanos as f64 / 1e6 / dt))
                .collect();
            eprintln!(
                "[diag t={:.0}] js_queue sum={total_queue} max={max_queue} | event_backlog sum={} max={} read={:.0}/s | ecs update_max={:.1}ms tick_max={:.1}ms | js busy% [{}] | {}",
                started.elapsed().as_secs_f64(),
                EVENT_BACKLOG.load(Ordering::Relaxed),
                EVENT_BACKLOG_MAX.swap(0, Ordering::Relaxed),
                (read - last_read) as f64 / dt,
                UPDATE_MAX_US.swap(0, Ordering::Relaxed) as f64 / 1000.0,
                TICK_MAX_US.swap(0, Ordering::Relaxed) as f64 / 1000.0,
                busy_pct.join(" "),
                top.join(" "),
            );
            last_read = read;
        }
    });
}
