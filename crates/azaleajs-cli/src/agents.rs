//! `azaleajs mcp install` and `mcp uninstall`: the MCP server registered with the coding agents on this machine.
//!
//! - Claude Code and Codex have a command for it (`claude mcp add --scope user`, `codex mcp add`), so that is run.
//! - opencode, Cursor and Claude Desktop read a JSON file, which is edited as text (jsonc.rs): the entry goes in, the
//!   rest stays byte for byte, comments included. A file that cannot be edited that way is left alone, with what to
//!   add by hand.
//!
//! An agent is one that is found here (its program on PATH, or its folder in the home directory) unless `--agent` names
//! it. What is registered is this binary's path and `mcp`, plus whatever follows `--`. `--dry-run` says what would be
//! run and shows the lines that would change.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

use anyhow::{Context, Result, bail};
use serde_json::{Value, json};

use crate::jsonc;
use crate::options::{McpInstallArgs, McpUninstallArgs};

/// The name the server is registered under.
const NAME: &str = "azaleajs";

#[derive(Clone, Copy, Debug, PartialEq, Eq, clap::ValueEnum)]
pub enum Agent {
    /// Claude Code
    Claude,
    Codex,
    Opencode,
    Cursor,
    /// Claude Desktop
    ClaudeDesktop,
}

impl Agent {
    const ALL: [Agent; 5] = [Agent::Claude, Agent::Codex, Agent::Opencode, Agent::Cursor, Agent::ClaudeDesktop];

    fn title(self) -> &'static str {
        match self {
            Agent::Claude => "Claude Code",
            Agent::Codex => "Codex",
            Agent::Opencode => "opencode",
            Agent::Cursor => "Cursor",
            Agent::ClaudeDesktop => "Claude Desktop",
        }
    }
}

/// Where the agents keep their things on this machine.
pub struct Places {
    /// Claude Code's user settings, where its user-scope servers are.
    claude_json: PathBuf,
    codex_toml: PathBuf,
    opencode_dir: PathBuf,
    cursor_dir: PathBuf,
    desktop_dir: PathBuf,
    /// The agents' programs that are on PATH.
    programs: BTreeMap<&'static str, PathBuf>,
}

fn env_path(name: &str) -> Option<PathBuf> {
    std::env::var_os(name).filter(|value| !value.is_empty()).map(PathBuf::from)
}

fn on_path(program: &str) -> Option<PathBuf> {
    let extensions: &[&str] = if cfg!(windows) { &[".exe", ".cmd", ".bat"] } else { &[""] };
    std::env::split_paths(&std::env::var_os("PATH")?)
        .flat_map(|folder| extensions.iter().map(move |extension| folder.join(format!("{program}{extension}"))))
        .find(|candidate| candidate.is_file())
}

impl Places {
    fn here() -> Result<Places> {
        let home = std::env::home_dir().context("no home directory")?;
        let mut places = Places::under(&home);
        // Where the agents themselves look when these are set.
        if let Some(dir) = env_path("CLAUDE_CONFIG_DIR") {
            places.claude_json = dir.join(".claude.json");
        }
        if let Some(dir) = env_path("CODEX_HOME") {
            places.codex_toml = dir.join("config.toml");
        }
        let config = env_path("XDG_CONFIG_HOME");
        if let Some(config) = &config {
            places.opencode_dir = config.join("opencode");
        }
        if cfg!(windows) {
            if let Some(roaming) = env_path("APPDATA") {
                places.desktop_dir = roaming.join("Claude");
            }
        } else if let Some(config) = config.filter(|_| !cfg!(target_os = "macos")) {
            places.desktop_dir = config.join("Claude");
        }
        for program in ["claude", "codex", "opencode"] {
            if let Some(path) = on_path(program) {
                places.programs.insert(program, path);
            }
        }
        Ok(places)
    }

    /// The places under a home directory, no program found.
    fn under(home: &Path) -> Places {
        let config = home.join(".config");
        Places {
            claude_json: home.join(".claude.json"),
            codex_toml: home.join(".codex").join("config.toml"),
            opencode_dir: config.join("opencode"),
            cursor_dir: home.join(".cursor"),
            desktop_dir: if cfg!(target_os = "macos") {
                home.join("Library").join("Application Support").join("Claude")
            } else if cfg!(windows) {
                home.join("AppData").join("Roaming").join("Claude")
            } else {
                config.join("Claude")
            },
            programs: BTreeMap::new(),
        }
    }
}

#[derive(Debug, PartialEq, Eq)]
enum Step {
    Run {
        program: PathBuf,
        args: Vec<String>,
    },
    /// `before` is None for a file that is not there yet.
    Write {
        path: PathBuf,
        before: Option<String>,
        after: String,
    },
}

#[derive(Debug, PartialEq, Eq)]
enum Plan {
    /// The agent is not on this machine: why it looks so.
    Absent(String),
    /// Nothing to do: how things are.
    Unchanged(String),
    Steps(Vec<Step>),
    /// It cannot be done safely: why, and what to do by hand.
    Refused(String),
}

fn strings(words: &[&str]) -> Vec<String> {
    words.iter().map(|word| (*word).to_owned()).collect()
}

/// A JSON-file agent: the file, the key its servers are under, and the entry for `command`.
fn file_plan(path: PathBuf, section: &str, entry: Option<Value>) -> Plan {
    let before = match std::fs::read_to_string(&path) {
        Ok(text) => Some(text),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => None,
        Err(error) => return Plan::Refused(format!("cannot read {}: {error}", path.display())),
    };
    let text = before.as_deref().unwrap_or_default();
    let Some(entry) = entry else {
        return match jsonc::remove(text, section, NAME) {
            Ok(Some(after)) => Plan::Steps(vec![Step::Write { path, before, after }]),
            Ok(None) => Plan::Unchanged("not registered".to_owned()),
            Err(error) => Plan::Refused(format!(
                "{} was left alone ({error:#}); take \"{NAME}\" out of its \"{section}\" by hand",
                path.display()
            )),
        };
    };
    if jsonc::parse(text).is_ok_and(|parsed| parsed[section][NAME] == entry) {
        return Plan::Unchanged(format!("already registered in {}", path.display()));
    }
    match jsonc::set(text, section, NAME, &entry) {
        Ok(after) => Plan::Steps(vec![Step::Write { path, before, after }]),
        Err(error) => Plan::Refused(format!(
            "{} was left alone ({error:#}); add this to its \"{section}\" by hand: \"{NAME}\": {entry}",
            path.display()
        )),
    }
}

/// What registering (`command`: the program and its arguments) or unregistering (None) takes for one agent. `named`:
/// the agent was asked for, so its files are made even when nothing of it is here.
fn plan(agent: Agent, places: &Places, command: Option<&[String]>, named: bool) -> Plan {
    let missing = |folder: &Path| Plan::Absent(format!("no {}", folder.display()));
    let (program, arguments) = match command {
        Some([program, arguments @ ..]) => (program.as_str(), arguments),
        _ => ("", &[][..]),
    };
    let install = command.is_some();
    match agent {
        Agent::Claude | Agent::Codex => {
            let name = if agent == Agent::Claude { "claude" } else { "codex" };
            let Some(cli) = places.programs.get(name) else {
                return Plan::Absent(format!("{name} is not on PATH"));
            };
            let (registered, remove) = if agent == Agent::Claude {
                let settings: Value = std::fs::read_to_string(&places.claude_json)
                    .ok()
                    .and_then(|text| serde_json::from_str(&text).ok())
                    .unwrap_or_default();
                let entry = settings["mcpServers"][NAME].clone();
                if install && entry["command"] == program && entry["args"] == json!(arguments) {
                    return Plan::Unchanged("already registered (user scope)".to_owned());
                }
                (!entry.is_null(), strings(&["mcp", "remove", "--scope", "user", NAME]))
            } else {
                let header = format!("[mcp_servers.{NAME}]");
                let registered = std::fs::read_to_string(&places.codex_toml)
                    .is_ok_and(|text| text.lines().any(|line| line.trim() == header));
                (registered, strings(&["mcp", "remove", NAME]))
            };
            let mut steps = Vec::new();
            if registered {
                steps.push(Step::Run { program: cli.clone(), args: remove });
            }
            if let Some(command) = command {
                let mut args = strings(if agent == Agent::Claude {
                    &["mcp", "add", "--scope", "user", NAME, "--"]
                } else {
                    &["mcp", "add", NAME, "--"]
                });
                args.extend(command.iter().cloned());
                steps.push(Step::Run { program: cli.clone(), args });
            }
            if steps.is_empty() { Plan::Unchanged("not registered".to_owned()) } else { Plan::Steps(steps) }
        }
        Agent::Opencode => {
            let dir = &places.opencode_dir;
            if !named && !dir.is_dir() && !places.programs.contains_key("opencode") {
                return Plan::Absent(format!("opencode is not on PATH, and no {}", dir.display()));
            }
            let jsonc = dir.join("opencode.jsonc");
            let path = if jsonc.is_file() { jsonc } else { dir.join("opencode.json") };
            file_plan(
                path,
                "mcp",
                command.map(|command| json!({ "type": "local", "command": command, "enabled": true })),
            )
        }
        Agent::Cursor | Agent::ClaudeDesktop => {
            let (dir, file) = match agent {
                Agent::Cursor => (&places.cursor_dir, "mcp.json"),
                _ => (&places.desktop_dir, "claude_desktop_config.json"),
            };
            if !named && !dir.is_dir() {
                return missing(dir);
            }
            file_plan(dir.join(file), "mcpServers", install.then(|| json!({ "command": program, "args": arguments })))
        }
    }
}

fn quoted(word: &str) -> String {
    let plain = !word.is_empty() && word.chars().all(|ch| ch.is_alphanumeric() || "-_./:=@,+\\".contains(ch));
    if plain { word.to_owned() } else { format!("'{}'", word.replace('\'', "'\\''")) }
}

fn shown(program: &Path, args: &[String]) -> String {
    let name = program.file_stem().unwrap_or(program.as_os_str()).to_string_lossy().into_owned();
    std::iter::once(name).chain(args.iter().map(|arg| quoted(arg))).collect::<Vec<_>>().join(" ")
}

/// The lines that differ, with two lines around them: `-` goes, `+` comes.
fn diff(before: &str, after: &str) -> Vec<String> {
    let old: Vec<&str> = before.lines().collect();
    let new: Vec<&str> = after.lines().collect();
    let head = old.iter().zip(&new).take_while(|(a, b)| a == b).count();
    let tail = old[head..].iter().rev().zip(new[head..].iter().rev()).take_while(|(a, b)| a == b).count();
    let mut out = Vec::new();
    out.extend(old[head.saturating_sub(2)..head].iter().map(|line| format!("  {line}")));
    out.extend(old[head..old.len() - tail].iter().map(|line| format!("- {line}")));
    out.extend(new[head..new.len() - tail].iter().map(|line| format!("+ {line}")));
    out.extend(new[new.len() - tail..].iter().take(2).map(|line| format!("  {line}")));
    out
}

/// The file replaced in one move (through a symlink, to what it points at), its permissions kept.
fn write(path: &Path, text: &str) -> Result<()> {
    if let Some(folder) = path.parent() {
        std::fs::create_dir_all(folder)?;
    }
    let target = std::fs::canonicalize(path).unwrap_or_else(|_| path.to_owned());
    let mut staged = target.clone().into_os_string();
    staged.push(".azaleajs-tmp");
    let staged = PathBuf::from(staged);
    std::fs::write(&staged, text)?;
    if let Ok(metadata) = std::fs::metadata(&target) {
        let _ = std::fs::set_permissions(&staged, metadata.permissions());
    }
    std::fs::rename(&staged, &target).inspect_err(|_| {
        let _ = std::fs::remove_file(&staged);
    })?;
    Ok(())
}

fn carry_out(step: &Step) -> Result<String> {
    match step {
        Step::Run { program, args } => {
            let output = Command::new(program).args(args).stdin(Stdio::null()).output()?;
            if !output.status.success() {
                let said = String::from_utf8_lossy(&output.stderr);
                let said = if said.trim().is_empty() { String::from_utf8_lossy(&output.stdout) } else { said };
                bail!("{} failed: {}", shown(program, args), said.trim());
            }
            Ok(format!("ran {}", shown(program, args)))
        }
        Step::Write { path, before, after } => {
            write(path, after)?;
            Ok(format!("{} {}", if before.is_some() { "changed" } else { "wrote" }, path.display()))
        }
    }
}

/// Every agent's plan said, and carried out unless `dry_run`. The lines to print, and whether all went well.
fn apply(
    agents: &[Agent],
    places: &Places,
    command: Option<&[String]>,
    named: bool,
    dry_run: bool,
) -> (Vec<String>, bool) {
    let mut lines = Vec::new();
    let mut ok = true;
    let mut found = 0;
    for &agent in agents {
        let title = agent.title();
        match plan(agent, places, command, named) {
            Plan::Absent(why) => lines.push(format!("{title}: not here ({why})")),
            Plan::Unchanged(how) => {
                found += 1;
                lines.push(format!("{title}: {how}"));
            }
            Plan::Refused(why) => {
                found += 1;
                ok = false;
                lines.push(format!("{title}: {why}"));
            }
            Plan::Steps(steps) => {
                found += 1;
                for step in &steps {
                    if !dry_run {
                        match carry_out(step) {
                            Ok(done) => lines.push(format!("{title}: {done}")),
                            Err(error) => {
                                ok = false;
                                lines.push(format!("{title}: {error:#}"));
                                break;
                            }
                        }
                        continue;
                    }
                    match step {
                        Step::Run { program, args } => {
                            lines.push(format!("{title}: would run {}", shown(program, args)))
                        }
                        Step::Write { path, before, after } => {
                            let verb = if before.is_some() { "change" } else { "write" };
                            lines.push(format!("{title}: would {verb} {}", path.display()));
                            lines.extend(
                                diff(before.as_deref().unwrap_or_default(), after)
                                    .into_iter()
                                    .map(|line| format!("    {line}")),
                            );
                        }
                    }
                }
            }
        }
    }
    if found == 0 {
        lines.push("no agent found; name one with --agent claude,codex,opencode,cursor,claude-desktop".to_owned());
    } else if dry_run {
        lines.push("--dry-run: nothing was changed".to_owned());
    } else if ok && command.is_some() {
        lines.push("the agents start it with their next session; it does nothing until a tool is called".to_owned());
    }
    (lines, ok)
}

fn command(agents: &[Agent], command: Option<&[String]>, dry_run: bool) -> Result<i32> {
    let places = Places::here()?;
    let chosen = if agents.is_empty() { &Agent::ALL[..] } else { agents };
    let (lines, ok) = apply(chosen, &places, command, !agents.is_empty(), dry_run);
    for line in lines {
        println!("{line}");
    }
    Ok(if ok { 0 } else { 1 })
}

pub fn install_command(args: &McpInstallArgs) -> Result<i32> {
    let exe = std::env::current_exe().context("finding this binary")?;
    let mut words = vec![exe.to_string_lossy().into_owned(), "mcp".to_owned()];
    words.extend(args.mcp_args.iter().cloned());
    command(&args.agent, Some(&words), args.dry_run)
}

pub fn uninstall_command(args: &McpUninstallArgs) -> Result<i32> {
    command(&args.agent, None, args.dry_run)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A home directory under the repository's run/ (not /tmp), empty.
    fn home(label: &str) -> PathBuf {
        let folder = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../run/test-agents")
            .join(format!("{label}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&folder);
        std::fs::create_dir_all(&folder).unwrap();
        std::fs::canonicalize(&folder).unwrap()
    }

    fn words() -> Vec<String> {
        strings(&["/opt/azaleajs", "mcp", "--server", "play.example.net"])
    }

    #[test]
    fn only_the_agents_that_are_here_are_touched() {
        let home = home("absent");
        let places = Places::under(&home);
        let (lines, ok) = apply(&Agent::ALL, &places, Some(&words()), false, false);
        assert!(ok);
        assert_eq!(lines.len(), 6, "{lines:?}");
        assert!(lines[0].starts_with("Claude Code: not here (claude is not on PATH)"), "{lines:?}");
        assert!(lines[5].starts_with("no agent found"), "{lines:?}");
        assert_eq!(std::fs::read_dir(&home).unwrap().count(), 0, "nothing is made for an agent that is not here");
        std::fs::remove_dir_all(&home).unwrap();
    }

    #[test]
    fn the_file_agents_get_their_entry_and_lose_it_again() {
        let home = home("files");
        let places = Places::under(&home);
        let opencode = places.opencode_dir.join("opencode.jsonc");
        let original = "{\n  // mine\n  \"$schema\": \"https://opencode.ai/config.json\"\n}\n";
        std::fs::create_dir_all(&places.opencode_dir).unwrap();
        std::fs::write(&opencode, original).unwrap();
        std::fs::create_dir_all(&places.cursor_dir).unwrap();
        let agents = [Agent::Opencode, Agent::Cursor, Agent::ClaudeDesktop];

        let (lines, ok) = apply(&agents, &places, Some(&words()), false, true);
        assert!(ok && lines.iter().any(|line| line.starts_with("opencode: would change ")), "{lines:?}");
        assert!(lines.iter().any(|line| line == "    +   \"mcp\": {"), "{lines:?}");
        assert_eq!(std::fs::read_to_string(&opencode).unwrap(), original, "a dry run writes nothing");
        assert!(!places.cursor_dir.join("mcp.json").exists());

        let (lines, ok) = apply(&agents, &places, Some(&words()), false, false);
        assert!(ok, "{lines:?}");
        let written = std::fs::read_to_string(&opencode).unwrap();
        assert!(written.contains("// mine"));
        assert_eq!(
            jsonc::parse(&written).unwrap()["mcp"][NAME],
            json!({ "type": "local", "command": ["/opt/azaleajs", "mcp", "--server", "play.example.net"], "enabled": true })
        );
        let cursor: Value =
            serde_json::from_str(&std::fs::read_to_string(places.cursor_dir.join("mcp.json")).unwrap()).unwrap();
        assert_eq!(
            cursor,
            json!({ "mcpServers": { "azaleajs": { "command": "/opt/azaleajs", "args": ["mcp", "--server", "play.example.net"] } } })
        );
        assert!(lines.iter().any(|line| line.starts_with("Claude Desktop: not here")), "{lines:?}");
        assert!(!places.desktop_dir.exists());

        let (lines, _) = apply(&agents, &places, Some(&words()), false, false);
        assert!(
            lines[0].starts_with("opencode: already registered") && lines[1].starts_with("Cursor: already"),
            "{lines:?}"
        );

        let (lines, ok) = apply(&agents, &places, None, false, false);
        assert!(ok, "{lines:?}");
        assert_eq!(
            std::fs::read_to_string(&opencode).unwrap(),
            "{\n  // mine\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"mcp\": {\n  }\n}\n"
        );
        let (lines, _) = apply(&agents, &places, None, false, false);
        assert_eq!(lines[0], "opencode: not registered");
        std::fs::remove_dir_all(&home).unwrap();
    }

    #[test]
    fn a_named_agent_gets_its_file_and_a_broken_file_is_left_alone() {
        let home = home("named");
        let places = Places::under(&home);
        let (lines, ok) = apply(&[Agent::ClaudeDesktop], &places, Some(&words()), true, false);
        assert!(ok && places.desktop_dir.join("claude_desktop_config.json").is_file(), "{lines:?}");
        std::fs::create_dir_all(&places.cursor_dir).unwrap();
        let broken = places.cursor_dir.join("mcp.json");
        std::fs::write(&broken, "{ \"mcpServers\": ").unwrap();
        let (lines, ok) = apply(&[Agent::Cursor], &places, Some(&words()), false, false);
        assert!(!ok && lines[0].contains("was left alone") && lines[0].contains("by hand"), "{lines:?}");
        assert_eq!(std::fs::read_to_string(&broken).unwrap(), "{ \"mcpServers\": ");
        std::fs::remove_dir_all(&home).unwrap();
    }

    #[test]
    fn the_agents_with_a_command_are_asked_through_it() {
        let home = home("commands");
        let mut places = Places::under(&home);
        places.programs.insert("claude", PathBuf::from("/bin/claude"));
        places.programs.insert("codex", PathBuf::from("/bin/codex"));
        let add = |args: &[&str]| Step::Run {
            program: PathBuf::from(format!("/bin/{}", args[0])),
            args: strings(&args[1..]),
        };
        assert_eq!(
            plan(Agent::Claude, &places, Some(&words()), false),
            Plan::Steps(vec![add(&[
                "claude",
                "mcp",
                "add",
                "--scope",
                "user",
                "azaleajs",
                "--",
                "/opt/azaleajs",
                "mcp",
                "--server",
                "play.example.net"
            ])])
        );
        assert_eq!(plan(Agent::Claude, &places, None, false), Plan::Unchanged("not registered".to_owned()));
        // Registered with other arguments: out, then in. With these: nothing.
        std::fs::write(
            &places.claude_json,
            r#"{ "mcpServers": { "azaleajs": { "command": "/opt/azaleajs", "args": ["mcp"] } } }"#,
        )
        .unwrap();
        let Plan::Steps(steps) = plan(Agent::Claude, &places, Some(&words()), false) else { panic!() };
        assert_eq!(steps.len(), 2);
        assert_eq!(steps[0], add(&["claude", "mcp", "remove", "--scope", "user", "azaleajs"]));
        std::fs::write(
            &places.claude_json,
            r#"{ "mcpServers": { "azaleajs": { "type": "stdio", "command": "/opt/azaleajs", "args": ["mcp", "--server", "play.example.net"] } } }"#,
        )
        .unwrap();
        assert!(matches!(plan(Agent::Claude, &places, Some(&words()), false), Plan::Unchanged(_)));

        std::fs::create_dir_all(places.codex_toml.parent().unwrap()).unwrap();
        std::fs::write(&places.codex_toml, "[mcp_servers.azaleajs]\ncommand = \"x\"\n").unwrap();
        assert_eq!(
            plan(Agent::Codex, &places, None, false),
            Plan::Steps(vec![add(&["codex", "mcp", "remove", "azaleajs"])])
        );
        let Plan::Steps(steps) = plan(Agent::Codex, &places, Some(&words()), false) else { panic!() };
        assert_eq!(
            steps[1],
            add(&["codex", "mcp", "add", "azaleajs", "--", "/opt/azaleajs", "mcp", "--server", "play.example.net"])
        );
        assert_eq!(shown(Path::new("/bin/claude"), &strings(&["mcp", "add", "a b"])), "claude mcp add 'a b'");
        std::fs::remove_dir_all(&home).unwrap();
    }
}
