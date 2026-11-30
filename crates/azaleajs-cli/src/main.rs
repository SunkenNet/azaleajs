//! `azaleajs`: Minecraft bots on azalea, scripted in JavaScript.

mod common;
mod drive;
mod mcp;
mod options;
mod prometheus;
mod signals;
mod update;
mod watch;

use std::path::PathBuf;
use std::process::ExitCode;

use anyhow::Result;
use clap::Parser as _;

use crate::options::{Cli, Command};

fn main() -> ExitCode {
    let cli = Cli::parse();
    let filter = tracing_subscriber::EnvFilter::try_from_env("AZALEAJS_LOG")
        .unwrap_or_else(|_| tracing_subscriber::EnvFilter::new("warn,azalea=error,azalea_client=error"));
    tracing_subscriber::fmt().with_env_filter(filter).with_writer(std::io::stderr).init();
    common::raise_file_limit();
    // The commands that speak a protocol on stdio get no notice.
    let interactive =
        !matches!(cli.command, Command::Mcp(_) | Command::McpBridge(_) | Command::Drive(_) | Command::Update(_));
    let notice = update::Notice::start(interactive);
    let result: Result<i32> = match cli.command {
        Command::Run(args) => common::run_command(*args),
        Command::List(args) => common::list_command(args),
        Command::Mcp(args) => mcp::mcp_command(args),
        Command::McpBridge(args) => mcp::bridge_command(&args),
        Command::Drive(args) => drive::drive_command(args),
        Command::Types { output } => types_command(output),
        Command::Assets { action } => assets_command(action),
        Command::Update(args) => update::update_command(args.check, args.version.as_deref(), args.force),
    };
    if let Some(notice) = notice {
        notice.finish();
    }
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
