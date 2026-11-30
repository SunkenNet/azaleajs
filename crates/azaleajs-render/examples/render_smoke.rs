//! Join one offline-mode bot and save a screenshot of what the render window
//! shows.
//!
//!     cargo run -p azaleajs-render --features render --example render_smoke -- \
//!         <host:port> <out.png> [frames]
//!
//! Builds the App the way the bot engine does (one shared azalea ECS running
//! on a background thread inside a tokio LocalSet, bots added with
//! `Client::start_client`), fetches the client assets if needed, and runs the
//! window on the main thread until `frames` frames (default 600) were drawn.

use std::{collections::BTreeMap, path::PathBuf, sync::Arc, thread, time::Duration};

use anyhow::Context;
use azalea::{
    Client, ClientInformation, StartClientOpts, TokioRuntimeHandle, account::Account, app::App,
    bot::DefaultBotPlugins, join::ConnectOpts, protocol::address::ResolvableAddr,
    swarm::DefaultSwarmPlugins,
};
use azalea_client::{DefaultPlugins, start_ecs_runner};
use parking_lot::RwLock;
use azaleajs_render::{HudInfo, RenderOptions, render_plugin, run_window};

fn main() -> anyhow::Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "info,wgpu=warn,naga=warn".into()),
        )
        .init();

    let mut args = std::env::args().skip(1);
    let usage = "usage: render_smoke <host:port> <out.png> [frames]";
    let address = args.next().context(usage)?;
    let out = PathBuf::from(args.next().context(usage)?);
    let frames: u32 = args.next().map(|f| f.parse()).transpose()?.unwrap_or(600);

    let assets_dir = azaleajs_assets::fetch(
        azaleajs_assets::MC_VERSION,
        &azaleajs_assets::default_assets_root(),
    )?;

    let hud = Arc::new(RwLock::new(BTreeMap::new()));
    hud.write().insert(
        "render_smoke".to_owned(),
        HudInfo {
            name: "render_smoke".to_owned(),
            archetype: "smoke".to_owned(),
            step: "looking around".to_owned(),
            health: 20.0,
            food: 20,
            perception: vec!["render smoke test".to_owned()],
            path: Vec::new(),
        },
    );

    let opts = RenderOptions {
        assets_dir,
        screenshot: Some(out),
        exit_after_frames: Some(frames),
        width: 1280,
        height: 720,
    };
    let (plugin, handle) = render_plugin(&opts, hud.clone());

    // the bot engine: one App, the ECS runner on a background thread
    let ecs_thread = thread::spawn(move || -> anyhow::Result<()> {
        let rt = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()?;
        let local = tokio::task::LocalSet::new();
        local.block_on(&rt, async move {
            let mut app = App::new();
            app.add_plugins((DefaultPlugins, DefaultBotPlugins, DefaultSwarmPlugins))
                .add_plugins(plugin);
            let (ecs, start_running_systems, _appexit_rx) = start_ecs_runner(app.main_mut());
            ecs.write()
                .insert_resource(TokioRuntimeHandle(tokio::runtime::Handle::current()));
            start_running_systems();

            let address = address
                .as_str()
                .resolve()
                .await
                .with_context(|| format!("resolving {address}"))?;
            let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
            let client = Client::start_client(StartClientOpts {
                ecs_lock: ecs.clone(),
                account: Account::offline("render_smoke"),
                connect_opts: ConnectOpts {
                    address,
                    server_proxy: None,
                    sessionserver_proxy: None,
                },
                event_sender: Some(tx),
            })
            .await;

            // keep the bot alive and publish its HUD (a small path in front)
            let mut ticks = 0u64;
            let mut interval = tokio::time::interval(Duration::from_millis(50));
            loop {
                tokio::select! {
                    event = rx.recv() => match event {
                        Some(azalea::Event::Init) => {
                            client.set_client_information(ClientInformation {
                                view_distance: 8,
                                ..Default::default()
                            })?;
                        }
                        Some(azalea::Event::Disconnect(reason)) => {
                            anyhow::bail!("disconnected: {reason:?}");
                        }
                        Some(_) => {}
                        None => return Ok(()),
                    },
                    _ = interval.tick() => {
                        ticks += 1;
                        // copy out of each guard right away: holding two ECS
                        // read locks at once can deadlock with a waiting writer
                        let pos = client.component::<azalea::entity::Position>().map(|p| **p).ok();
                        let look = client.component::<azalea::entity::LookDirection>().map(|l| *l).ok();
                        if let (Some(pos), Some(look)) = (pos, look) {
                            let mut hud = hud.write();
                            if let Some(info) = hud.get_mut("render_smoke") {
                                info.step = format!("idling for {ticks} ticks");
                                // a short path from the bot back toward the camera
                                let yaw = look.y_rot().to_radians() as f64;
                                let (fx, fz) = (-yaw.sin(), yaw.cos());
                                let (rx, rz) = (-fz, fx);
                                let p = |back: f64, right: f64| {
                                    [pos.x - fx * back + rx * right, pos.y, pos.z - fz * back + rz * right]
                                };
                                info.path = vec![p(0.0, 0.0), p(1.0, 0.0), p(2.0, 1.0), p(3.0, 1.0)];
                            }
                        }
                    }
                }
            }
        })
    });

    let result = run_window(handle);
    if ecs_thread.is_finished() {
        match ecs_thread.join() {
            Ok(Err(e)) => tracing::error!("bot thread: {e:#}"),
            Err(_) => tracing::error!("bot thread panicked"),
            Ok(Ok(())) => {}
        }
    }
    result?;
    // the bot thread runs forever; leave without waiting for it
    std::process::exit(0);
}
