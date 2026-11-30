//! The bot handshake: a signed token a bot appends to the server address of its handshake packet, so a proxy that
//! holds the same secret admits it in offline mode on an online-mode network. This crate signs (for the bot client)
//! and verifies (for tests and Rust servers); `handshake/` holds the Java library and the Velocity plugin.
//!
//! Wire format (v1): `<host>\u{1}<base64url-no-pad(payload)>` with
//! `payload = "v1|<username>|<epoch millis>|<hex HMAC-SHA256(secret, "v1|<username>|<epoch millis>")>"`.
//! The timestamp is decimal ASCII digits. Secrets are bytes, written as hex or standard base64.
//!
//! Every function that depends on the clock has an `_at` form that takes the time, so tests can compare with
//! golden vectors.

use std::time::{Duration, SystemTime, UNIX_EPOCH};

use base64::Engine;
use base64::alphabet;
use base64::engine::DecodePaddingMode;
use base64::engine::general_purpose::{GeneralPurpose, GeneralPurposeConfig, URL_SAFE_NO_PAD};
use hmac::{Hmac, Mac};
use sha2::Sha256;

type HmacSha256 = Hmac<Sha256>;

/// The token version this crate signs and verifies.
pub const VERSION: &str = "v1";

/// The character between the real host and the token.
pub const DELIMITER: char = '\u{1}';

/// How old (or how far in the future) a token may be when the verifier sees it, unless configured otherwise.
pub const DEFAULT_MAX_AGE: Duration = Duration::from_secs(30);

/// Decoders that take input with or without padding and ignore unused trailing bits, like `java.util.Base64`.
const LENIENT: GeneralPurposeConfig = GeneralPurposeConfig::new()
    .with_decode_padding_mode(DecodePaddingMode::Indifferent)
    .with_decode_allow_trailing_bits(true);
const STANDARD_LENIENT: GeneralPurpose = GeneralPurpose::new(&alphabet::STANDARD, LENIENT);
const URL_SAFE_LENIENT: GeneralPurpose = GeneralPurpose::new(&alphabet::URL_SAFE, LENIENT);

fn mac(secret: &[u8], version: &str, username: &str, timestamp_millis: i64) -> HmacSha256 {
    let mut mac = HmacSha256::new_from_slice(secret).expect("HMAC takes a key of any length");
    mac.update(format!("{version}|{username}|{timestamp_millis}").as_bytes());
    mac
}

fn now_millis() -> i64 {
    let elapsed = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default();
    elapsed.as_millis() as i64
}

/// Parses a handshake secret: hex first, then standard base64. Surrounding whitespace is ignored; an empty secret is
/// an error.
pub fn parse_secret(raw: &str) -> Result<Vec<u8>, String> {
    let stripped = raw.trim();
    let key = match hex::decode(stripped) {
        Ok(key) if !key.is_empty() => key,
        _ => STANDARD_LENIENT
            .decode(stripped)
            .map_err(|error| format!("handshake secret is neither hex nor base64: {error}"))?,
    };
    if key.is_empty() {
        return Err("handshake secret is empty".to_owned());
    }
    Ok(key)
}

/// A decoded handshake token.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Token {
    pub version: String,
    pub username: String,
    pub timestamp_millis: i64,
    pub signature: Vec<u8>,
}

impl Token {
    /// Signs a v1 token for `username` at `timestamp_millis`.
    pub fn sign(secret: &[u8], username: &str, timestamp_millis: i64) -> Token {
        let signature = mac(secret, VERSION, username, timestamp_millis).finalize().into_bytes().to_vec();
        Token { version: VERSION.to_owned(), username: username.to_owned(), timestamp_millis, signature }
    }

    /// The token as it goes on the wire after the delimiter.
    pub fn encode(&self) -> String {
        let payload =
            format!("{}|{}|{}|{}", self.version, self.username, self.timestamp_millis, hex::encode(&self.signature));
        URL_SAFE_NO_PAD.encode(payload.as_bytes())
    }
}

/// The v1 handshake host: `<host>\u{1}<token>`, signed now.
pub fn handshake_host(real_host: &str, secret: &[u8], username: &str) -> String {
    handshake_host_at(real_host, secret, username, now_millis())
}

/// [`handshake_host`] with the time given in epoch milliseconds.
pub fn handshake_host_at(real_host: &str, secret: &[u8], username: &str, timestamp_millis: i64) -> String {
    format!("{real_host}{DELIMITER}{}", Token::sign(secret, username, timestamp_millis).encode())
}

/// What a server address from a handshake packet holds.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Parsed<'a> {
    /// A host with a token after it. The token is not verified yet.
    Bot { real_host: &'a str, token: Token },
    /// A host without a token.
    Plain,
    /// A host with something after the delimiter that is not a token.
    Malformed(String),
}

/// Splits a server address into the real host and the token, if there is one.
pub fn parse_host(virtual_host: &str) -> Parsed<'_> {
    let Some((real_host, encoded)) = virtual_host.split_once(DELIMITER) else {
        return Parsed::Plain;
    };
    let Ok(bytes) = URL_SAFE_LENIENT.decode(encoded) else {
        return Parsed::Malformed("payload is not valid base64url".to_owned());
    };
    let payload = String::from_utf8_lossy(&bytes);
    let fields: Vec<&str> = payload.split('|').collect();
    let [version, username, timestamp, signature] = fields[..] else {
        return Parsed::Malformed(format!("expected 4 fields, got {}", fields.len()));
    };
    let timestamp_millis = match timestamp.parse::<i64>() {
        Ok(millis) if !timestamp.is_empty() && timestamp.bytes().all(|byte| byte.is_ascii_digit()) => millis,
        _ => return Parsed::Malformed(format!("timestamp is not a number: {timestamp}")),
    };
    let Ok(signature) = hex::decode(signature) else {
        return Parsed::Malformed("signature is not valid hex".to_owned());
    };
    if signature.is_empty() {
        return Parsed::Malformed("signature is empty".to_owned());
    }
    let token = Token { version: version.to_owned(), username: username.to_owned(), timestamp_millis, signature };
    Parsed::Bot { real_host, token }
}

/// Checks a token's version, signature and age. Returns the username it was signed for, or why it is rejected.
/// A token is accepted up to `max_age` old and up to `max_age` in the future (clock skew).
pub fn verify<'a>(secret: &[u8], token: &'a Token, now_millis: i64, max_age: Duration) -> Result<&'a str, String> {
    if token.version != VERSION {
        return Err(format!("unsupported handshake version: {}", token.version));
    }
    if mac(secret, &token.version, &token.username, token.timestamp_millis).verify_slice(&token.signature).is_err() {
        return Err("bad signature".to_owned());
    }
    let age = now_millis.saturating_sub(token.timestamp_millis);
    let max = i64::try_from(max_age.as_millis()).unwrap_or(i64::MAX);
    if age > max {
        return Err(format!("token expired by {}ms", age - max));
    }
    if age < -max {
        return Err(format!("token timestamp is in the future by {}ms", -age));
    }
    Ok(&token.username)
}

/// How a bot gets past a server that does not let it in offline.
#[derive(Clone, Debug, Default)]
pub enum Admission {
    /// Plain offline mode.
    #[default]
    None,
    /// The signed v1 handshake.
    Handshake { secret: Vec<u8> },
}

impl Admission {
    /// The hostname to put in the handshake for this bot.
    pub fn handshake_host(&self, host: &str, username: &str) -> String {
        self.handshake_host_at(host, username, now_millis())
    }

    /// [`Admission::handshake_host`] with the time given in epoch milliseconds.
    pub fn handshake_host_at(&self, host: &str, username: &str, now_millis: i64) -> String {
        match self {
            Admission::None => host.to_owned(),
            Admission::Handshake { secret } => handshake_host_at(host, secret, username, now_millis),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SECRET: &[u8] =
        &[0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff];
    const NOW: i64 = 1_700_000_000_000;

    fn bot(host: &str) -> (String, Token) {
        match parse_host(host) {
            Parsed::Bot { real_host, token } => (real_host.to_owned(), token),
            other => panic!("not a bot host: {other:?}"),
        }
    }

    #[test]
    fn sign_parse_verify_round_trips() {
        let host = handshake_host_at("mc.example.org", SECRET, "Alice", NOW);
        let (real_host, token) = bot(&host);
        assert_eq!(real_host, "mc.example.org");
        assert_eq!(token, Token::sign(SECRET, "Alice", NOW));
        assert_eq!(verify(SECRET, &token, NOW + 1_000, DEFAULT_MAX_AGE), Ok("Alice"));
    }

    #[test]
    fn a_host_without_a_token_is_plain() {
        assert_eq!(parse_host("mc.example.org"), Parsed::Plain);
        assert_eq!(parse_host(""), Parsed::Plain);
    }

    #[test]
    fn tampered_tokens_are_rejected() {
        let token = Token::sign(SECRET, "Alice", NOW);
        let mut flipped = token.clone();
        flipped.signature[0] ^= 1;
        let renamed = Token { username: "Bob".to_owned(), ..token.clone() };
        let shifted = Token { timestamp_millis: NOW + 1, ..token.clone() };
        let truncated = Token { signature: token.signature[..16].to_vec(), ..token.clone() };
        for bad in [&flipped, &renamed, &shifted, &truncated] {
            assert_eq!(verify(SECRET, bad, NOW, DEFAULT_MAX_AGE), Err("bad signature".to_owned()));
        }
        let other = parse_secret("ffeeddccbbaa99887766554433221100").unwrap();
        assert_eq!(verify(&other, &token, NOW, DEFAULT_MAX_AGE), Err("bad signature".to_owned()));
    }

    #[test]
    fn another_version_is_rejected_before_the_signature() {
        let token = Token { version: "v2".to_owned(), ..Token::sign(SECRET, "Alice", NOW) };
        assert_eq!(verify(SECRET, &token, NOW, DEFAULT_MAX_AGE), Err("unsupported handshake version: v2".to_owned()));
    }

    #[test]
    fn the_age_window_is_symmetric() {
        let token = Token::sign(SECRET, "Alice", NOW);
        let max = DEFAULT_MAX_AGE;
        assert_eq!(verify(SECRET, &token, NOW + 30_000, max), Ok("Alice"));
        assert_eq!(verify(SECRET, &token, NOW - 30_000, max), Ok("Alice"));
        assert_eq!(verify(SECRET, &token, NOW + 30_001, max), Err("token expired by 1ms".to_owned()));
        assert_eq!(
            verify(SECRET, &token, NOW - 30_001, max),
            Err("token timestamp is in the future by 30001ms".to_owned())
        );
    }

    #[test]
    fn the_timestamp_must_be_digits() {
        for timestamp in ["+5", "-5", "", "1e3", " 5"] {
            let encoded = URL_SAFE_NO_PAD.encode(format!("v1|Alice|{timestamp}|abcd"));
            assert_eq!(
                parse_host(&format!("h\u{1}{encoded}")),
                Parsed::Malformed(format!("timestamp is not a number: {timestamp}"))
            );
        }
    }

    #[test]
    fn padded_base64url_is_accepted() {
        let encoded = base64::engine::general_purpose::URL_SAFE.encode("v1|Ali|1|abcd");
        assert!(encoded.ends_with('='));
        assert!(matches!(parse_host(&format!("h\u{1}{encoded}")), Parsed::Bot { .. }));
    }

    #[test]
    fn secrets_parse_as_hex_then_base64() {
        assert_eq!(parse_secret(" deadbeef\n").unwrap(), vec![0xde, 0xad, 0xbe, 0xef]);
        assert_eq!(parse_secret("c2VjcmV0").unwrap(), b"secret");
        assert_eq!(parse_secret("c2VjcmV0LWtleS1ieXRlcw==").unwrap(), b"secret-key-bytes");
        assert!(parse_secret("").is_err());
        assert!(parse_secret("not a secret!").is_err());
    }

    #[test]
    fn admission_none_keeps_the_host() {
        assert_eq!(Admission::None.handshake_host_at("mc.example.org", "Alice", NOW), "mc.example.org");
        let signed = Admission::Handshake { secret: SECRET.to_vec() }.handshake_host_at("mc.example.org", "Alice", NOW);
        assert_eq!(signed, handshake_host_at("mc.example.org", SECRET, "Alice", NOW));
    }
}
