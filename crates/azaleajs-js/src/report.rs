//! The run report: what every bot added (counters, timings, problems) and how each bot ended, as JSON (the report
//! file, `--json`) and as the summary table printed at the end of a run.

use std::time::{SystemTime, UNIX_EPOCH};

use serde_json::{Map, Value, json};

const EXAMPLES_KEPT: usize = 5;

#[derive(Clone, Debug)]
struct Timing {
    count: u64,
    total: f64,
    max: f64,
    min: f64,
}

#[derive(Clone, Debug, Default)]
struct Problem {
    count: u64,
    examples: Vec<(String, String)>,
}

/// The report's own keys, which a section may not replace (`totals`, `ramp` and `curve` are the run's).
const RESERVED: &[&str] = &[
    "scenario",
    "startedAt",
    "seconds",
    "passed",
    "counters",
    "timings",
    "problems",
    "bots",
    "totals",
    "ramp",
    "curve",
    "sprint",
];

/// Counters, timings and problems in the order they were first added (as a JS `Map` keeps them).
#[derive(Clone, Debug)]
pub struct Report {
    pub scenario: String,
    pub started_at_millis: i64,
    pub finished_at_millis: i64,
    counters: Vec<(String, f64)>,
    timings: Vec<(String, Timing)>,
    problems: Vec<(String, Problem)>,
    bots: Vec<Value>,
    /// Sections a script adds beside the counters (`native.reportSection`), in the order first set.
    sections: Vec<(String, Value)>,
}

fn now_millis() -> i64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|elapsed| elapsed.as_millis() as i64).unwrap_or(0)
}

/// A JS number as JSON: whole numbers without a fraction, like `JSON.stringify`.
fn number(value: f64) -> Value {
    if value.fract() == 0.0 && value.abs() < 9.007_199_254_740_992e15 { json!(value as i64) } else { json!(value) }
}

/// `new Date(millis).toISOString()`.
pub fn iso_time(millis: i64) -> String {
    let seconds = millis.div_euclid(1000);
    let millis_part = millis.rem_euclid(1000);
    let days = seconds.div_euclid(86_400);
    let second_of_day = seconds.rem_euclid(86_400);
    // Civil date from days since 1970-01-01 (Howard Hinnant's algorithm).
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let day_of_era = z.rem_euclid(146_097);
    let year_of_era = (day_of_era - day_of_era / 1460 + day_of_era / 36_524 - day_of_era / 146_096) / 365;
    let day_of_year = day_of_era - (365 * year_of_era + year_of_era / 4 - year_of_era / 100);
    let mp = (5 * day_of_year + 2) / 153;
    let day = day_of_year - (153 * mp + 2) / 5 + 1;
    let month = if mp < 10 { mp + 3 } else { mp - 9 };
    let year = year_of_era + era * 400 + i64::from(month <= 2);
    format!(
        "{year:04}-{month:02}-{day:02}T{:02}:{:02}:{:02}.{millis_part:03}Z",
        second_of_day / 3600,
        (second_of_day / 60) % 60,
        second_of_day % 60
    )
}

fn pad(text: &str, width: usize) -> String {
    let length = text.chars().count();
    if length >= width {
        return text.to_owned();
    }
    format!("{text}{}", " ".repeat(width - length))
}

impl Report {
    pub fn new(scenario: &str) -> Report {
        Report {
            scenario: scenario.to_owned(),
            started_at_millis: now_millis(),
            finished_at_millis: 0,
            counters: Vec::new(),
            timings: Vec::new(),
            problems: Vec::new(),
            bots: Vec::new(),
            sections: Vec::new(),
        }
    }

    /// Sets a section of the report (a key beside `counters`); a name the report has already ('counters', ...) is
    /// not taken.
    pub fn set_section(&mut self, name: &str, value: Value) {
        if RESERVED.contains(&name) {
            return;
        }
        match self.sections.iter_mut().find(|(key, _)| key == name) {
            Some((_, slot)) => *slot = value,
            None => self.sections.push((name.to_owned(), value)),
        }
    }

    pub fn count(&mut self, name: &str, amount: f64) {
        for (key, value) in self.counters.iter_mut() {
            if key == name {
                *value += amount;
                return;
            }
        }
        self.counters.push((name.to_owned(), amount));
    }

    pub fn counter(&self, name: &str) -> f64 {
        self.counters.iter().find(|(key, _)| key == name).map(|(_, value)| *value).unwrap_or(0.0)
    }

    pub fn time(&mut self, name: &str, millis: f64) {
        let index = match self.timings.iter().position(|(key, _)| key == name) {
            Some(index) => index,
            None => {
                let fresh = Timing { count: 0, total: 0.0, max: 0.0, min: 9_007_199_254_740_991.0 };
                self.timings.push((name.to_owned(), fresh));
                self.timings.len() - 1
            }
        };
        let timing = &mut self.timings[index].1;
        timing.count += 1;
        timing.total += millis;
        timing.max = timing.max.max(millis);
        timing.min = timing.min.min(millis);
    }

    pub fn problem(&mut self, kind: &str, bot: &str, detail: &str) {
        let index = match self.problems.iter().position(|(key, _)| key == kind) {
            Some(index) => index,
            None => {
                self.problems.push((kind.to_owned(), Problem::default()));
                self.problems.len() - 1
            }
        };
        let entry = &mut self.problems[index].1;
        entry.count += 1;
        if entry.examples.len() < EXAMPLES_KEPT {
            entry.examples.push((bot.to_owned(), detail.to_owned()));
        }
    }

    pub fn add_bot(&mut self, summary: Value) {
        self.bots.push(summary);
    }

    /// Problems the scenario does not allow, as `[{ kind, count, examples }]`.
    pub fn failures(&self, allow: &[String]) -> Vec<Value> {
        let mut failing = Vec::new();
        for (kind, entry) in &self.problems {
            if !allow.contains(kind) {
                failing.push(json!({ "kind": kind, "count": entry.count, "examples": examples_json(entry) }));
            }
        }
        failing
    }

    pub fn problem_count_of(&self, kind: &str) -> u64 {
        self.problems.iter().filter(|(key, _)| key == kind).map(|(_, entry)| entry.count).sum()
    }

    pub fn problem_count(&self) -> u64 {
        self.problems.iter().map(|(_, entry)| entry.count).sum()
    }

    pub fn finish(&mut self) {
        self.finished_at_millis = now_millis();
    }

    pub fn to_json(&self, allow: &[String]) -> Value {
        let mut counters = Map::new();
        for (name, value) in &self.counters {
            counters.insert(name.clone(), number(*value));
        }
        let mut timings = Map::new();
        for (name, timing) in &self.timings {
            timings.insert(
                name.clone(),
                json!({
                    "count": timing.count,
                    "avgMillis": number((timing.total / timing.count as f64).round()),
                    "minMillis": number(timing.min),
                    "maxMillis": number(timing.max),
                }),
            );
        }
        let mut problems = Map::new();
        for (kind, entry) in &self.problems {
            problems.insert(kind.clone(), json!({ "count": entry.count, "examples": examples_json(entry) }));
        }
        let finished = if self.finished_at_millis == 0 { now_millis() } else { self.finished_at_millis };
        let mut json = json!({
            "scenario": self.scenario,
            "startedAt": iso_time(self.started_at_millis),
            "seconds": ((finished - self.started_at_millis) as f64 / 1000.0).round() as i64,
            "passed": self.failures(allow).is_empty(),
            "counters": counters,
            "timings": timings,
            "problems": problems,
            "bots": self.bots,
        });
        for (name, value) in &self.sections {
            json[name.as_str()] = value.clone();
        }
        json
    }

    pub fn summary(&self, allow: &[String]) -> String {
        let report = self.to_json(allow);
        let mut lines = Vec::new();
        let passed = report["passed"].as_bool().unwrap_or(false);
        lines.push(format!(
            "scenario {}: {} after {} s",
            self.scenario,
            if passed { "PASSED" } else { "FAILED" },
            report["seconds"]
        ));
        lines.push(String::new());
        lines.push("  bot                archetype      joined  actions  errors  ended".to_owned());
        for bot in &self.bots {
            let text = |key: &str| match &bot[key] {
                Value::String(text) => text.clone(),
                Value::Null => "undefined".to_owned(),
                other => other.to_string(),
            };
            let joined = if bot["joined"].as_bool().unwrap_or(false) { "yes" } else { "no" };
            lines.push(format!(
                "  {} {} {} {} {} {}",
                pad(&text("name"), 18),
                pad(&text("archetype"), 14),
                pad(joined, 7),
                pad(&text("actions"), 8),
                pad(&text("errors"), 7),
                text("ended")
            ));
        }
        let mut names: Vec<&String> = self.counters.iter().map(|(name, _)| name).collect();
        names.sort();
        if !names.is_empty() {
            lines.push(String::new());
            lines.push("  counters".to_owned());
            for name in names {
                lines.push(format!("    {} {}", pad(name, 32), report["counters"][name.as_str()]));
            }
        }
        let mut timed: Vec<&String> = self.timings.iter().map(|(name, _)| name).collect();
        timed.sort();
        if !timed.is_empty() {
            lines.push(String::new());
            lines.push("  timings (avg / min / max ms)".to_owned());
            for name in timed {
                let timing = &report["timings"][name.as_str()];
                lines.push(format!(
                    "    {} {} / {} / {}  ({})",
                    pad(name, 32),
                    timing["avgMillis"],
                    timing["minMillis"],
                    timing["maxMillis"],
                    timing["count"]
                ));
            }
        }
        let mut kinds: Vec<&String> = self.problems.iter().map(|(kind, _)| kind).collect();
        kinds.sort();
        if !kinds.is_empty() {
            lines.push(String::new());
            lines.push("  problems".to_owned());
            for kind in kinds {
                let entry = &self.problems.iter().find(|(key, _)| key == kind).expect("kind exists").1;
                let allowed = if allow.contains(kind) { " (allowed)" } else { "" };
                lines.push(format!("    {kind} x{}{allowed}", entry.count));
                for (bot, detail) in &entry.examples {
                    lines.push(format!("      {bot}: {detail}"));
                }
            }
        }
        lines.join("\n")
    }
}

fn examples_json(entry: &Problem) -> Value {
    Value::Array(entry.examples.iter().map(|(bot, detail)| json!({ "bot": bot, "detail": detail })).collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sections_sit_beside_the_counters() {
        let mut report = Report::new("survival");
        report.count("joins", 1.0);
        report.set_section("facets", json!({ "story": { "attempted": 3 } }));
        report.set_section("facets", json!({ "story": { "attempted": 4 } }));
        report.set_section("counters", json!("not taken"));
        let json = report.to_json(&[]);
        assert_eq!(json["facets"]["story"]["attempted"], 4, "set again, replaced");
        assert_eq!(json["counters"]["joins"], 1, "a section does not replace the report's own keys");
    }

    #[test]
    fn iso_times() {
        assert_eq!(iso_time(0), "1970-01-01T00:00:00.000Z");
        assert_eq!(iso_time(1_750_000_000_123), "2025-06-15T15:06:40.123Z");
    }

    #[test]
    fn json_and_summary() {
        let mut report = Report::new("smoke");
        report.started_at_millis = 1_750_000_000_000;
        report.finished_at_millis = 1_750_000_061_499;
        report.count("joins", 1.0);
        report.count("joins", 2.0);
        report.count("miner.blocks-travelled", 12.5);
        report.time("join", 120.0);
        report.time("join", 81.0);
        for index in 0..7 {
            report.problem("kick", &format!("bot_{index}"), "kicked: Flying is not enabled");
        }
        report.problem("raw-minimessage", "bot_8", "chat: <red>hi</red>");
        report.add_bot(json!({ "name": "bot_0", "archetype": "wanderer", "joined": true, "actions": 4, "errors": 0, "ended": "online" }));
        report.add_bot(json!({ "name": "bot_1", "archetype": "miner", "joined": false, "actions": 0, "errors": 1, "ended": "never joined" }));
        let allow = vec!["kick".to_owned()];
        let json = report.to_json(&allow);
        assert_eq!(json["scenario"], "smoke");
        assert_eq!(json["startedAt"], "2025-06-15T15:06:40.000Z");
        assert_eq!(json["seconds"], 61);
        assert_eq!(json["passed"], false, "raw-minimessage is not allowed");
        assert_eq!(json["counters"]["joins"], 3);
        assert_eq!(json["counters"]["miner.blocks-travelled"], 12.5);
        assert_eq!(json["timings"]["join"], json!({ "count": 2, "avgMillis": 101, "minMillis": 81, "maxMillis": 120 }));
        assert_eq!(json["problems"]["kick"]["count"], 7);
        assert_eq!(json["problems"]["kick"]["examples"].as_array().unwrap().len(), EXAMPLES_KEPT);
        assert_eq!(report.failures(&allow).len(), 1);
        let summary = report.summary(&allow);
        assert!(summary.starts_with("scenario smoke: FAILED after 61 s\n"), "{summary}");
        assert!(summary.contains("    kick x7 (allowed)\n      bot_0: kicked: Flying is not enabled"), "{summary}");
        assert!(
            summary.contains("  bot_1              miner          no      0        1       never joined"),
            "{summary}"
        );
        report.problems.clear();
        assert_eq!(report.to_json(&allow)["passed"], true);
    }
}
