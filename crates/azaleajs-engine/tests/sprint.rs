//! Sprint's lockstep against a fake server (azaleajs_engine::sprint): simulated bots in a real engine, the test
//! playing the server's half (the `ticksync:tick` markers) and counting the `ServerboundClientTickEnd`s the bots answer
//! with.

use std::time::{Duration, Instant};

use azalea::protocol::packets::game::{ClientboundCustomPayload, ServerboundGamePacket};
use azaleajs_engine::sim::SimulatedBot;
use azaleajs_engine::sprint::{FLAG_END, HELLO_CHANNEL, TICK_CHANNEL};
use azaleajs_engine::{Auth, BotMsg, BotSpec, Engine};

fn bot(engine: &Engine, name: &str) -> (SimulatedBot, crossbeam_channel::Receiver<BotMsg>) {
    let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    let spec = BotSpec {
        username: name.to_owned(),
        address: "127.0.0.1:25565".to_owned(),
        auth: Auth::Offline,
        view_distance: 4,
        simulated: true,
        handshake_host: None,
    };
    engine.spawn(id, spec, sink);
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    bot.join_world(0, 0).expect("join");
    (bot, messages)
}

fn marker(bot: &SimulatedBot, tick: i64, flags: u8) {
    let mut data = tick.to_be_bytes().to_vec();
    data.push(flags);
    bot.receive(ClientboundCustomPayload {
        identifier: azalea::Identifier::new(TICK_CHANNEL),
        data: azalea::buf::UnsizedByteArray(data),
    })
    .expect("inject the marker");
}

fn is_hello(packet: &ServerboundGamePacket) -> bool {
    matches!(packet, ServerboundGamePacket::CustomPayload(payload) if payload.identifier.to_string() == HELLO_CHANNEL)
}

fn tick_ends(bot: &SimulatedBot) -> usize {
    bot.take_sent().iter().filter(|packet| matches!(packet, ServerboundGamePacket::ClientTickEnd(_))).count()
}

fn wait_for(what: &str, timeout: Duration, mut done: impl FnMut() -> bool) {
    let until = Instant::now() + timeout;
    while !done() {
        assert!(Instant::now() < until, "{what}: not within {timeout:?}");
        std::thread::sleep(Duration::from_millis(5));
    }
}

// Two bots on one engine: each says hello; once in lockstep the engine ticks only when both have a marker, one tick
// per marker (three markers: three ticks back to back), and a marker that ends lockstep puts it back on the clock.
#[test]
fn an_engine_ticks_once_every_bot_has_a_marker() {
    let engine = Engine::start_simulated().expect("engine");
    engine.sprint.set_on(true);
    let (a, _a_messages) = bot(&engine, "sim_lock_a");
    let (b, _b_messages) = bot(&engine, "sim_lock_b");
    assert!(a.wait_sent(Duration::from_secs(3), is_hello).is_some(), "a said no hello");
    assert!(b.wait_sent(Duration::from_secs(3), is_hello).is_some(), "b said no hello");

    // Not in lockstep yet: on azalea's clock, about 20 ticks a second.
    tick_ends(&a);
    std::thread::sleep(Duration::from_millis(300));
    assert!(tick_ends(&a) >= 3, "the clock ticks while nobody is in lockstep");

    marker(&a, 1, 0);
    marker(&b, 1, 0);
    wait_for("both in lockstep", Duration::from_secs(3), || engine.sprint.lockstepped() == 2);
    std::thread::sleep(Duration::from_millis(100));
    tick_ends(&a);
    tick_ends(&b);
    let ticks = engine.sprint.ticks();
    std::thread::sleep(Duration::from_millis(300));
    assert_eq!((tick_ends(&a), engine.sprint.ticks()), (0, ticks), "no marker, no tick");

    marker(&a, 2, 0);
    std::thread::sleep(Duration::from_millis(300));
    assert_eq!(tick_ends(&a), 0, "b has no marker yet");
    marker(&b, 2, 0);
    wait_for("the tick for marker 2", Duration::from_secs(2), || engine.sprint.ticks() == ticks + 1);
    std::thread::sleep(Duration::from_millis(100));
    assert_eq!((tick_ends(&a), tick_ends(&b)), (1, 1), "one answer each");

    for tick in 3..=5 {
        marker(&a, tick, 0);
        marker(&b, tick, 0);
    }
    wait_for("three ticks", Duration::from_secs(2), || engine.sprint.ticks() == ticks + 4);
    std::thread::sleep(Duration::from_millis(200));
    assert_eq!((tick_ends(&a), tick_ends(&b), engine.sprint.ticks()), (3, 3, ticks + 4), "one tick per marker");

    marker(&a, 6, FLAG_END);
    marker(&b, 6, FLAG_END);
    wait_for("lockstep over", Duration::from_secs(2), || engine.sprint.lockstepped() == 0);
    assert_eq!(engine.sprint.ended_by_server(), 2);
    tick_ends(&a);
    std::thread::sleep(Duration::from_millis(300));
    assert!(tick_ends(&a) >= 3, "back on the clock");
    let report = engine.sprint.report();
    assert_eq!(report["markerTimeouts"], 0);
    assert!(report["lockstepTicks"].as_u64().unwrap() >= 4, "{report}");
}

// A server that never answers: the bot says hello every second, and after five the engine says the run cannot sprint.
#[test]
fn a_server_that_does_not_lockstep_is_refused() {
    let engine = Engine::start_simulated().expect("engine");
    engine.sprint.set_on(true);
    let (a, _messages) = bot(&engine, "sim_unanswered");
    let mut hellos = 0;
    let until = Instant::now() + Duration::from_secs(8);
    while engine.sprint.refused().is_none() && Instant::now() < until {
        hellos += a.take_sent().iter().filter(|packet| is_hello(packet)).count();
        std::thread::sleep(Duration::from_millis(20));
    }
    let refused = engine.sprint.refused().expect("refused within 8 s");
    assert!(refused.contains("sim_unanswered") && refused.contains("does not lockstep"), "{refused}");
    assert!(hellos >= 4, "a hello every second: {hellos}");
    // Never in lockstep: it kept the clock meanwhile.
    assert!(tick_ends(&a) > 0 || engine.sprint.ticks() > 50);
}

// With sprint off nothing of it runs: no hello, the clock.
#[test]
fn sprint_off_sends_no_hello() {
    let engine = Engine::start_simulated().expect("engine");
    let (a, _messages) = bot(&engine, "sim_no_sprint");
    std::thread::sleep(Duration::from_millis(400));
    let sent = a.take_sent();
    assert!(!sent.iter().any(is_hello), "no hello with sprint off");
    assert!(sent.iter().filter(|packet| matches!(packet, ServerboundGamePacket::ClientTickEnd(_))).count() >= 4);
    assert_eq!(engine.sprint.ticks(), 0, "ticks are counted only while sprinting");
}
