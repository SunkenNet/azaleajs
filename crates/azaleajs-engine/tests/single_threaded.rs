//! `run --ecs single`: engines that run their schedules on their own thread (and a one-thread compute pool) still play.
//! Its own test binary: the setting is the process's.

use std::time::{Duration, Instant};

use azaleajs_engine::{Auth, BotMsg, BotSpec, Engine};

#[test]
fn bots_on_several_single_threaded_engines_tick() {
    azaleajs_engine::set_single_threaded_schedules(true);
    let engines = [Engine::start_simulated().expect("engine"), Engine::start_simulated().expect("engine")];
    let mut inboxes = Vec::new();
    for (n, engine) in engines.iter().enumerate() {
        let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
        let id = engine.next_bot_id();
        let spec = BotSpec {
            username: format!("sim_single_{n}"),
            address: "127.0.0.1:25565".to_owned(),
            auth: Auth::Offline,
            view_distance: 4,
            simulated: true,
            handshake_host: None,
        };
        engine.spawn(id, spec, sink);
        let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
        bot.join_world(0, 0).expect("joins the simulated world");
        inboxes.push((bot, messages));
    }
    // Game ticks reach each bot: GameTick runs, single-threaded, on every engine.
    for (n, (_bot, messages)) in inboxes.iter().enumerate() {
        let until = Instant::now() + Duration::from_secs(10);
        let mut ticks: u32 = 0;
        while ticks < 20 && Instant::now() < until {
            if let Ok(BotMsg::Tick { ticks: count, .. }) = messages.recv_timeout(Duration::from_millis(100)) {
                ticks += count.swap(0, std::sync::atomic::Ordering::Relaxed).max(1);
            }
        }
        assert!(ticks >= 20, "engine {n}: {ticks} ticks in 10 s");
    }
}
