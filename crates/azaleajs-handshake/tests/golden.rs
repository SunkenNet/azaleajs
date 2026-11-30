//! Checks the shared golden vectors (golden/README.md), which the Java library checks too.

use std::time::Duration;

use azaleajs_handshake::{Parsed, Token, handshake_host_at, parse_host, parse_secret, verify};
use serde_json::Value;

fn golden() -> Value {
    let path = concat!(env!("CARGO_MANIFEST_DIR"), "/golden/handshake.json");
    let text = std::fs::read_to_string(path).expect("golden file exists");
    serde_json::from_str(&text).expect("golden file is JSON")
}

fn str(value: &Value) -> &str {
    value.as_str().expect("a string")
}

fn bot(host: &str) -> (&str, Token) {
    match parse_host(host) {
        Parsed::Bot { real_host, token } => (real_host, token),
        other => panic!("{host:?} is not a bot host: {other:?}"),
    }
}

#[test]
fn signed_vectors_encode_parse_and_verify() {
    let golden = golden();
    let real_host = str(&golden["realHost"]);
    let max_age = Duration::from_millis(golden["maxAgeMillis"].as_u64().unwrap());
    let signed = golden["signed"].as_array().unwrap();
    assert_eq!(signed.len(), 18);
    for vector in signed {
        let secret = parse_secret(str(&vector["secret"])).unwrap();
        let username = str(&vector["username"]);
        let millis = vector["millis"].as_i64().unwrap();
        let host = str(&vector["host"]);

        assert_eq!(handshake_host_at(real_host, &secret, username, millis), host, "{vector}");
        let (parsed_host, token) = bot(host);
        assert_eq!(parsed_host, real_host);
        assert_eq!(token, Token::sign(&secret, username, millis));
        assert_eq!(verify(&secret, &token, millis, max_age), Ok(username));

        let mut flipped = token.clone();
        *flipped.signature.last_mut().unwrap() ^= 0x40;
        let renamed = Token { username: format!("{username}x"), ..token.clone() };
        let shifted = Token { timestamp_millis: millis + 1, ..token.clone() };
        for tampered in [flipped, renamed, shifted] {
            assert_eq!(verify(&secret, &tampered, millis, max_age), Err("bad signature".to_owned()), "{vector}");
        }
    }
}

#[test]
fn plain_hosts_parse_as_plain() {
    for host in golden()["plain"].as_array().unwrap() {
        assert_eq!(parse_host(str(host)), Parsed::Plain);
    }
}

#[test]
fn malformed_hosts_parse_as_malformed() {
    for vector in golden()["malformed"].as_array().unwrap() {
        assert_eq!(parse_host(str(&vector["host"])), Parsed::Malformed(str(&vector["reason"]).to_owned()), "{vector}");
    }
}

#[test]
fn rejected_tokens_are_rejected_for_their_reason() {
    let golden = golden();
    let max_age = Duration::from_millis(golden["maxAgeMillis"].as_u64().unwrap());
    for vector in golden["rejected"].as_array().unwrap() {
        let secret = parse_secret(str(&vector["secret"])).unwrap();
        let (_, token) = bot(str(&vector["host"]));
        let now = vector["nowMillis"].as_i64().unwrap();
        assert_eq!(verify(&secret, &token, now, max_age), Err(str(&vector["reason"]).to_owned()), "{vector}");
    }
}
