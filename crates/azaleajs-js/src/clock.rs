//! The clocks of a sprinted run (`run --sprint`, `azaleajs_engine::sprint`): everything a script or the run's
//! schedule times comes from one of these, so in a sprinted run it is virtual time, 50 ms a game tick, and behaviour per
//! game tick is what it is in real time.
//!
//! - [`ScriptClock`]: a runtime's `Date.now()`, `performance.now()` and timers. The wall clock until the run turns
//!   sprint on, then the game ticks of the runtime's engine, carrying on from where the wall clock was (no jump).
//! - [`VirtualTimers`]: timers due on the script clock, fired in virtual order (due time, then the order they were set).
//! - [`RunClock`]: the run's schedule (joins, ramp steps, `--duration`, curve samples): the wall clock, or the furthest
//!   engine's game ticks.
//!
//! What stays on the wall clock: measurements of the machine and the network (rtt, ack and login latency, CPU, client
//! tick time, plan and path search time), the join timeout and the stop grace (a real server's login and a real
//! shutdown), the MCP's run cap, the progress line, log lines' times. docs/ARCHITECTURE.md "Sprint" lists them.

use std::cmp::Reverse;
use std::collections::BinaryHeap;
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use azaleajs_engine::sprint::Sprint;

/// One game tick of virtual time.
pub const TICK_MILLIS: f64 = 50.0;

fn epoch_millis() -> f64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|elapsed| elapsed.as_secs_f64() * 1000.0).unwrap_or(0.0)
}

/// Where the virtual clock took over: the script clock and the date then, and the engine's tick count.
#[derive(Clone, Copy, Debug)]
struct Takeover {
    millis: f64,
    epoch_millis: f64,
    ticks: u64,
}

/// A runtime's clock (see the module).
pub struct ScriptClock {
    started: Instant,
    sprint: Arc<Sprint>,
    virtual_from: Option<Takeover>,
}

impl ScriptClock {
    pub fn new(sprint: Arc<Sprint>) -> ScriptClock {
        ScriptClock { started: Instant::now(), sprint, virtual_from: None }
    }

    /// Virtual from now on (`on`), carrying on from the wall clock's reading; or the wall clock again.
    pub fn set_virtual(&mut self, on: bool) {
        if on == self.virtual_from.is_some() {
            return;
        }
        self.virtual_from = on.then(|| Takeover {
            millis: self.machine_millis(),
            // whole milliseconds, as `Date.now()` is
            epoch_millis: epoch_millis().floor(),
            ticks: self.sprint.ticks(),
        });
    }

    pub fn is_virtual(&self) -> bool {
        self.virtual_from.is_some()
    }

    /// Milliseconds since the runtime started, on the machine's clock (measurements).
    pub fn machine_millis(&self) -> f64 {
        self.started.elapsed().as_secs_f64() * 1000.0
    }

    fn ticks_since(&self, from: &Takeover) -> u64 {
        self.sprint.ticks().saturating_sub(from.ticks)
    }

    /// Milliseconds since the runtime started on the script clock (`performance.now()`).
    pub fn millis(&self) -> f64 {
        match &self.virtual_from {
            None => self.machine_millis(),
            Some(from) => from.millis + self.ticks_since(from) as f64 * TICK_MILLIS,
        }
    }

    /// The date on the script clock, in milliseconds since 1970 (`Date.now()`).
    pub fn epoch_millis(&self) -> f64 {
        match &self.virtual_from {
            None => epoch_millis(),
            Some(from) => from.epoch_millis + self.ticks_since(from) as f64 * TICK_MILLIS,
        }
    }

    /// The engine's tick count once the script clock reads `millis`: the runtime has nothing to do before that tick.
    pub fn tick_reaching(&self, millis: f64) -> u64 {
        match &self.virtual_from {
            None => 0,
            Some(from) => from.ticks + ((millis - from.millis).max(0.0) / TICK_MILLIS).ceil() as u64,
        }
    }

    /// The engine's game ticks (while virtual).
    pub fn engine_ticks(&self) -> u64 {
        self.sprint.ticks()
    }
}

/// Timers on the virtual clock: due (in microseconds of the script clock) and id.
#[derive(Default)]
pub struct VirtualTimers {
    heap: BinaryHeap<Reverse<(u64, u64)>>,
}

impl VirtualTimers {
    pub fn push(&mut self, due_millis: f64, id: u64) {
        self.heap.push(Reverse(((due_millis.max(0.0) * 1000.0) as u64, id)));
    }

    /// The earliest due time, in milliseconds.
    pub fn next_due(&self) -> Option<f64> {
        self.heap.peek().map(|Reverse((due, _))| *due as f64 / 1000.0)
    }

    pub fn is_empty(&self) -> bool {
        self.heap.is_empty()
    }

    /// The ids due by `now_millis`, in virtual order.
    pub fn take_due(&mut self, now_millis: f64) -> Vec<u64> {
        let now = (now_millis.max(0.0) * 1000.0) as u64;
        let mut due = Vec::new();
        while let Some(Reverse((when, id))) = self.heap.peek().copied() {
            if when > now {
                break;
            }
            self.heap.pop();
            due.push(id);
        }
        due
    }
}

/// The run's clock (see the module).
#[derive(Clone)]
pub struct RunClock {
    started: Instant,
    engines: Option<(Vec<Arc<Sprint>>, u64)>,
}

impl RunClock {
    /// The wall clock, from now.
    pub fn wall() -> RunClock {
        RunClock { started: Instant::now(), engines: None }
    }

    /// The furthest of these engines' game ticks, from now.
    pub fn sprint(engines: Vec<Arc<Sprint>>) -> RunClock {
        let ticks = Self::furthest(&engines);
        RunClock { started: Instant::now(), engines: Some((engines, ticks)) }
    }

    fn furthest(engines: &[Arc<Sprint>]) -> u64 {
        engines.iter().map(|sprint| sprint.ticks()).max().unwrap_or(0)
    }

    pub fn is_virtual(&self) -> bool {
        self.engines.is_some()
    }

    /// The run's time so far: virtual when sprinting.
    pub fn elapsed(&self) -> Duration {
        match &self.engines {
            None => self.started.elapsed(),
            Some((engines, from)) => Duration::from_millis(Self::furthest(engines).saturating_sub(*from) * 50),
        }
    }

    /// Game ticks so far (sprinting), else 0.
    pub fn ticks(&self) -> u64 {
        self.engines.as_ref().map_or(0, |(engines, from)| Self::furthest(engines).saturating_sub(*from))
    }

    /// The wall time so far.
    pub fn wall_elapsed(&self) -> Duration {
        self.started.elapsed()
    }

    /// How long to sleep between two looks at the clock: in a sprinted run time moves fast, so look often.
    pub fn poll(&self, wall: Duration) -> Duration {
        if self.is_virtual() { wall.min(Duration::from_millis(1)) } else { wall }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// An engine's sprint that a test moves on by hand: `ticks` game ticks.
    fn engine_at(sprint: &Sprint, ticks: u64) {
        while sprint.ticks() < ticks {
            sprint.add_tick_for_test();
        }
    }

    // The wall clock until sprint, then 50 ms a game tick from where it was; the date the same.
    #[test]
    fn the_script_clock_follows_the_ticks_once_virtual() {
        let sprint = Arc::new(Sprint::default());
        sprint.set_on(true);
        let mut clock = ScriptClock::new(sprint.clone());
        std::thread::sleep(Duration::from_millis(20));
        let wall = clock.millis();
        assert!(wall >= 20.0 && !clock.is_virtual());
        clock.set_virtual(true);
        let from = clock.millis();
        let date = clock.epoch_millis();
        assert!((from - wall).abs() < 5.0, "no jump: {wall} then {from}");
        std::thread::sleep(Duration::from_millis(30));
        assert_eq!(clock.millis(), from, "no tick, no time");
        engine_at(&sprint, 3);
        assert_eq!(clock.millis(), from + 150.0);
        assert_eq!(clock.epoch_millis(), date + 150.0);
        assert!(clock.machine_millis() >= 50.0, "the machine's clock is the wall's");
        // A timer due 120 ms from the takeover is reached on the third tick.
        assert_eq!(clock.tick_reaching(from + 120.0), 3);
        assert_eq!(clock.tick_reaching(from + 150.0), 3);
        assert_eq!(clock.tick_reaching(from + 150.5), 4);
    }

    // Real time untouched: without sprint the clock is the wall's and the ticks do not move it.
    #[test]
    fn the_real_time_clock_is_the_wall() {
        let sprint = Arc::new(Sprint::default());
        let clock = ScriptClock::new(sprint.clone());
        let before = clock.millis();
        engine_at(&sprint, 100);
        assert!(clock.millis() - before < 1000.0);
        let date = clock.epoch_millis();
        assert!((date - epoch_millis()).abs() < 1000.0);
        assert_eq!(clock.tick_reaching(5000.0), 0);
    }

    // Timers fire in virtual order: by due time, then in the order they were set; none before it is due.
    #[test]
    fn virtual_timers_fire_in_order() {
        let mut timers = VirtualTimers::default();
        timers.push(150.0, 1);
        timers.push(50.0, 2);
        timers.push(150.0, 3);
        timers.push(100.0, 4);
        assert_eq!(timers.next_due(), Some(50.0));
        assert_eq!(timers.take_due(40.0), Vec::<u64>::new());
        assert_eq!(timers.take_due(100.0), vec![2, 4]);
        assert_eq!(timers.take_due(1000.0), vec![1, 3]);
        assert!(timers.is_empty());
    }

    // The run's clock: the furthest engine's ticks from when the run began, 50 ms each.
    #[test]
    fn the_run_clock_is_the_furthest_engine() {
        let first = Arc::new(Sprint::default());
        let second = Arc::new(Sprint::default());
        first.set_on(true);
        second.set_on(true);
        engine_at(&first, 10);
        let clock = RunClock::sprint(vec![first.clone(), second.clone()]);
        assert_eq!(clock.elapsed(), Duration::ZERO);
        engine_at(&second, 30);
        engine_at(&first, 12);
        assert_eq!((clock.ticks(), clock.elapsed()), (20, Duration::from_secs(1)));
        assert!(clock.is_virtual() && clock.poll(Duration::from_millis(50)) == Duration::from_millis(1));
        let wall = RunClock::wall();
        assert!(!wall.is_virtual() && wall.poll(Duration::from_millis(50)) == Duration::from_millis(50));
    }
}
