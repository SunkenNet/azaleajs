//! What the bots send in their handshake (ServerboundIntention): the server's host as typed, `--handshake-host`
//! instead when given. A listener reads the client's first packet and records it; the join fails afterwards, which is fine.

use std::io::Read;
use std::net::TcpListener;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::time::Duration;


/// What a client's handshake said.
#[derive(Debug, PartialEq)]
struct Intention {
    protocol: i32,
    host: String,
    port: u16,
    intention: i32,
}

fn var_int(stream: &mut impl Read) -> std::io::Result<i32> {
    let mut value = 0i32;
    for index in 0..5 {
        let mut byte = [0u8];
        stream.read_exact(&mut byte)?;
        value |= i32::from(byte[0] & 0x7f) << (7 * index);
        if byte[0] & 0x80 == 0 {
            return Ok(value);
        }
    }
    Err(std::io::Error::other("VarInt too long"))
}

/// The first packet of the first connection: [length][id 0x00][protocol][host][port u16][intention].
fn read_intention(listener: TcpListener) -> std::io::Result<Intention> {
    let (mut stream, _) = listener.accept()?;
    stream.set_read_timeout(Some(Duration::from_secs(20)))?;
    let length = var_int(&mut stream)? as usize;
    let mut packet = vec![0u8; length];
    stream.read_exact(&mut packet)?;
    let mut body = &packet[..];
    let id = var_int(&mut body)?;
    assert_eq!(id, 0, "the handshake is packet 0");
    let protocol = var_int(&mut body)?;
    let host_length = var_int(&mut body)? as usize;
    let host = String::from_utf8(body[..host_length].to_vec()).map_err(std::io::Error::other)?;
    body = &body[host_length..];
    let port = u16::from_be_bytes([body[0], body[1]]);
    body = &body[2..];
    let intention = var_int(&mut body)?;
    Ok(Intention { protocol, host, port, intention })
}

fn scratch(name: &str) -> PathBuf {
    let dir = PathBuf::from(env!("CARGO_TARGET_TMPDIR")).join("handshake-host").join(name);
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    dir
}

/// Starts a listener, runs `azaleajs run idle:1` with `args` against it, and returns what its handshake said.
fn handshake_of(dir: &PathBuf, args: &[&str]) -> Intention {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let port = listener.local_addr().unwrap().port();
    let (sender, receiver) = mpsc::channel();
    std::thread::spawn(move || {
        let _ = sender.send(read_intention(listener));
    });
    let mut child = Command::new(env!("CARGO_BIN_EXE_azaleajs"))
        .current_dir(dir)
        .args(["run", "idle:1", "--server", &format!("127.0.0.1:{port}"), "--duration", "2s", "--report", "/dev/null"])
        .args(args)
        .env_remove("AZALEAJS_SERVER")
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .expect("the binary runs");
    let intention = receiver.recv_timeout(Duration::from_secs(30));
    let _ = child.kill();
    let _ = child.wait();
    let intention = intention.expect("the bot connected").expect("a handshake was read");
    assert_eq!(intention.port, port, "{intention:?}");
    assert_eq!(intention.intention, 2, "a login: {intention:?}");
    assert!(intention.protocol > 0, "{intention:?}");
    intention
}

#[test]
fn the_handshake_host_is_the_server_or_the_flag() {
    let dir = scratch("host");
    assert_eq!(handshake_of(&dir, &[]).host, "127.0.0.1");
    assert_eq!(handshake_of(&dir, &["--handshake-host", "play.example.net"]).host, "play.example.net");
}
