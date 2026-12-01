# Bot handshake

Bots that sign their handshake with a shared secret log in in offline mode on an online-mode server; everyone else still goes through Mojang.

| Path | What | Needs |
| --- | --- | --- |
| `core/` | Java library `dev.azaleajs:azaleajs-handshake` (package `dev.azaleajs.handshake`): sign, encode, parse, verify | Java 17+ |
| `velocity/` | Velocity plugin (id `azaleajs-handshake`), library shaded in | Velocity 4.x, Java 25 |
| `paper/` | Paper plugin, for an online-mode Paper server with no proxy | Paper 26.3, Java 25 |
| `fabric/` | Fabric mod, for a vanilla server under Fabric's loader (no Fabric API) | Minecraft 26.3 |
| [`crates/azaleajs-handshake`](../crates/azaleajs-handshake) | Rust implementation; the bot client signs with it | |
| [`golden/handshake.json`](../crates/azaleajs-handshake/golden/README.md) | Vectors both implementations test against | |

## Wire format

Appended to the host in the handshake packet's server address field:

```
<host> U+0001 base64url-no-pad("v1|<username>|<epoch millis>|<hex HMAC-SHA256(secret, "v1|<username>|<epoch millis>")>")
```

- `<host>`: what the player would have typed; the verifier splits at the first U+0001
- `<epoch millis>`: decimal ASCII digits; `<username>` must equal the name in the login packet
- Secret: raw bytes, written as hex, else standard base64; use 32 random bytes (`openssl rand -hex 32`)
- Accepted from `max-age` before to `max-age` after the verifier's clock (default 30 s)

## Threat model

- The secret logs in under any name: treat it as a password, keep it out of bots you do not run
- Not encrypted: anyone reading the traffic can replay a token for the same name until it is `max-age` old
- A verified bot has no Mojang identity: offline UUID for its name, no skin

## Install

```sh
cd handshake && ./gradlew build      # needs JDK 25
cp velocity/build/libs/azaleajs-handshake-velocity-0.1.0.jar <velocity>/plugins/
cp paper/build/libs/azaleajs-handshake-paper-0.1.0.jar <server>/plugins/
cp fabric/build/libs/azaleajs-handshake-fabric-0.1.0.jar <server>/mods/
```

Config in `plugins/azaleajs-handshake/config.properties` (Fabric: `config/azaleajs-handshake/config.properties`); `AZALEAJS_HANDSHAKE_SECRET` in the environment wins over the file. Without a secret: warning logged, no bots admitted.

```properties
secret=00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff
max-age-seconds=30
```

## Velocity

- No token: ignored. Malformed token: logged at debug
- Expired, from the future or badly signed: logged, ignored. Valid but signed for another username: ignored
- Ignored tokens leave the login to Velocity: on an online-mode proxy a bot without a Mojang account is refused
- Otherwise forces offline mode; runs last among pre-login listeners, so it overrides an earlier plugin's denial (maintenance or whitelist gate at that stage)
- Routes by the real host when the proxy has a forced host for it (Velocity would look up the whole address, token included, and fall back to the try list)

## Paper and Fabric (no proxy)

The server's only switch is `server.usesAuthentication()` in `ServerLoginPacketListenerImpl.handleHello`; there is no per-connection one, so the plugin/mod makes that decision per connection:

1. Handshake packet: token verified and cut off the host, so the server sees, logs and routes by the real host. Malformed, badly signed or stale: logged, dropped, connection logs in as a player
2. Login hello naming the bot the token was signed for: offline branch. Any other name on that connection: Mojang as usual

- The rest of the login is the server's: bans, whitelist, `AsyncPlayerPreLoginEvent` and other plugins see an offline player
- Paper: Paper API only, internals by reflection looked up on enable (`LoginBridge`): a Netty handler before each connection's packet handler (`ChannelInitializeListenerHolder`), offline branch via `createOfflineProfile`, `callPlayerPreLoginEvents`, `startClientVerification`
- Paper: if any of those is missing it logs an error and admits no bots (never half-works)
- Paper: does nothing when `online-mode` is off (bots get in anyway) or Paper expects Velocity forwarding (use the Velocity plugin)
- Fabric: mixins on `ServerHandshakePacketListenerImpl.handleIntention` and the `usesAuthentication()` check in `handleHello` (MixinExtras `@ModifyExpressionValue`, composes with other mods)

## Signing from a bot

```sh
azaleajs --handshake-secret 0011...eeff ...      # or AZALEAJS_HANDSHAKE_SECRET=0011...eeff
```

- Rust: `azaleajs_handshake::handshake_host(host, &secret, username)` returns the address; `parse_host` and `verify` verify

## Java library

- `./gradlew :core:publishToMavenLocal`, then depend on `dev.azaleajs:azaleajs-handshake:0.1.0` with `mavenLocal()`; shade and relocate inside a plugin

```java
HandshakeSecret secret = HandshakeSecret.parse(System.getenv("AZALEAJS_HANDSHAKE_SECRET"));
String address = HandshakeSigner.handshakeHost("play.example.net", secret, "bot_1");   // bot side
switch (HandshakeCodec.parse(address)) {                                                // server side
    case HandshakeCodec.Parsed.Plain plain -> { /* no token */ }
    case HandshakeCodec.Parsed.Malformed malformed -> { /* malformed.reason() */ }
    case HandshakeCodec.Parsed.Bot bot -> HandshakeVerifier.verify(secret, bot.token(),
            System.currentTimeMillis(), HandshakeVerifier.DEFAULT_MAX_AGE);
            // Verdict.Accept(username): admit if it equals the login name. Verdict.Reject(reason): a player
}
```

- `HandshakeGate`: parse + verify + valid player name check; `gate.check(address)` is `Plain`, `Admit(realHost, username)` or `Refuse(realHost, reason)`
- `HandshakeConfig.load`: reads the plugins' settings

## Tests

```sh
cd handshake && ./gradlew build           # Java unit and golden tests; builds all three server jars
cargo test -p azaleajs-handshake          # Rust unit and golden tests
```
