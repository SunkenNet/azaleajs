//! `azaleajs`: Minecraft bots on azalea, scripted in JavaScript.

mod agents;
mod common;
mod drive;
mod highlight;
mod jsonc;
mod mcp;
mod options;
mod prometheus;
mod shell;
mod signals;
mod update;
mod watch;

use std::io::IsTerminal as _;
use std::path::PathBuf;
use std::process::ExitCode;

use anyhow::Result;
use clap::{CommandFactory as _, Parser as _};

use crate::options::{Cli, Command, McpAction};

/// `-p "<line>"`: the line's words as a command line of their own.
fn print_line(line: &str) -> Option<Command> {
    let mut words: Vec<String> = highlight::words(line).into_iter().map(|word| word.text).collect();
    if words.first().is_some_and(|first| first == "azaleajs") {
        words.remove(0);
    }
    let cli = Cli::parse_from(std::iter::once("azaleajs".to_owned()).chain(words));
    cli.command.filter(|_| cli.print.is_none())
}

fn main() -> ExitCode {
    let cli = Cli::parse();
    let command = match (&cli.print, cli.command) {
        (Some(line), _) => match print_line(line) {
            Some(command) => Some(command),
            None => {
                eprintln!("azaleajs: -p takes a command line, as in -p \"run smoke --duration 30s\"");
                return ExitCode::from(2);
            }
        },
        (None, command) => command,
    };
    // No command: the shell, which needs a terminal both ways.
    if command.is_none() && !(std::io::stdin().is_terminal() && std::io::stdout().is_terminal()) {
        eprintln!("{}", Cli::command().render_help());
        return ExitCode::from(2);
    }
    let filter = tracing_subscriber::EnvFilter::try_from_env("AZALEAJS_LOG")
        .unwrap_or_else(|_| tracing_subscriber::EnvFilter::new("warn,azalea=error,azalea_client=error"));
    tracing_subscriber::fmt().with_env_filter(filter).with_writer(std::io::stderr).init();
    common::raise_file_limit();
    // The commands that speak a protocol on stdio get no notice.
    let interactive = match &command {
        Some(Command::Mcp(args)) => args.action.is_some(),
        Some(Command::McpBridge(_) | Command::Drive(_) | Command::Update(_)) => false,
        _ => true,
    };
    let notice = update::Notice::start(interactive);
    let Some(command) = command else {
        let result = shell::run();
        if let Some(notice) = notice {
            notice.finish();
        }
        return finish(result);
    };
    let result: Result<i32> = match command {
        Command::Run(args) => common::run_command(*args),
        Command::List(args) => common::list_command(args),
        Command::Mcp(args) => match args.action {
            Some(McpAction::Install(install)) => agents::install_command(&install),
            Some(McpAction::Uninstall(uninstall)) => agents::uninstall_command(&uninstall),
            None => mcp::mcp_command(args),
        },
        Command::McpBridge(args) => mcp::bridge_command(&args),
        Command::Drive(args) => drive::drive_command(args),
        Command::Types { output } => types_command(output),
        Command::Assets { action } => assets_command(action),
        Command::Update(args) => update::update_command(args.check, args.version.as_deref(), args.force),
    };
    if let Some(notice) = notice {
        notice.finish();
    }
    finish(result)
}

fn finish(result: Result<i32>) -> ExitCode {
    match result {
        Ok(code) => ExitCode::from(code.clamp(0, 255) as u8),
        Err(error) => {
            eprintln!("azaleajs: {error:#}");
            ExitCode::from(common::exit_code_of(&error))
        }
    }
}

fn assets_command(action: options::AssetsAction) -> Result<i32> {
    match action {
        options::AssetsAction::Fetch { version, dest } => {
            let dest = dest.unwrap_or_else(azaleajs_assets::default_assets_root);
            let version = version.unwrap_or_else(|| azaleajs_assets::MC_VERSION.to_owned());
            let path = azaleajs_assets::fetch(&version, &dest)?;
            println!("{}", path.display());
            Ok(0)
        }
    }
}

fn types_command(output: Option<PathBuf>) -> Result<i32> {
    let (_, text) = azaleajs_js::modules::bundled_source("types/azaleajs.d.ts")
        .ok_or_else(|| anyhow::anyhow!("the bundled types are missing"))?;
    match output {
        Some(path) => {
            std::fs::write(&path, text)?;
            eprintln!("wrote {}", path.display());
        }
        None => print!("{text}"),
    }
    Ok(0)
}
