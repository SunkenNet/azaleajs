//! What a bot could not read (patches/azalea/0004-packet-read-errors.diff): a packet that does not decode is passed
//! over and counted as `decode_skipped`; a stream that can no longer be read (here a compressed frame under the
//! threshold) is a `bad_stream`, ends the connection, and the first few are kept for the run's
//! `<bot>: bad stream in <state>` line.

use std::io::{Read, Write};
use std::net::TcpListener;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};

use azalea::auth::game_profile::GameProfile;
use azalea::protocol::packets::login::{ClientboundLoginCompression, ClientboundLoginFinished, ClientboundLoginPacket};
use azalea_client::connection::RawConnection;
use azaleajs_engine::{Admission, Auth, BotMsg, BotSpec, Engine};

fn spec(username: &str, address: String, simulated: bool) -> BotSpec {
    BotSpec {
        username: username.to_owned(),
        address,
        handshake_host: None,
        admission: Admission::None,
        auth: Auth::Offline,
        view_distance: 4,
        simulated,
    }
}

fn wait_until(timeout: Duration, condition: impl Fn() -> bool) -> bool {
    let until = Instant::now() + timeout;
    while Instant::now() < until {
        if condition() {
            return true;
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    false
}

#[test]
fn a_packet_that_does_not_decode_is_skipped() {
    let engine = Engine::start_simulated().expect("engine");
    let (sink, _messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    engine.spawn(id, spec("sim_skip", String::new(), true), sink);
    let bot = engine.simulated_bot(id, Duration::from_secs(10)).expect("the simulated bot's entity");
    {
        let mut ecs = bot.client.ecs.write();
        let mut connection = ecs.get_mut::<RawConnection>(bot.entity).expect("connection");
        // Packet id 0x7f is no configuration packet.
        connection.injected_clientbound_packets.push(vec![0x7f, 1, 2, 3].into_boxed_slice());
    }
    assert!(wait_until(Duration::from_secs(5), || engine.stats.decode_skipped.load(Ordering::Relaxed) == 1));
    assert_eq!(engine.stats.bad_stream.load(Ordering::Relaxed), 0);
}

/// A frame: its length as a VarInt, then the bytes.
fn frame(body: &[u8]) -> Vec<u8> {
    let mut out = Vec::new();
    let mut length = body.len() as u32;
    loop {
        let byte = (length & 0x7f) as u8;
        length >>= 7;
        if length == 0 {
            out.push(byte);
            break;
        }
        out.push(byte | 0x80);
    }
    out.extend_from_slice(body);
    out
}

#[test]
fn a_stream_that_cannot_be_read_is_a_bad_stream() {
    // A server that lets the bot in (offline mode, compression from 256 bytes, then login_finished), waits until it is
    // in configuration, then sends a compressed frame that claims 5 bytes, under the threshold: no valid stream.
    let listener = TcpListener::bind("127.0.0.1:0").expect("listen");
    let address = listener.local_addr().expect("address").to_string();
    let server = std::thread::spawn(move || {
        let (mut socket, _) = listener.accept().expect("accept");
        socket.set_read_timeout(Some(Duration::from_secs(10))).ok();
        let mut buffer = [0u8; 4096];
        // Handshake and hello.
        let _ = socket.read(&mut buffer);
        let uuid = azalea_crypto::offline::generate_uuid("sim_badstream");
        let finished = ClientboundLoginPacket::LoginFinished(ClientboundLoginFinished {
            game_profile: GameProfile::new(uuid, "sim_badstream".to_owned()),
            session_id: uuid,
        });
        let compression =
            ClientboundLoginPacket::LoginCompression(ClientboundLoginCompression { compression_threshold: 256 });
        let raw = azalea::protocol::write::serialize_packet(&compression).expect("encode");
        socket.write_all(&frame(&raw)).expect("login_compression");
        // Under the threshold: a data length of 0, then the packet as is.
        let raw = azalea::protocol::write::serialize_packet(&finished).expect("encode");
        let mut body = vec![0u8];
        body.extend_from_slice(&raw);
        socket.write_all(&frame(&body)).expect("login_finished");
        // login_acknowledged, then the configuration packets the client sends first.
        std::thread::sleep(Duration::from_millis(500));
        let _ = socket.read(&mut buffer);
        socket.write_all(&frame(&[5, 1, 2, 3, 4, 5])).expect("garbage");
        std::thread::sleep(Duration::from_secs(3));
    });

    let engine = Engine::start(None).expect("engine");
    let (sink, messages) = crossbeam_channel::unbounded::<BotMsg>();
    let id = engine.next_bot_id();
    engine.spawn(id, spec("sim_badstream", address, false), sink);
    assert!(
        wait_until(Duration::from_secs(10), || engine.stats.bad_stream.load(Ordering::Relaxed) == 1),
        "no bad stream counted"
    );
    assert_eq!(engine.stats.bad_streams.lock().clone(), vec![("sim_badstream".to_owned(), "config")]);
    // The connection ends.
    let until = Instant::now() + Duration::from_secs(10);
    let mut ended = false;
    while Instant::now() < until && !ended {
        if let Ok(BotMsg::Ended { .. }) = messages.recv_timeout(Duration::from_millis(200)) {
            ended = true;
        }
    }
    assert!(ended, "the bot did not end after a bad stream");
    let _ = server.join();
}
