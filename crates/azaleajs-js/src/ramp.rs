//! When each bot of a run may start joining, and when the run ends: all at once (paced only by the join gap and
//! `--max-logins`), or in the steps of a ramp (`--ramp 25:2m`).
//!
//! Times are from the run's first join. With a ramp, step `k` (from 0) starts at `k x every` and brings the crowd to
//! `(k + 1) x bots` (the last step to the whole crowd); within a step each login still waits for the join gap and
//! `--max-logins`, and a step whose logins are still under way when the next step's time comes simply runs on into
//! it (the steps keep to the clock, they do not wait for each other).

use std::time::Duration;

use serde_json::Value;

/// `--ramp <bots>:<every>`: `bots` more bots every `every`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Ramp {
    pub bots: usize,
    pub every: Duration,
}

impl Ramp {
    /// `25:2m`, the duration parsed by `parse_duration` (the command line's or the MCP's).
    pub fn parse(text: &str, parse_duration: impl Fn(&str) -> Result<Duration, String>) -> Result<Ramp, String> {
        let wrong = || format!("not a ramp: {text} (BOTS:EVERY, e.g. 25:2m for 25 more bots every 2 minutes)");
        let (bots, every) = text.trim().split_once(':').ok_or_else(wrong)?;
        let bots: usize = bots.trim().parse().map_err(|_| wrong())?;
        let every = parse_duration(every.trim()).map_err(|_| wrong())?;
        if bots == 0 || every.is_zero() {
            return Err(format!("not a ramp: {text} (at least 1 bot, every more than 0 s)"));
        }
        Ok(Ramp { bots, every })
    }
}

/// A run's join schedule.
#[derive(Clone, Debug, PartialEq)]
pub struct Schedule {
    /// The crowd.
    pub count: usize,
    pub ramp: Option<Ramp>,
    /// Without a ramp: how long the bots play once the last one started joining. With a ramp: the longest the whole
    /// run may take, from the first join (`None`: no limit); the ramp stops where it got to.
    pub duration: Option<Duration>,
    /// With a ramp: how long the full crowd plays once the last bot started joining.
    pub hold: Duration,
}

/// How long the bots play when nothing says (the scenario's default too).
pub const DEFAULT_DURATION: Duration = Duration::from_secs(60);

impl Schedule {
    /// The number of steps: 1 without a ramp.
    pub fn steps(&self) -> usize {
        match self.ramp {
            Some(ramp) => self.count.div_ceil(ramp.bots).max(1),
            None => 1,
        }
    }

    /// The step (from 0) of the bot that is `position`th to join.
    pub fn step_of(&self, position: usize) -> usize {
        self.ramp.map_or(0, |ramp| position / ramp.bots)
    }

    /// The earliest the bot that is `position`th to join may start: its step's start.
    pub fn earliest(&self, position: usize) -> Duration {
        self.ramp.map_or(Duration::ZERO, |ramp| ramp.every * self.step_of(position) as u32)
    }

    /// Whether a join may still start at `elapsed`: always without a ramp, else until the run's limit.
    pub fn joining(&self, elapsed: Duration) -> bool {
        self.ramp.is_none() || self.duration.is_none_or(|limit| elapsed < limit)
    }

    /// When the run ends, given when its last join started (both from the first join).
    pub fn end(&self, last_join: Duration) -> Duration {
        match self.ramp {
            None => last_join + self.duration.unwrap_or(DEFAULT_DURATION),
            Some(_) => {
                let held = last_join + self.hold;
                self.duration.map_or(held, |limit| held.min(limit))
            }
        }
    }

    /// The step under way at `elapsed` (from 1) and how many bots the schedule has brought the crowd to by then.
    pub fn step_at(&self, elapsed: Duration) -> (usize, usize) {
        match self.ramp {
            None => (1, self.count),
            Some(ramp) => {
                let step = ((elapsed.as_nanos() / ramp.every.as_nanos()) as usize).min(self.steps() - 1) + 1;
                (step, (step * ramp.bots).min(self.count))
            }
        }
    }

    /// How long the run takes when every login is instant and nobody holds it up: the planned length.
    pub fn planned(&self, gap: Duration) -> Duration {
        let last = self.join_offsets(gap).last().copied().unwrap_or(Duration::ZERO);
        self.end(last)
    }

    /// When each bot starts joining, in join order, when logins take no time (so only the gap holds the next one up):
    /// a bot starts at its step's start or the gap after the one before, whichever is later. The run's join loop keeps
    /// the same rule (and `--max-logins` on top). Bots past the run's limit are left out.
    pub fn join_offsets(&self, gap: Duration) -> Vec<Duration> {
        let mut offsets: Vec<Duration> = Vec::with_capacity(self.count);
        for position in 0..self.count {
            let after_gap = offsets.last().map_or(Duration::ZERO, |previous| *previous + gap);
            let at = self.earliest(position).max(after_gap);
            if !self.joining(at) {
                break;
            }
            offsets.push(at);
        }
        offsets
    }
}

/// The order a ramp's bots join in: a scenario's or a crowd's groups (`wanderer:30,idle:270`) interleaved by their
/// share, so every step is the crowd in small (a mix is already interleaved, and keeps its order). Plan indices.
pub fn join_order(entries: &[Value]) -> Vec<usize> {
    let group_of = |entry: &Value| entry["group"].as_u64();
    let mut sizes: std::collections::HashMap<Option<u64>, usize> = Default::default();
    for entry in entries {
        *sizes.entry(group_of(entry)).or_default() += 1;
    }
    let mut seen: std::collections::HashMap<Option<u64>, usize> = Default::default();
    let mut keyed: Vec<(f64, usize)> = Vec::with_capacity(entries.len());
    for (index, entry) in entries.iter().enumerate() {
        let group = group_of(entry);
        let nth = seen.entry(group).or_default();
        // The middle of its slot in its group, so a group of one sits halfway, not first.
        keyed.push(((*nth as f64 + 0.5) / sizes[&group] as f64, index));
        *nth += 1;
    }
    keyed.sort_by(|a, b| a.0.total_cmp(&b.0).then(a.1.cmp(&b.1)));
    keyed.into_iter().map(|(_, index)| index).collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn seconds(value: f64) -> Duration {
        Duration::from_secs_f64(value)
    }

    fn parse_seconds(text: &str) -> Result<Duration, String> {
        let text = text.strip_suffix('s').unwrap_or(text);
        text.parse::<f64>().map(seconds).map_err(|error| error.to_string())
    }

    fn ramp(bots: usize, every: f64, count: usize, hold: f64, limit: Option<f64>) -> Schedule {
        Schedule {
            count,
            ramp: Some(Ramp { bots, every: seconds(every) }),
            duration: limit.map(seconds),
            hold: seconds(hold),
        }
    }

    #[test]
    fn a_ramp_is_bots_and_a_duration() {
        assert_eq!(Ramp::parse("25:120s", parse_seconds), Ok(Ramp { bots: 25, every: seconds(120.0) }));
        assert_eq!(Ramp::parse(" 3 : 2 ", parse_seconds), Ok(Ramp { bots: 3, every: seconds(2.0) }));
        for wrong in ["25", "x:2s", "25:x", "0:2s", "5:0s", ":", "-1:2s"] {
            assert!(Ramp::parse(wrong, parse_seconds).is_err(), "{wrong}");
        }
    }

    // Steps of 10 every 20 s to 30 bots: three steps, each starting on the clock.
    #[test]
    fn steps_start_on_the_clock() {
        let schedule = ramp(10, 20.0, 30, 20.0, None);
        assert_eq!(schedule.steps(), 3);
        assert_eq!((schedule.step_of(9), schedule.step_of(10), schedule.step_of(29)), (0, 1, 2));
        assert_eq!(
            (schedule.earliest(0), schedule.earliest(10), schedule.earliest(25)),
            (seconds(0.0), seconds(20.0), seconds(40.0))
        );
        // The curve's step and target: the step boundary at 20 s, the top from 40 s on, and never past the last step.
        assert_eq!(schedule.step_at(seconds(19.9)), (1, 10));
        assert_eq!(schedule.step_at(seconds(20.0)), (2, 20));
        assert_eq!(schedule.step_at(seconds(45.0)), (3, 30));
        assert_eq!(schedule.step_at(seconds(500.0)), (3, 30));
        // A last step that is not full: 25 bots in steps of 10.
        let short = ramp(10, 20.0, 25, 0.0, None);
        assert_eq!((short.steps(), short.step_at(seconds(41.0))), (3, (3, 25)));
    }

    // Within a step the join gap paces the logins; a step whose logins run long runs on into the next one, and the
    // next step's bots then follow straight on, still a gap apart.
    #[test]
    fn the_join_gap_paces_logins_within_a_step() {
        let schedule = ramp(3, 10.0, 6, 0.0, None);
        let offsets = schedule.join_offsets(seconds(1.0));
        assert_eq!(offsets, [0.0, 1.0, 2.0, 10.0, 11.0, 12.0].map(seconds));
        // A 3 s gap: the first step's last bot starts at 6 s, inside its 10 s, so the second step starts on time. A 6 s
        // gap: it starts at 12 s, so the second step's first bot waits for the gap (18 s), not just for its step.
        assert_eq!(schedule.join_offsets(seconds(3.0)), [0.0, 3.0, 6.0, 10.0, 13.0, 16.0].map(seconds));
        assert_eq!(schedule.join_offsets(seconds(6.0)), [0.0, 6.0, 12.0, 18.0, 24.0, 30.0].map(seconds));
    }

    // The top: the full crowd plays --hold once the last bot started joining; --duration limits the whole run.
    #[test]
    fn hold_and_duration_end_a_ramp() {
        let schedule = ramp(10, 20.0, 30, 60.0, None);
        let offsets = schedule.join_offsets(seconds(0.1));
        let last = *offsets.last().unwrap();
        assert_eq!(offsets.len(), 30);
        assert!((last.as_secs_f64() - 40.9).abs() < 1e-6, "{last:?}");
        assert_eq!(schedule.end(last), last + seconds(60.0));
        assert!((schedule.planned(seconds(0.1)).as_secs_f64() - 100.9).abs() < 1e-6);

        // Limited to 50 s: the third step starts at 40 s, so it still joins; the run ends at 50 s, not 100.9.
        let limited = ramp(10, 20.0, 30, 60.0, Some(50.0));
        assert_eq!(limited.join_offsets(seconds(0.1)).len(), 30);
        assert_eq!(limited.planned(seconds(0.1)), seconds(50.0));
        // Limited to 30 s: the third step never comes; 20 bots join and the run ends at 30 s.
        let cut = ramp(10, 20.0, 30, 60.0, Some(30.0));
        assert_eq!(cut.join_offsets(seconds(0.1)).len(), 20);
        assert!(cut.joining(seconds(29.9)) && !cut.joining(seconds(30.0)));
        assert_eq!(cut.planned(seconds(0.1)), seconds(30.0));
    }

    // Without a ramp the schedule is what it always was: everyone at once, paced by the gap, then the duration after
    // the last join started.
    #[test]
    fn without_a_ramp_the_duration_follows_the_last_join() {
        let schedule = Schedule { count: 3, ramp: None, duration: Some(seconds(30.0)), hold: Duration::ZERO };
        assert_eq!(schedule.steps(), 1);
        assert_eq!(schedule.join_offsets(seconds(0.5)), [0.0, 0.5, 1.0].map(seconds));
        assert_eq!(schedule.planned(seconds(0.5)), seconds(31.0));
        assert_eq!(schedule.step_at(seconds(10.0)), (1, 3));
        assert!(schedule.joining(seconds(1e6)));
    }

    // Groups are interleaved by their share; a mix (no groups) keeps its order.
    #[test]
    fn a_ramp_interleaves_the_groups() {
        let entries: Vec<Value> = [0, 0, 0, 0, 0, 0, 1, 1, 2].iter().map(|group| json!({ "group": group })).collect();
        let order = join_order(&entries);
        let groups: Vec<u64> = order.iter().map(|index| entries[*index]["group"].as_u64().unwrap()).collect();
        assert_eq!(groups, [0, 0, 1, 0, 2, 0, 0, 1, 0]);
        let mix: Vec<Value> = (0..5).map(|_| json!({ "group": null })).collect();
        assert_eq!(join_order(&mix), [0, 1, 2, 3, 4]);
    }
}
