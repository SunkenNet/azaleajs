# Bot handshake

A bot proves it holds a shared secret by signing its handshake. A Velocity proxy with the same secret then lets it
log in in offline mode on an online-mode network, without a Mojang account. Players without a token log in as usual.

- `core/`: the Java library (`dev.azaleajs:azaleajs-handshake`, package `dev.azaleajs.handshake`): sign, encode,
  parse, verify. Java 17+.
- `velocity/`: the Velocity plugin (id `azaleajs-handshake`), with the library shaded in. Velocity 4.x, Java 25.
- `crates/azaleajs-handshake` (in the repository root): the same in Rust; the bot client signs with it.
- `crates/azaleajs-handshake/golden/handshake.json`: vectors both implementations test against (see its README).

## Wire format

The bot puts the token after the host in the server address field of its handshake packet:

```
<host> U+0001 base64url-no-pad("v1|<username>|<epoch millis>|<hex HMAC-SHA256(secret, "v1|<username>|<epoch millis>")>")
```

- `<host>` is the address the player would have typed. The verifier splits at the first U+0001.
- `<epoch millis>` is decimal ASCII digits. `<username>` must equal the name in the login packet.
- The secret is raw bytes, written as hex or, if that fails, standard base64. Use 32 random bytes:
  `openssl rand -hex 32`.
- A token is accepted from `max-age` before to `max-age` after the verifier's clock (30 s by default).

## Threat model

Anyone with the secret can log in under any name, so treat it like a password and keep it out of bots you do not run.
The handshake is not encrypted: anyone who can read the traffic can replay a token for the same name until it is
`max-age` old. A verified bot has no Mojang identity: it gets the offline UUID for its name and no skin.

## Velocity plugin

Build it and drop the jar into the proxy's `plugins/`:

```sh
cd handshake && ./gradlew build      # needs JDK 25
cp velocity/build/libs/azaleajs-handshake-velocity-0.1.0.jar <velocity>/plugins/
```

Configure the secret in `plugins/azaleajs-handshake/config.properties`, or in the environment as
`AZALEAJS_HANDSHAKE_SECRET` (which wins over the file):

```properties
secret=00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff
max-age-seconds=30
```

Without a secret the plugin logs a warning and admits no bots. With one, on each login it:

- ignores addresses without a token, and logs malformed tokens at debug level;
- verifies the token, and logs and ignores one that is expired, from the future or badly signed;
- ignores a valid token signed for another username than the one logging in;
- otherwise forces offline mode for that login. It runs last among pre-login listeners, so this also overrides an
  earlier plugin's denial (a maintenance or whitelist gate at that stage);
- routes the player by the real host when the proxy has a forced host for it, since Velocity would otherwise look up
  the whole address, token included, and fall back to the try list.

Ignored tokens leave the login to Velocity: on an online-mode proxy a bot without a Mojang account is then refused.

## Paper and other servers without a proxy

There is no Paper plugin. Paper's `PlayerHandshakeEvent` can read the token and change the forwarded host, UUID
and properties, but whether a login goes through Mojang authentication is decided by the server-wide
`online-mode` setting; no API turns it off for one connection. Doing so would need a patch to the login listener
or Netty pipeline injection. Run the server behind Velocity with this plugin, or in offline mode, where bots need no
token.

## Signing from a bot

The azaleajs client signs every bot it starts when given a secret:

```sh
azaleajs --handshake-secret 0011...eeff ...
AZALEAJS_HANDSHAKE_SECRET=0011...eeff azaleajs ...
```

From Rust, `azaleajs_handshake::handshake_host(host, &secret, username)` returns the address to send; `parse_host`
and `verify` are the verifying side.

## Using the library from Java

Publish it to the local Maven repository (`./gradlew :core:publishToMavenLocal`), then depend on
`dev.azaleajs:azaleajs-handshake:0.1.0` with `mavenLocal()` among the repositories. Shade and relocate it if you
ship it inside a plugin.

```java
HandshakeSecret secret = HandshakeSecret.parse(System.getenv("AZALEAJS_HANDSHAKE_SECRET"));

// A bot: the server address to put in the handshake packet.
String address = HandshakeSigner.handshakeHost("play.example.net", secret, "bot_1");

// A server: check the address it received.
switch (HandshakeCodec.parse(address)) {
    case HandshakeCodec.Parsed.Plain plain -> { /* no token */ }
    case HandshakeCodec.Parsed.Malformed malformed -> { /* malformed.reason() */ }
    case HandshakeCodec.Parsed.Bot bot -> {
        var verdict = HandshakeVerifier.verify(secret, bot.token(), System.currentTimeMillis(),
                HandshakeVerifier.DEFAULT_MAX_AGE);
        // Verdict.Accept(username): admit if it equals the login name. Verdict.Reject(reason): treat as a player.
    }
}
```

## Tests

```sh
cd handshake && ./gradlew build           # Java unit and golden tests
cargo test -p azaleajs-handshake          # Rust unit and golden tests
```
