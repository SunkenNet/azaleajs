//! A server with a code of conduct (server.properties `enable-code-of-conduct`) sends it in the configuration phase
//! and holds the player there until it accepts; a bot answers at once
//! (patches/azalea/0003-accept-code-of-conduct.diff).

use std::time::Duration;

use azalea_protocol::packets::config::{ClientboundCodeOfConduct, ServerboundConfigPacket};
use azaleajs_engine::{Admission, Auth, BotMsg, BotSpec, Engine};

#[test]
fn a_bot_accepts_the_code_of_conduct() {
    let engine = Engine::start_simulated().expect("engine");
    let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    let spec = BotSpec {
        username: "sim_conduct".to_owned(),
        address: "127.0.0.1:25565".to_owned(),
        handshake_host: None,
        admission: Admission::None,
        auth: Auth::Offline,
        view_distance: 4,
        simulated: true,
    };
    engine.spawn(id, spec, sink);
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    assert!(
        bot.wait_sent_config(Duration::from_millis(500), |packet| matches!(
            packet,
            ServerboundConfigPacket::AcceptCodeOfConduct(_)
        ))
        .is_none(),
        "nothing to accept yet"
    );
    bot.receive(ClientboundCodeOfConduct { code_of_conduct: "Be nice.".to_owned() }).expect("inject");
    let accepted = bot.wait_sent_config(Duration::from_secs(5), |packet| {
        matches!(packet, ServerboundConfigPacket::AcceptCodeOfConduct(_))
    });
    assert!(accepted.is_some(), "the bot did not accept the code of conduct");
    drop(messages);
}
