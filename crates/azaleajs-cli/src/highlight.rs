//! How the shell reads a command line: its words, what each one is (for the colours), what could complete the word
//! under the cursor, and the help for where the cursor is. No terminal here: shell.rs draws what this says.

use std::ops::Range;

use clap::CommandFactory as _;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Command,
    Flag,
    /// An archetype, a scenario, or one of a flag's listed values.
    Name,
    Number,
    Path,
    Quoted,
    Punct,
    Value,
    /// A command, flag or name nothing knows.
    Unknown,
    Plain,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Piece {
    pub range: Range<usize>,
    pub kind: Kind,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Word {
    /// The bytes of the line the word takes, quotes included.
    pub range: Range<usize>,
    /// The word without its quotes and backslashes.
    pub text: String,
    pub quoted: bool,
}

/// The line split as a shell would: blanks separate, '...' and "..." keep them, a backslash keeps the next character.
/// A quote left open runs to the end.
pub fn words(line: &str) -> Vec<Word> {
    let mut out = Vec::new();
    let mut chars = line.char_indices().peekable();
    while let Some(&(start, first)) = chars.peek() {
        if first.is_whitespace() {
            chars.next();
            continue;
        }
        let mut text = String::new();
        let mut quoted = false;
        let mut end = start;
        let mut quote: Option<char> = None;
        while let Some(&(at, ch)) = chars.peek() {
            if quote.is_none() && ch.is_whitespace() {
                break;
            }
            chars.next();
            end = at + ch.len_utf8();
            match quote {
                Some(open) if ch == open => quote = None,
                Some('"') | None if ch == '\\' => {
                    // Its text is no longer the bytes of the line, so it is coloured whole, like a quoted word.
                    quoted = true;
                    if let Some((next_at, next)) = chars.next() {
                        text.push(next);
                        end = next_at + next.len_utf8();
                    }
                }
                None if ch == '\'' || ch == '"' => {
                    quote = Some(ch);
                    quoted = true;
                }
                _ => text.push(ch),
            }
        }
        out.push(Word { range: start..end, text, quoted });
    }
    out
}

#[derive(Clone, Debug, Default)]
pub struct Flag {
    pub long: Option<String>,
    pub short: Option<char>,
    pub help: String,
    pub takes_value: bool,
    pub values: Vec<String>,
}

#[derive(Clone, Debug, Default)]
pub struct CommandInfo {
    pub name: String,
    pub about: String,
    pub flags: Vec<Flag>,
    pub subcommands: Vec<CommandInfo>,
}

impl CommandInfo {
    fn of(command: &clap::Command) -> CommandInfo {
        let flags = command
            .get_arguments()
            .filter(|argument| !argument.is_positional())
            .map(|argument| Flag {
                long: argument.get_long().map(str::to_owned),
                short: argument.get_short(),
                help: argument.get_help().map(ToString::to_string).unwrap_or_default().replace('\n', " "),
                takes_value: argument.get_action().takes_values(),
                values: argument.get_possible_values().iter().map(|value| value.get_name().to_owned()).collect(),
            })
            .collect();
        CommandInfo {
            name: command.get_name().to_owned(),
            about: command.get_about().map(ToString::to_string).unwrap_or_default(),
            flags,
            subcommands: command
                .get_subcommands()
                .filter(|sub| sub.get_name() != "help")
                .map(CommandInfo::of)
                .collect(),
        }
    }

    fn builtin(name: &str, about: &str) -> CommandInfo {
        CommandInfo { name: name.to_owned(), about: about.to_owned(), ..Default::default() }
    }

    fn flag(&self, word: &str) -> Option<&Flag> {
        if let Some(long) = word.strip_prefix("--") {
            let long = long.split('=').next().unwrap_or(long);
            return self.flags.iter().find(|flag| flag.long.as_deref() == Some(long));
        }
        let short = word.strip_prefix('-')?.chars().next()?;
        self.flags.iter().find(|flag| flag.short == Some(short))
    }
}

/// The shell's own commands, beside the binary's.
pub const BUILTINS: &[(&str, &str)] = &[
    ("help", "The commands; help <command> for one's flags."),
    ("jobs", "The commands still running."),
    ("stop", "Stop a running command: the newest, stop <n>, or stop all. Its bots leave and the report is written."),
    ("clear", "Clear the output."),
    ("exit", "Leave (running commands are stopped first)."),
    ("quit", "Leave (running commands are stopped first)."),
];

#[derive(Clone, Debug, Default)]
pub struct Model {
    pub commands: Vec<CommandInfo>,
    /// (name, description), once azaleajs list has answered.
    pub archetypes: Vec<(String, String)>,
    pub scenarios: Vec<(String, String)>,
    pub catalog_loaded: bool,
}

impl Model {
    pub fn new() -> Model {
        let mut root = crate::options::Cli::command();
        root.build();
        let mut commands: Vec<CommandInfo> =
            root.get_subcommands().filter(|command| command.get_name() != "help").map(CommandInfo::of).collect();
        commands.extend(BUILTINS.iter().map(|(name, about)| CommandInfo::builtin(name, about)));
        Model { commands, ..Default::default() }
    }

    /// The catalogue of azaleajs list --json.
    pub fn set_catalog(&mut self, catalog: &serde_json::Value) {
        let pairs = |list: &serde_json::Value, key: &str| -> Vec<(String, String)> {
            let text = |value: &serde_json::Value| value.as_str().unwrap_or_default().to_owned();
            list.as_array().into_iter().flatten().map(|item| (text(&item[key]), text(&item["description"]))).collect()
        };
        self.archetypes = pairs(&catalog["archetypes"], "id");
        self.scenarios = pairs(&catalog["scenarios"], "name");
        self.catalog_loaded = true;
    }

    /// The command the first words name (subcommands followed), and how many words that took.
    fn context(&self, words: &[Word]) -> (Option<&CommandInfo>, usize) {
        let Some(first) = words.first() else { return (None, 0) };
        let Some(mut command) = self.commands.iter().find(|command| command.name == first.text) else {
            return (None, 0);
        };
        let mut taken = 1;
        while let Some(word) = words.get(taken) {
            match command.subcommands.iter().find(|sub| sub.name == word.text) {
                Some(sub) => command = sub,
                None => break,
            }
            taken += 1;
        }
        (Some(command), taken)
    }

    fn is_archetype(&self, name: &str) -> bool {
        self.archetypes.iter().any(|(id, _)| id == name)
    }

    fn is_scenario(&self, name: &str) -> bool {
        self.scenarios.iter().any(|(id, _)| id == name)
    }
}

fn is_number(text: &str) -> bool {
    let digits = text.trim_end_matches(|c: char| c.is_ascii_alphabetic());
    let unit = &text[digits.len()..];
    !digits.is_empty() && digits.parse::<f64>().is_ok() && matches!(unit, "" | "ms" | "s" | "m" | "h")
}

fn is_path(text: &str) -> bool {
    text.contains('/')
        || text.contains('\\')
        || text.starts_with('.')
        || text.starts_with('~')
        || [".js", ".ts", ".mjs", ".json", ".png"].iter().any(|extension| text.ends_with(extension))
}

/// A crowd or a mix, archetype[:count],..., a scenario name, or a file.
fn spec_pieces(start: usize, text: &str, model: &Model, scenarios: bool, out: &mut Vec<Piece>) {
    if is_path(text) {
        out.push(Piece { range: start..start + text.len(), kind: Kind::Path });
        return;
    }
    let single = !text.contains(',') && !text.contains(':');
    let mut at = start;
    for (index, item) in text.split(',').enumerate() {
        if index > 0 {
            out.push(Piece { range: at..at + 1, kind: Kind::Punct });
            at += 1;
        }
        let (name, count) = match item.split_once(':') {
            Some((name, count)) => (name, Some(count)),
            None => (item, None),
        };
        let known = model.is_archetype(name) || (scenarios && single && model.is_scenario(name));
        let kind = if known {
            Kind::Name
        } else if model.catalog_loaded && !name.is_empty() {
            Kind::Unknown
        } else {
            Kind::Value
        };
        out.push(Piece { range: at..at + name.len(), kind });
        at += name.len();
        if let Some(count) = count {
            out.push(Piece { range: at..at + 1, kind: Kind::Punct });
            at += 1;
            let kind = if count.parse::<f64>().is_ok() { Kind::Number } else { Kind::Unknown };
            out.push(Piece { range: at..at + count.len(), kind });
            at += count.len();
        }
    }
}

fn value_pieces(start: usize, text: &str, flag: &Flag, model: &Model, out: &mut Vec<Piece>) {
    if flag.long.as_deref() == Some("mix") {
        spec_pieces(start, text, model, false, out);
        return;
    }
    // --ramp BOTS:EVERY: a count and a duration.
    if flag.long.as_deref() == Some("ramp")
        && let Some((bots, every)) = text.split_once(':')
    {
        let number = |text: &str| if is_number(text) { Kind::Number } else { Kind::Unknown };
        out.push(Piece { range: start..start + bots.len(), kind: number(bots) });
        out.push(Piece { range: start + bots.len()..start + bots.len() + 1, kind: Kind::Punct });
        out.push(Piece { range: start + bots.len() + 1..start + text.len(), kind: number(every) });
        return;
    }
    let kind = if !flag.values.is_empty() {
        if flag.values.iter().any(|value| value == text) { Kind::Name } else { Kind::Unknown }
    } else if is_number(text) {
        Kind::Number
    } else if is_path(text) {
        Kind::Path
    } else {
        Kind::Value
    };
    out.push(Piece { range: start..start + text.len(), kind });
}

/// What each part of the line is. The pieces are in order and do not overlap; the blanks between are in none.
pub fn highlight(line: &str, model: &Model) -> Vec<Piece> {
    let words = words(line);
    let mut out = Vec::new();
    let (command, taken) = model.context(&words);
    let Some(command) = command else {
        for (index, word) in words.iter().enumerate() {
            out.push(Piece { range: word.range.clone(), kind: if index == 0 { Kind::Unknown } else { Kind::Plain } });
        }
        return out;
    };
    for word in &words[..taken] {
        out.push(Piece { range: word.range.clone(), kind: Kind::Command });
    }
    let mut expects: Option<&Flag> = None;
    for word in &words[taken..] {
        let start = word.range.start;
        if word.quoted {
            expects = None;
            out.push(Piece { range: word.range.clone(), kind: Kind::Quoted });
            continue;
        }
        let text = word.text.as_str();
        if let Some(flag) = expects.take() {
            value_pieces(start, text, flag, model, &mut out);
            continue;
        }
        if text.starts_with('-') && text.len() > 1 && !is_number(text) {
            let Some(flag) = command.flag(text) else {
                out.push(Piece { range: word.range.clone(), kind: Kind::Unknown });
                continue;
            };
            let name_len =
                if text.starts_with("--") { text.find('=').unwrap_or(text.len()) } else { 2.min(text.len()) };
            out.push(Piece { range: start..start + name_len, kind: Kind::Flag });
            let mut rest = &text[name_len..];
            let mut at = start + name_len;
            if let Some(after) = rest.strip_prefix('=') {
                out.push(Piece { range: at..at + 1, kind: Kind::Punct });
                at += 1;
                rest = after;
            }
            if !rest.is_empty() {
                value_pieces(at, rest, flag, model, &mut out);
            } else if flag.takes_value && !text.ends_with('=') {
                expects = Some(flag);
            }
            continue;
        }
        match command.name.as_str() {
            "run" => spec_pieces(start, text, model, true, &mut out),
            "help" => {
                let known = model.commands.iter().any(|command| command.name == text);
                out.push(Piece { range: word.range.clone(), kind: if known { Kind::Command } else { Kind::Unknown } });
            }
            _ => {
                let kind = if is_number(text) {
                    Kind::Number
                } else if is_path(text) {
                    Kind::Path
                } else {
                    Kind::Plain
                };
                out.push(Piece { range: word.range.clone(), kind });
            }
        }
    }
    out
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Candidate {
    pub text: String,
    pub help: String,
    /// A blank follows it once it is in (not after a folder, or an archetype that may take :count).
    pub space: bool,
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Completion {
    /// The bytes of the line a candidate replaces: the start of what is being typed, to the cursor.
    pub range: Range<usize>,
    pub candidates: Vec<Candidate>,
}

const FILES_MAX: usize = 60;

fn files(prefix: &str) -> Vec<Candidate> {
    let (folder, base) = match prefix.rfind(['/', '\\']) {
        Some(at) => (&prefix[..=at], &prefix[at + 1..]),
        None => ("", prefix),
    };
    let Ok(entries) = std::fs::read_dir(if folder.is_empty() { "." } else { folder }) else { return Vec::new() };
    let mut out = Vec::new();
    for entry in entries.flatten() {
        let name = entry.file_name().to_string_lossy().into_owned();
        if !name.starts_with(base) || (name.starts_with('.') && !base.starts_with('.')) {
            continue;
        }
        let is_dir = entry.file_type().is_ok_and(|kind| kind.is_dir());
        let text = if is_dir { format!("{folder}{name}/") } else { format!("{folder}{name}") };
        out.push(Candidate { text, help: String::new(), space: !is_dir });
    }
    out.sort_by(|a, b| a.text.cmp(&b.text));
    out.truncate(FILES_MAX);
    out
}

fn named(list: &[(String, String)], prefix: &str, space: bool) -> Vec<Candidate> {
    list.iter()
        .filter(|(name, _)| name.starts_with(prefix))
        .map(|(name, help)| Candidate { text: name.clone(), help: help.clone(), space })
        .collect()
}

/// A crowd or mix being typed: the item after the last comma, completed with archetypes (and scenarios for a spec that
/// is one name so far).
fn spec_candidates(start: usize, text: &str, model: &Model, scenarios: bool) -> Completion {
    if is_path(text) {
        return Completion { range: start..start + text.len(), candidates: files(text) };
    }
    let item_at = text.rfind(',').map_or(0, |comma| comma + 1);
    let item = &text[item_at..];
    if item.contains(':') {
        return Completion::default();
    }
    let mut candidates = named(&model.archetypes, item, false);
    if scenarios && item_at == 0 {
        candidates.extend(named(&model.scenarios, item, true));
    }
    Completion { range: start + item_at..start + text.len(), candidates }
}

fn value_candidates(start: usize, text: &str, flag: &Flag, model: &Model) -> Completion {
    if flag.long.as_deref() == Some("mix") {
        return spec_candidates(start, text, model, false);
    }
    let candidates = if !flag.values.is_empty() {
        flag.values
            .iter()
            .filter(|value| value.starts_with(text))
            .map(|value| Candidate { text: value.clone(), help: String::new(), space: true })
            .collect()
    } else if is_path(text) {
        files(text)
    } else {
        Vec::new()
    };
    Completion { range: start..start + text.len(), candidates }
}

/// What could stand where the cursor is.
pub fn complete(line: &str, cursor: usize, model: &Model) -> Completion {
    let head = &line[..cursor];
    let mut before = words(head);
    let current = match before.last() {
        Some(last) if last.range.end == cursor && !head.ends_with(char::is_whitespace) => before.pop(),
        _ => None,
    };
    if current.as_ref().is_some_and(|word| word.quoted) {
        return Completion::default();
    }
    let (start, text) = current.map_or((cursor, String::new()), |word| (word.range.start, word.text));
    let text = text.as_str();
    let commands = |list: &[CommandInfo]| -> Vec<Candidate> {
        list.iter()
            .filter(|command| command.name.starts_with(text))
            .map(|command| Candidate { text: command.name.clone(), help: command.about.clone(), space: true })
            .collect()
    };
    if before.is_empty() {
        return Completion { range: start..cursor, candidates: commands(&model.commands) };
    }
    let (Some(command), taken) = model.context(&before) else { return Completion::default() };
    if text.starts_with('-') {
        if let (Some(equals), Some(flag)) = (text.find('='), command.flag(text)) {
            return value_candidates(start + equals + 1, &text[equals + 1..], flag, model);
        }
        let candidates = command
            .flags
            .iter()
            .filter_map(|flag| {
                let long = format!("--{}", flag.long.as_deref()?);
                long.starts_with(text).then(|| Candidate { text: long, help: flag.help.clone(), space: true })
            })
            .collect();
        return Completion { range: start..cursor, candidates };
    }
    if let Some(previous) = before.last().filter(|_| before.len() > taken)
        && !previous.quoted
        && previous.text.starts_with('-')
        && !previous.text.contains('=')
        && let Some(flag) = command.flag(&previous.text)
        && flag.takes_value
    {
        return value_candidates(start, text, flag, model);
    }
    if taken == before.len() && !command.subcommands.is_empty() {
        let candidates = commands(&command.subcommands);
        if !candidates.is_empty() {
            return Completion { range: start..cursor, candidates };
        }
    }
    match command.name.as_str() {
        "run" => spec_candidates(start, text, model, true),
        "help" => Completion { range: start..cursor, candidates: commands(&model.commands) },
        _ if is_path(text) => Completion { range: start..cursor, candidates: files(text) },
        _ => Completion::default(),
    }
}

/// The longest start every candidate shares.
pub fn common_prefix(candidates: &[Candidate]) -> &str {
    let Some(first) = candidates.first() else { return "" };
    let mut len = first.text.len();
    for candidate in &candidates[1..] {
        len = first
            .text
            .char_indices()
            .zip(candidate.text.chars())
            .take_while(|((at, a), b)| *at < len && a == b)
            .last()
            .map_or(0, |((at, a), _)| at + a.len_utf8());
    }
    &first.text[..len]
}

/// A line of help for where the cursor is: the flag being typed or given a value, else the command.
pub fn hint(line: &str, cursor: usize, model: &Model) -> Option<String> {
    let head = &line[..cursor];
    let words = words(head);
    let (command, taken) = model.context(&words);
    let command = command?;
    let typing = !head.ends_with(char::is_whitespace);
    let last = words.get(taken..)?.last();
    let flag_word = match last {
        Some(word) if word.text.starts_with('-') => Some(word),
        Some(_) if typing && words.len() >= taken + 2 => {
            let previous = &words[words.len() - 2];
            (previous.text.starts_with('-') && command.flag(&previous.text).is_some_and(|flag| flag.takes_value))
                .then_some(previous)
        }
        _ => None,
    };
    if let Some(flag) = flag_word.and_then(|word| command.flag(&word.text)) {
        let name =
            flag.long.as_ref().map_or_else(|| format!("-{}", flag.short.unwrap_or('?')), |long| format!("--{long}"));
        return Some(format!("{name}: {}", flag.help));
    }
    Some(format!("{}: {}", command.name, command.about))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn model() -> Model {
        let mut model = Model::new();
        model.set_catalog(&serde_json::json!({
            "archetypes": [
                { "id": "wanderer", "description": "walks about" },
                { "id": "miner", "description": "digs" },
                { "id": "mixer", "description": "" },
            ],
            "scenarios": [{ "name": "smoke", "bots": 3, "description": "a quick look" }],
        }));
        model
    }

    fn kinds(line: &str) -> Vec<(&str, Kind)> {
        highlight(line, &model()).into_iter().map(|piece| (&line[piece.range], piece.kind)).collect()
    }

    fn texts(line: &str) -> Vec<String> {
        complete(line, line.len(), &model()).candidates.into_iter().map(|candidate| candidate.text).collect()
    }

    #[test]
    fn words_keep_quotes_together_and_their_place_in_the_line() {
        let line = r#"run "my file.js" -o say='a b' x\ y"#;
        let words = words(line);
        let texts: Vec<&str> = words.iter().map(|word| word.text.as_str()).collect();
        assert_eq!(texts, ["run", "my file.js", "-o", "say=a b", "x y"]);
        assert_eq!(&line[words[1].range.clone()], "\"my file.js\"");
        assert!(words[1].quoted && !words[0].quoted);
        assert_eq!(super::words("  ").len(), 0);
        assert_eq!(super::words("say 'open").last().unwrap().text, "open");
    }

    #[test]
    fn a_run_line_is_told_apart_piece_by_piece() {
        assert_eq!(
            kinds("run wanderer:3,nope:x --threads 8 --bogus --auth=microsoft -n 5 --duration 10m"),
            [
                ("run", Kind::Command),
                ("wanderer", Kind::Name),
                (":", Kind::Punct),
                ("3", Kind::Number),
                (",", Kind::Punct),
                ("nope", Kind::Unknown),
                (":", Kind::Punct),
                ("x", Kind::Unknown),
                ("--threads", Kind::Flag),
                ("8", Kind::Number),
                ("--bogus", Kind::Unknown),
                ("--auth", Kind::Flag),
                ("=", Kind::Punct),
                ("microsoft", Kind::Name),
                ("-n", Kind::Flag),
                ("5", Kind::Number),
                ("--duration", Kind::Flag),
                ("10m", Kind::Number),
            ]
        );
        assert_eq!(kinds("run smoke"), [("run", Kind::Command), ("smoke", Kind::Name)]);
        assert_eq!(kinds("run ./mine.js"), [("run", Kind::Command), ("./mine.js", Kind::Path)]);
        assert_eq!(kinds("rnu smoke"), [("rnu", Kind::Unknown), ("smoke", Kind::Plain)]);
        assert_eq!(kinds("mcp install"), [("mcp", Kind::Command), ("install", Kind::Command)]);
        assert_eq!(kinds("stop 2"), [("stop", Kind::Command), ("2", Kind::Number)]);
        assert_eq!(
            kinds("run miner --ramp 25:2m"),
            [
                ("run", Kind::Command),
                ("miner", Kind::Name),
                ("--ramp", Kind::Flag),
                ("25", Kind::Number),
                (":", Kind::Punct),
                ("2m", Kind::Number)
            ]
        );
    }

    #[test]
    fn names_are_not_marked_unknown_before_the_catalogue_is_in() {
        let line = "run wanderer:3";
        let pieces = highlight(line, &Model::new());
        assert_eq!(pieces[1].kind, Kind::Value);
    }

    #[test]
    fn completion_follows_what_is_being_typed() {
        assert_eq!(texts("ru"), ["run"]);
        assert!(texts("").contains(&"list".to_owned()) && texts("").contains(&"stop".to_owned()));
        assert_eq!(texts("run --thr"), ["--threads"]);
        assert_eq!(texts("run wan"), ["wanderer"]);
        assert_eq!(texts("run s"), ["smoke"]);
        assert_eq!(texts("run wanderer:2,mi"), ["miner", "mixer"]);
        assert_eq!(texts("run --mix wanderer:2,s"), Vec::<String>::new());
        assert_eq!(texts("run wanderer:"), Vec::<String>::new());
        assert_eq!(texts("run --auth m"), ["microsoft"]);
        assert_eq!(texts("run --auth=o"), ["offline"]);
        assert_eq!(texts("mcp ins"), ["install"]);
        assert_eq!(texts("assets "), ["fetch"]);
        assert_eq!(texts("help li"), ["list"]);
        let completion = complete("run wanderer:2,mi", 17, &model());
        assert_eq!(completion.range, 15..17);
        assert_eq!(common_prefix(&completion.candidates), "mi");
    }

    #[test]
    fn the_hint_is_the_flag_under_the_cursor_else_the_command() {
        let model = model();
        assert!(hint("run --join-rate ", 16, &model).unwrap().starts_with("--join-rate: Logins a second"));
        assert!(hint("run --join-rate 2", 17, &model).unwrap().starts_with("--join-rate:"));
        assert!(hint("run smoke ", 10, &model).unwrap().starts_with("run: Run bots"));
        assert_eq!(hint("nope ", 5, &model), None);
    }
}
