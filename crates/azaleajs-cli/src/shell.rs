//! Bare `azaleajs`: a full-screen command shell.
//!
//! The line at the bottom takes the binary's own commands (run, list, types, ...), coloured as they are typed (a known
//! command, flag, archetype or scenario; a number or duration; a path; red for what nothing knows), with completions
//! in a box above it and the help for the flag under the cursor below it. Each command runs as a child azaleajs, so
//! several can run at once and the line stays free; what they print scrolls above, and each running one has a status
//! line with its latest progress. Ctrl-C (or stop) ends a run the way Ctrl-C does outside: the bots leave and the
//! report is written. `azaleajs -p "<line>"` runs one line without any of this.

use std::collections::VecDeque;
use std::io::{BufRead, BufReader, Read, Write as _};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::time::{Duration, Instant};

use anyhow::Result;
use crossbeam_channel::{Receiver, Sender};
use ratatui::crossterm::event::{self, Event, KeyCode, KeyEvent, KeyEventKind, KeyModifiers};
use ratatui::layout::{Constraint, Layout, Rect};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::widgets::{Block, Borders, Clear, Paragraph};
use ratatui::{DefaultTerminal, Frame};
use unicode_width::{UnicodeWidthChar, UnicodeWidthStr};

use crate::highlight::{self, Candidate, Completion, Kind, Model};

const OUTPUT_MAX: usize = 20_000;
const HISTORY_MAX: usize = 1000;
const POPUP_ROWS: usize = 8;
const JOB_ROWS: usize = 4;
const PROMPT: &str = "› ";
/// How long leaving waits for the running commands to write their reports.
const LEAVE_WAIT: Duration = Duration::from_secs(8);

fn style_of(kind: Kind) -> Style {
    let style = Style::default();
    match kind {
        Kind::Command => style.fg(Color::Cyan).add_modifier(Modifier::BOLD),
        Kind::Flag => style.fg(Color::LightBlue),
        Kind::Name => style.fg(Color::Green),
        Kind::Number => style.fg(Color::Magenta),
        Kind::Path => style.add_modifier(Modifier::UNDERLINED),
        Kind::Quoted => style.fg(Color::Yellow),
        Kind::Punct => style.fg(Color::DarkGray),
        Kind::Unknown => style.fg(Color::Red).add_modifier(Modifier::UNDERLINED),
        Kind::Value | Kind::Plain => style,
    }
}

fn dim() -> Style {
    Style::default().fg(Color::DarkGray)
}

type Segment = (String, Style);

/// A command line as coloured segments, the blanks between the pieces included.
fn coloured(line: &str, model: &Model) -> Vec<Segment> {
    let mut out = Vec::new();
    let mut at = 0;
    for piece in highlight::highlight(line, model) {
        if piece.range.start > at {
            out.push((line[at..piece.range.start].to_owned(), Style::default()));
        }
        out.push((line[piece.range.clone()].to_owned(), style_of(piece.kind)));
        at = piece.range.end;
    }
    if at < line.len() {
        out.push((line[at..].to_owned(), Style::default()));
    }
    out
}

/// The segments as rows no wider than `width`, broken wherever the width runs out.
fn wrap(segments: &[Segment], width: usize) -> Vec<Line<'static>> {
    let width = width.max(1);
    let mut rows = Vec::new();
    let mut row: Vec<Span<'static>> = Vec::new();
    let mut used = 0;
    for (text, style) in segments {
        let mut part = String::new();
        for ch in text.chars() {
            let wide = ch.width().unwrap_or(0);
            if used + wide > width && used > 0 {
                if !part.is_empty() {
                    row.push(Span::styled(std::mem::take(&mut part), *style));
                }
                rows.push(Line::from(std::mem::take(&mut row)));
                used = 0;
            }
            part.push(ch);
            used += wide;
        }
        if !part.is_empty() {
            row.push(Span::styled(part, *style));
        }
    }
    rows.push(Line::from(row));
    rows
}

/// A line a child printed, without terminal escapes; of a line redrawn with carriage returns, the last drawing.
fn clean(bytes: &[u8]) -> String {
    let text = String::from_utf8_lossy(bytes);
    let text = text.trim_end_matches(['\n', '\r']);
    let text = text.rsplit('\r').next().unwrap_or(text);
    let mut out = String::with_capacity(text.len());
    let mut chars = text.chars().peekable();
    while let Some(ch) = chars.next() {
        match ch {
            '\u{1b}' => match chars.peek() {
                Some('[') => {
                    chars.next();
                    for next in chars.by_ref() {
                        if ('\u{40}'..='\u{7e}').contains(&next) {
                            break;
                        }
                    }
                }
                Some(']') => {
                    for next in chars.by_ref() {
                        if next == '\u{7}' {
                            break;
                        }
                    }
                }
                _ => {
                    chars.next();
                }
            },
            '\t' => out.push_str("    "),
            ch if ch.is_control() => {}
            ch => out.push(ch),
        }
    }
    out
}

fn truncated(text: &str, width: usize) -> String {
    if text.width() <= width {
        return text.to_owned();
    }
    let mut out = String::new();
    let mut used = 0;
    for ch in text.chars() {
        let wide = ch.width().unwrap_or(0);
        if used + wide + 1 > width {
            break;
        }
        out.push(ch);
        used += wide;
    }
    out.push('…');
    out
}

fn clock(elapsed: Duration) -> String {
    let seconds = elapsed.as_secs();
    if seconds >= 3600 {
        format!("{}:{:02}:{:02}", seconds / 3600, seconds / 60 % 60, seconds % 60)
    } else {
        format!("{}:{:02}", seconds / 60, seconds % 60)
    }
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Tone {
    /// A line the user entered, coloured as a command.
    Echo,
    Plain,
    Info,
    Good,
    Bad,
}

struct OutLine {
    tone: Tone,
    text: String,
}

enum Message {
    Line {
        job: u32,
        text: String,
    },
    /// One of the job's two pipes closed.
    Closed {
        job: u32,
    },
    Catalog(serde_json::Value),
}

struct Job {
    id: u32,
    line: String,
    child: Child,
    started: Instant,
    /// The newest line it printed, for its status line.
    latest: String,
    closed: u8,
    stops: u8,
}

/// Tab going through the candidates one after another.
struct Cycle {
    start: usize,
    candidates: Vec<Candidate>,
    index: usize,
}

struct Shell {
    exe: PathBuf,
    model: Model,
    input: String,
    /// A byte offset into input, on a character boundary.
    cursor: usize,
    history: Vec<String>,
    /// While going through the history: where, and the line that was being typed.
    recalled: Option<(usize, String)>,
    history_file: Option<PathBuf>,
    output: VecDeque<OutLine>,
    /// Rows the output is scrolled up from its end.
    scroll: usize,
    page: usize,
    jobs: Vec<Job>,
    next_job: u32,
    sender: Sender<Message>,
    receiver: Receiver<Message>,
    cycle: Option<Cycle>,
    leave_armed: Option<Instant>,
    leaving: Option<Instant>,
}

fn pump(job: u32, pipe: impl Read + Send + 'static, sender: Sender<Message>) {
    let _ = std::thread::Builder::new().name("azaleajs-shell-pipe".to_owned()).spawn(move || {
        let mut reader = BufReader::new(pipe);
        let mut bytes = Vec::new();
        loop {
            bytes.clear();
            match reader.read_until(b'\n', &mut bytes) {
                Ok(0) | Err(_) => break,
                Ok(_) => {
                    if sender.send(Message::Line { job, text: clean(&bytes) }).is_err() {
                        return;
                    }
                }
            }
        }
        let _ = sender.send(Message::Closed { job });
    });
}

/// Asks a child to stop as Ctrl-C would: its run's first signal, so the bots leave and the report is written.
#[cfg(unix)]
fn interrupt(child: &Child) {
    // SAFETY: kill(2) with the pid of a child this process started and has not yet waited for.
    unsafe {
        libc::kill(child.id() as libc::pid_t, libc::SIGINT);
    }
}

#[cfg(windows)]
fn interrupt(child: &Child) {
    unsafe extern "system" {
        fn GenerateConsoleCtrlEvent(event: u32, group: u32) -> i32;
    }
    const CTRL_BREAK_EVENT: u32 = 1;
    // SAFETY: a console API call with plain integers; the child is the leader of the process group it was started in.
    unsafe {
        GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, child.id());
    }
}

impl Shell {
    fn new(exe: PathBuf) -> Shell {
        let (sender, receiver) = crossbeam_channel::unbounded();
        let history_file = crate::update::cache_dir().map(|dir| dir.join("history"));
        let mut history: Vec<String> = history_file
            .as_ref()
            .and_then(|path| std::fs::read_to_string(path).ok())
            .map(|text| text.lines().filter(|line| !line.trim().is_empty()).map(str::to_owned).collect())
            .unwrap_or_default();
        if history.len() > HISTORY_MAX {
            history.drain(..history.len() - HISTORY_MAX);
        }
        let mut shell = Shell {
            exe,
            model: Model::new(),
            input: String::new(),
            cursor: 0,
            history,
            recalled: None,
            history_file,
            output: VecDeque::new(),
            scroll: 0,
            page: 10,
            jobs: Vec::new(),
            next_job: 1,
            sender,
            receiver,
            cycle: None,
            leave_armed: None,
            leaving: None,
        };
        shell.say(
            Tone::Info,
            concat!(
                "azaleajs ",
                env!("CARGO_PKG_VERSION"),
                ": type a command. Tab completes, help lists them, Ctrl-D leaves."
            ),
        );
        shell.say(Tone::Plain, "");
        for example in [
            "run survival:50 --server localhost:25565 --duration 10m",
            "run --mix survival:6,miner:2,builder:1 --count 500 --threads 8 --join-rate 20",
            "list",
            "mcp install",
        ] {
            shell.say(Tone::Echo, example);
        }
        shell.say(Tone::Plain, "");
        shell.load_catalog();
        shell
    }

    /// Asks a child for the archetypes and scenarios, for the colours and the completions.
    fn load_catalog(&self) {
        let exe = self.exe.clone();
        let sender = self.sender.clone();
        let _ = std::thread::Builder::new().name("azaleajs-shell-catalog".to_owned()).spawn(move || {
            let output = Command::new(exe)
                .args(["list", "--json"])
                .env("AZALEAJS_NO_UPDATE_CHECK", "1")
                .stdin(Stdio::null())
                .stderr(Stdio::null())
                .output();
            if let Ok(output) = output
                && let Ok(catalog) = serde_json::from_slice(&output.stdout)
            {
                let _ = sender.send(Message::Catalog(catalog));
            }
        });
    }

    fn say(&mut self, tone: Tone, text: impl Into<String>) {
        self.output.push_back(OutLine { tone, text: text.into() });
        if self.output.len() > OUTPUT_MAX {
            self.output.pop_front();
        }
    }

    fn start(&mut self, line: &str, arguments: Vec<String>) {
        let mut command = Command::new(&self.exe);
        command
            .args(&arguments)
            .env("AZALEAJS_NO_UPDATE_CHECK", "1")
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt as _;
            // CREATE_NEW_PROCESS_GROUP: so interrupt() reaches this child alone.
            command.creation_flags(0x0000_0200);
        }
        let mut child = match command.spawn() {
            Ok(child) => child,
            Err(error) => {
                self.say(Tone::Bad, format!("could not start {}: {error}", self.exe.display()));
                return;
            }
        };
        let id = self.next_job;
        self.next_job += 1;
        if let Some(stdout) = child.stdout.take() {
            pump(id, stdout, self.sender.clone());
        }
        if let Some(stderr) = child.stderr.take() {
            pump(id, stderr, self.sender.clone());
        }
        self.jobs.push(Job {
            id,
            line: line.to_owned(),
            child,
            started: Instant::now(),
            latest: String::new(),
            closed: 0,
            stops: 0,
        });
    }

    /// The first stop asks the command to finish (its report is written); a second one ends it.
    fn stop(&mut self, id: u32) {
        let Some(job) = self.jobs.iter_mut().find(|job| job.id == id) else {
            self.say(Tone::Bad, format!("nothing running is [{id}]"));
            return;
        };
        job.stops += 1;
        let line = if job.stops == 1 {
            interrupt(&job.child);
            format!("[{id}] stopping (again to end it at once)")
        } else {
            let _ = job.child.kill();
            format!("[{id}] ended")
        };
        self.say(Tone::Info, line);
    }

    fn on_message(&mut self, message: Message) {
        match message {
            Message::Catalog(catalog) => self.model.set_catalog(&catalog),
            Message::Line { job, text } => {
                let several = self.jobs.len() > 1;
                if let Some(running) = self.jobs.iter_mut().find(|running| running.id == job)
                    && !text.trim().is_empty()
                {
                    running.latest = text.trim().to_owned();
                }
                let tone =
                    if text.starts_with("azaleajs: ") || text.starts_with("error") { Tone::Bad } else { Tone::Plain };
                self.say(tone, if several { format!("[{job}] {text}") } else { text });
            }
            Message::Closed { job } => {
                let Some(at) = self.jobs.iter().position(|running| running.id == job) else { return };
                self.jobs[at].closed += 1;
                if self.jobs[at].closed < 2 {
                    return;
                }
                let mut done = self.jobs.remove(at);
                let took = clock(done.started.elapsed());
                match done.child.wait() {
                    Ok(status) if status.success() => {
                        self.say(Tone::Good, format!("[{job}] {}: done in {took}", done.line));
                    }
                    Ok(status) => {
                        let how =
                            status.code().map_or_else(|| "ended by a signal".to_owned(), |code| format!("exit {code}"));
                        self.say(Tone::Bad, format!("[{job}] {}: {how} after {took}", done.line));
                    }
                    Err(error) => self.say(Tone::Bad, format!("[{job}] {}: {error}", done.line)),
                }
            }
        }
    }

    fn remember(&mut self, line: &str) {
        if self.history.last().is_some_and(|last| last == line) {
            return;
        }
        self.history.push(line.to_owned());
        if let Some(path) = &self.history_file {
            if let Some(folder) = path.parent() {
                let _ = std::fs::create_dir_all(folder);
            }
            if let Ok(mut file) = std::fs::OpenOptions::new().create(true).append(true).open(path) {
                let _ = writeln!(file, "{line}");
            }
        }
    }

    fn help(&mut self) {
        let lines: Vec<String> = self
            .model
            .commands
            .iter()
            .filter(|command| !matches!(command.name.as_str(), "mcp-bridge" | "drive" | "quit"))
            .map(|command| format!("  {:<8} {}", command.name, command.about))
            .collect();
        for line in lines {
            self.say(Tone::Plain, line);
        }
        self.say(Tone::Info, "help <command> shows its flags. Tab completes; Up and Down recall; PgUp and PgDn scroll; Ctrl-C stops the newest run.");
    }

    fn submit(&mut self) {
        let line = std::mem::take(&mut self.input).trim().to_owned();
        self.cursor = 0;
        self.recalled = None;
        self.scroll = 0;
        if line.is_empty() {
            return;
        }
        self.say(Tone::Echo, line.clone());
        self.remember(&line);
        let mut words: Vec<String> = highlight::words(&line).into_iter().map(|word| word.text).collect();
        if words.first().is_some_and(|first| first == "azaleajs") {
            words.remove(0);
        }
        let Some(first) = words.first().cloned() else { return };
        match first.as_str() {
            "exit" | "quit" => self.leave(),
            "clear" => self.output.clear(),
            "jobs" => {
                if self.jobs.is_empty() {
                    self.say(Tone::Info, "nothing is running");
                }
                let lines: Vec<String> = self
                    .jobs
                    .iter()
                    .map(|job| format!("[{}] {} ({})", job.id, job.line, clock(job.started.elapsed())))
                    .collect();
                for line in lines {
                    self.say(Tone::Plain, line);
                }
            }
            "stop" => match words.get(1).map(String::as_str) {
                None => match self.jobs.last().map(|job| job.id) {
                    Some(id) => self.stop(id),
                    None => self.say(Tone::Info, "nothing is running"),
                },
                Some("all") => {
                    for id in self.jobs.iter().map(|job| job.id).collect::<Vec<_>>() {
                        self.stop(id);
                    }
                }
                Some(word) => match word.parse() {
                    Ok(id) => self.stop(id),
                    Err(_) => self.say(Tone::Bad, "stop, stop <n> or stop all"),
                },
            },
            "help" if words.len() == 1 => self.help(),
            "help" => {
                words.remove(0);
                words.push("--help".to_owned());
                self.start(&line, words);
            }
            "mcp" if !matches!(words.get(1).map(String::as_str), Some("install" | "uninstall" | "--help" | "-h")) => {
                self.say(Tone::Bad, "mcp speaks MCP on its stdio, so an agent starts it, not this shell; mcp install registers it with your agents");
            }
            "mcp-bridge" | "drive" => {
                self.say(
                    Tone::Bad,
                    format!("{first} speaks a protocol on its stdio; start it from the program that drives it"),
                );
            }
            _ => self.start(&line, words),
        }
    }

    fn leave(&mut self) {
        if self.leaving.is_some() {
            return;
        }
        for job in &mut self.jobs {
            if job.stops == 0 {
                job.stops = 1;
                interrupt(&job.child);
            }
        }
        if !self.jobs.is_empty() {
            self.say(Tone::Info, "stopping what is running, then leaving (Ctrl-C to leave now)");
        }
        self.leaving = Some(Instant::now());
    }

    fn insert(&mut self, text: &str) {
        let text: String = text.chars().filter(|ch| !ch.is_control()).collect();
        self.input.insert_str(self.cursor, &text);
        self.cursor += text.len();
    }

    fn previous_boundary(&self) -> usize {
        self.input[..self.cursor].char_indices().next_back().map_or(0, |(at, _)| at)
    }

    fn next_boundary(&self) -> usize {
        self.input[self.cursor..].chars().next().map_or(self.cursor, |ch| self.cursor + ch.len_utf8())
    }

    fn word_left(&self) -> usize {
        let head = self.input[..self.cursor].trim_end();
        head.rfind(char::is_whitespace).map_or(0, |at| at + 1)
    }

    fn word_right(&self) -> usize {
        let tail = &self.input[self.cursor..];
        let skipped = tail.len() - tail.trim_start().len();
        tail[skipped..].find(char::is_whitespace).map_or(self.input.len(), |at| self.cursor + skipped + at)
    }

    fn recall(&mut self, back: bool) {
        let at = match (&self.recalled, back) {
            (None, true) if !self.history.is_empty() => self.history.len() - 1,
            (Some((at, _)), true) => at.saturating_sub(1),
            (Some((at, _)), false) if at + 1 < self.history.len() => at + 1,
            (Some(_), false) => {
                if let Some((_, typed)) = self.recalled.take() {
                    self.input = typed;
                    self.cursor = self.input.len();
                }
                return;
            }
            _ => return,
        };
        let typed = self.recalled.take().map_or_else(|| self.input.clone(), |(_, typed)| typed);
        self.recalled = Some((at, typed));
        self.input = self.history[at].clone();
        self.cursor = self.input.len();
    }

    fn put(&mut self, start: usize, candidate: &Candidate, space: bool) {
        self.input.replace_range(start..self.cursor, &candidate.text);
        self.cursor = start + candidate.text.len();
        if space && candidate.space && !self.input[self.cursor..].starts_with(' ') {
            self.input.insert(self.cursor, ' ');
            self.cursor += 1;
        }
    }

    /// Tab: the one candidate, else as far as they all agree, else each in turn.
    fn tab(&mut self, back: bool) {
        if let Some(mut cycle) = self.cycle.take() {
            let count = cycle.candidates.len();
            cycle.index = if back { (cycle.index + count - 1) % count } else { (cycle.index + 1) % count };
            let candidate = cycle.candidates[cycle.index].clone();
            self.put(cycle.start, &candidate, false);
            self.cycle = Some(cycle);
            return;
        }
        let Completion { range, candidates } = highlight::complete(&self.input, self.cursor, &self.model);
        match candidates.as_slice() {
            [] => {}
            [only] => self.put(range.start, only, true),
            _ => {
                let shared = highlight::common_prefix(&candidates).to_owned();
                if shared.len() > range.len() {
                    self.input.replace_range(range.clone(), &shared);
                    self.cursor = range.start + shared.len();
                } else {
                    let first = candidates[0].clone();
                    self.put(range.start, &first, false);
                    self.cycle = Some(Cycle { start: range.start, candidates, index: 0 });
                }
            }
        }
    }

    fn on_key(&mut self, key: KeyEvent) {
        if key.kind == KeyEventKind::Release {
            return;
        }
        let control = key.modifiers.contains(KeyModifiers::CONTROL);
        let alt = key.modifiers.contains(KeyModifiers::ALT);
        let shift = key.modifiers.contains(KeyModifiers::SHIFT);
        if !matches!(key.code, KeyCode::Tab | KeyCode::BackTab) {
            self.cycle = None;
        }
        if !(control && key.code == KeyCode::Char('c')) {
            self.leave_armed = None;
        }
        match key.code {
            KeyCode::Char('c') if control => {
                if self.leaving.is_some() {
                    self.kill_all();
                } else if !self.input.is_empty() {
                    self.input.clear();
                    self.cursor = 0;
                    self.recalled = None;
                } else if let Some(id) = self.jobs.last().map(|job| job.id) {
                    self.stop(id);
                } else if self.leave_armed.is_some() {
                    self.leave();
                } else {
                    self.leave_armed = Some(Instant::now());
                }
            }
            KeyCode::Char('d') if control => {
                if self.input.is_empty() {
                    self.leave();
                } else if self.cursor < self.input.len() {
                    let end = self.next_boundary();
                    self.input.replace_range(self.cursor..end, "");
                }
            }
            KeyCode::Char('l') if control => self.output.clear(),
            KeyCode::Char('a') if control => self.cursor = 0,
            KeyCode::Char('e') if control => self.cursor = self.input.len(),
            KeyCode::Char('u') if control => {
                self.input.replace_range(..self.cursor, "");
                self.cursor = 0;
            }
            KeyCode::Char('k') if control => self.input.truncate(self.cursor),
            KeyCode::Char('w') if control => {
                let start = self.word_left();
                self.input.replace_range(start..self.cursor, "");
                self.cursor = start;
            }
            KeyCode::Backspace if alt || control => {
                let start = self.word_left();
                self.input.replace_range(start..self.cursor, "");
                self.cursor = start;
            }
            KeyCode::Char('p') if control => self.recall(true),
            KeyCode::Char('n') if control => self.recall(false),
            KeyCode::Char('b') if alt => self.cursor = self.word_left(),
            KeyCode::Char('f') if alt => self.cursor = self.word_right(),
            KeyCode::Char(ch) if !control && !alt => {
                let mut buffer = [0u8; 4];
                self.insert(ch.encode_utf8(&mut buffer));
            }
            KeyCode::Enter => self.submit(),
            KeyCode::Tab => self.tab(false),
            KeyCode::BackTab => self.tab(true),
            KeyCode::Backspace => {
                let start = self.previous_boundary();
                self.input.replace_range(start..self.cursor, "");
                self.cursor = start;
            }
            KeyCode::Delete => {
                let end = self.next_boundary();
                self.input.replace_range(self.cursor..end, "");
            }
            KeyCode::Left if control || alt => self.cursor = self.word_left(),
            KeyCode::Right if control || alt => self.cursor = self.word_right(),
            KeyCode::Left => self.cursor = self.previous_boundary(),
            KeyCode::Right => self.cursor = self.next_boundary(),
            KeyCode::Home => self.cursor = 0,
            KeyCode::End => self.cursor = self.input.len(),
            KeyCode::Up if shift => self.scroll += 1,
            KeyCode::Down if shift => self.scroll = self.scroll.saturating_sub(1),
            KeyCode::Up => self.recall(true),
            KeyCode::Down => self.recall(false),
            KeyCode::PageUp => self.scroll += self.page.saturating_sub(1).max(1),
            KeyCode::PageDown => self.scroll = self.scroll.saturating_sub(self.page.saturating_sub(1).max(1)),
            KeyCode::Esc => self.scroll = 0,
            _ => {}
        }
    }

    fn kill_all(&mut self) {
        for job in &mut self.jobs {
            let _ = job.child.kill();
            let _ = job.child.wait();
        }
        self.jobs.clear();
    }

    fn output_segments(&self, line: &OutLine) -> Vec<Segment> {
        match line.tone {
            Tone::Echo => {
                let mut segments = vec![(PROMPT.to_owned(), dim())];
                segments.extend(coloured(&line.text, &self.model));
                segments
            }
            Tone::Plain => vec![(line.text.clone(), Style::default())],
            Tone::Info => vec![(line.text.clone(), dim())],
            Tone::Good => vec![(line.text.clone(), Style::default().fg(Color::Green))],
            Tone::Bad => vec![(line.text.clone(), Style::default().fg(Color::Red))],
        }
    }

    /// The rows of the output that show in `height` rows, the scroll applied (and held to what there is).
    fn output_rows(&mut self, width: usize, height: usize) -> Vec<Line<'static>> {
        let mut rows: Vec<Line<'static>> = Vec::new();
        let wanted = height + self.scroll;
        for line in self.output.iter().rev() {
            let mut wrapped = wrap(&self.output_segments(line), width);
            wrapped.reverse();
            rows.extend(wrapped);
            if rows.len() >= wanted {
                break;
            }
        }
        self.scroll = self.scroll.min(rows.len().saturating_sub(height));
        let mut shown: Vec<Line<'static>> = rows.into_iter().skip(self.scroll).take(height).collect();
        shown.reverse();
        shown
    }

    fn draw(&mut self, frame: &mut Frame) {
        let job_rows = self.jobs.len().min(JOB_ROWS) as u16;
        let [output_area, jobs_area, input_area, hint_area] = Layout::vertical([
            Constraint::Min(1),
            Constraint::Length(job_rows),
            Constraint::Length(2),
            Constraint::Length(1),
        ])
        .areas(frame.area());
        let width = output_area.width as usize;

        self.page = output_area.height as usize;
        let rows = self.output_rows(width, output_area.height as usize);
        let blank = (output_area.height as usize).saturating_sub(rows.len()) as u16;
        let output_rect = Rect { y: output_area.y + blank, height: output_area.height - blank, ..output_area };
        frame.render_widget(Paragraph::new(rows), output_rect);

        let hidden = self.jobs.len().saturating_sub(JOB_ROWS);
        let job_lines: Vec<Line> = self
            .jobs
            .iter()
            .skip(hidden)
            .map(|job| {
                let head = format!("● [{}] {} ", job.id, clock(job.started.elapsed()));
                let room = width.saturating_sub(head.width());
                let latest = if job.latest.is_empty() { job.line.as_str() } else { job.latest.as_str() };
                let colour = if job.stops > 0 { Color::Yellow } else { Color::Green };
                Line::from(vec![Span::styled(head, Style::default().fg(colour)), Span::raw(truncated(latest, room))])
            })
            .collect();
        frame.render_widget(Paragraph::new(job_lines), jobs_area);

        let scrolled =
            if self.scroll > 0 { format!(" {} rows up, Esc to the end ", self.scroll) } else { String::new() };
        let block =
            Block::default().borders(Borders::TOP).border_style(dim()).title(Line::from(scrolled).right_aligned());
        let inner = block.inner(input_area);
        frame.render_widget(block, input_area);

        // The input, slid left when the cursor would pass the right edge.
        let prompt_width = PROMPT.width();
        let room = (inner.width as usize).saturating_sub(prompt_width).max(1);
        let column_of = |byte: usize| self.input[..byte].width();
        let cursor_column = column_of(self.cursor);
        let slide = cursor_column.saturating_sub(room - 1);
        let mut spans = vec![Span::styled(PROMPT, Style::default().fg(Color::Cyan))];
        let mut column = 0;
        for (text, style) in coloured(&self.input, &self.model) {
            let mut part = String::new();
            for ch in text.chars() {
                let wide = ch.width().unwrap_or(0);
                if column >= slide && column + wide <= slide + room {
                    part.push(ch);
                }
                column += wide;
            }
            spans.push(Span::styled(part, style));
        }
        frame.render_widget(Paragraph::new(Line::from(spans)), inner);
        let cursor_x = inner.x + (prompt_width + cursor_column - slide) as u16;
        frame.set_cursor_position((cursor_x.min(inner.x + inner.width.saturating_sub(1)), inner.y));

        // What could come next, above the line.
        let (start, candidates, picked) = match &self.cycle {
            Some(cycle) => (cycle.start, cycle.candidates.clone(), Some(cycle.index)),
            None => {
                let completion = highlight::complete(&self.input, self.cursor, &self.model);
                let typing = !completion.range.is_empty();
                let only_itself = completion.candidates.len() == 1
                    && completion.candidates[0].text == self.input[completion.range.clone()];
                if typing && !only_itself {
                    (completion.range.start, completion.candidates, None)
                } else {
                    (0, Vec::new(), None)
                }
            }
        };
        if !candidates.is_empty() && output_area.height as usize >= 4 {
            let first = picked.map_or(0, |picked| picked.saturating_sub(POPUP_ROWS - 1));
            let shown: Vec<&Candidate> = candidates.iter().skip(first).take(POPUP_ROWS).collect();
            let name_width = shown.iter().map(|candidate| candidate.text.width()).max().unwrap_or(0);
            let box_width = (width.saturating_sub(2))
                .min(name_width + 2 + shown.iter().map(|c| c.help.width()).max().unwrap_or(0).min(70))
                + 2;
            let box_height = (shown.len() + 2).min(output_area.height as usize);
            let x = (prompt_width + column_of(start)).saturating_sub(slide + 1).min(width.saturating_sub(box_width));
            let rect = Rect {
                x: frame.area().x + x as u16,
                y: input_area.y.saturating_sub(box_height as u16),
                width: box_width.min(width) as u16,
                height: box_height as u16,
            };
            let help_room = box_width.saturating_sub(name_width + 4);
            let lines: Vec<Line> = shown
                .iter()
                .enumerate()
                .map(|(index, candidate)| {
                    let mut name = Style::default().fg(Color::Cyan);
                    if picked == Some(first + index) {
                        name = name.add_modifier(Modifier::REVERSED);
                    }
                    Line::from(vec![
                        Span::styled(format!("{:<name_width$}", candidate.text), name),
                        Span::styled(format!("  {}", truncated(&candidate.help, help_room)), dim()),
                    ])
                })
                .collect();
            let more = candidates.len().saturating_sub(first + shown.len());
            let title = if more > 0 { format!(" {more} more ") } else { String::new() };
            frame.render_widget(Clear, rect);
            frame.render_widget(
                Paragraph::new(lines)
                    .block(Block::bordered().border_style(dim()).title_bottom(Line::from(title).right_aligned())),
                rect,
            );
        }

        let hint = if self.leave_armed.is_some() {
            "Ctrl-C again to leave".to_owned()
        } else if self.input.trim().is_empty() {
            "Tab complete · Up/Down history · PgUp/PgDn scroll · Ctrl-C stop the newest run · Ctrl-D leave".to_owned()
        } else {
            highlight::hint(&self.input, self.cursor, &self.model).unwrap_or_default()
        };
        frame.render_widget(Paragraph::new(Span::styled(truncated(&hint, width), dim())), hint_area);
    }

    fn main_loop(&mut self, terminal: &mut DefaultTerminal) -> Result<()> {
        let mut dirty = true;
        let mut drawn = Instant::now();
        loop {
            if dirty || (!self.jobs.is_empty() && drawn.elapsed() >= Duration::from_secs(1)) {
                terminal.draw(|frame| self.draw(frame))?;
                dirty = false;
                drawn = Instant::now();
            }
            let wait = Duration::from_millis(if self.jobs.is_empty() { 200 } else { 50 });
            if event::poll(wait)? {
                loop {
                    match event::read()? {
                        Event::Key(key) => self.on_key(key),
                        Event::Paste(text) => {
                            self.cycle = None;
                            self.insert(&text.replace(['\n', '\r'], " "));
                        }
                        _ => {}
                    }
                    dirty = true;
                    if !event::poll(Duration::ZERO)? {
                        break;
                    }
                }
            }
            while let Ok(message) = self.receiver.try_recv() {
                self.on_message(message);
                dirty = true;
            }
            if let Some(since) = self.leaving
                && (self.jobs.is_empty() || since.elapsed() >= LEAVE_WAIT)
            {
                return Ok(());
            }
        }
    }
}

/// The shell, until the user leaves. The terminal is put back whatever happens (ratatui's panic hook too).
pub fn run() -> Result<i32> {
    let mut shell = Shell::new(std::env::current_exe()?);
    let mut terminal = ratatui::init();
    let _ = ratatui::crossterm::execute!(std::io::stdout(), event::EnableBracketedPaste);
    let result = shell.main_loop(&mut terminal);
    let _ = ratatui::crossterm::execute!(std::io::stdout(), event::DisableBracketedPaste);
    ratatui::restore();
    shell.kill_all();
    result.map(|()| 0)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn child_lines_lose_their_escapes_and_keep_the_last_redraw() {
        assert_eq!(clean(b"\x1b[1;32mok\x1b[0m done\r\n"), "ok done");
        assert_eq!(clean(b"10%\r50%\r100%\n"), "100%");
        assert_eq!(clean(b"a\tb\x07\n"), "a    b");
        assert_eq!(clean(b"\x1b]0;title\x07text\n"), "text");
    }

    #[test]
    fn rows_break_where_the_width_runs_out_and_keep_their_styles() {
        let red = Style::default().fg(Color::Red);
        let rows = wrap(&[("abcd".to_owned(), Style::default()), ("efgh".to_owned(), red)], 6);
        assert_eq!(rows.len(), 2);
        assert_eq!(rows[0].to_string(), "abcdef");
        assert_eq!(rows[1].to_string(), "gh");
        assert_eq!(rows[1].spans[0].style, red);
        assert_eq!(wrap(&[], 10).len(), 1);
    }

    #[test]
    fn long_text_is_cut_to_the_width_with_an_ellipsis() {
        assert_eq!(truncated("short", 10), "short");
        assert_eq!(truncated("a long line", 6), "a lon…");
        assert_eq!(clock(Duration::from_secs(75)), "1:15");
        assert_eq!(clock(Duration::from_secs(3723)), "1:02:03");
    }
}
