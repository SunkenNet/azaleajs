# Bot handshake

A bot proves it holds a shared secret by signing its handshake. A Velocity proxy, Paper server or Fabric (vanilla)
server with the same secret then lets it log in in offline mode while everyone else still logs in through Mojang.
Players without a token log in as usual.

- `core/`: the Java library (`dev.azaleajs:azaleajs-handshake`, package `dev.azaleajs.handshake`): sign, encode,
  parse, verify. Java 17+.
- `velocity/`: the Velocity plugin (id `azaleajs-handshake`), with the library shaded in. Velocity 4.x, Java 25.
- `paper/`: the Paper plugin, for an online-mode Paper server with no proxy. Paper 26.3, Java 25.
- `fabric/`: the Fabric mod, the same for a vanilla server under Fabric's loader (no Fabric API). Minecraft 26.3.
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

## Paper and vanilla servers without a proxy

On a server with no proxy, the server itself decides whether a login goes through Mojang: `handleHello` in
`ServerLoginPacketListenerImpl` sends the encryption request when `server.usesAuthentication()` (online mode), else
logs the player in with an offline profile. Neither Paper's API nor vanilla offers a per-connection switch, so the
plugin and the mod make that one decision per connection, for verified bots only:

1. When the handshake packet arrives, the token is verified and cut off the host, so the server sees, logs and
   routes by the real host. A malformed, badly signed or stale token is logged and dropped; that connection logs in
   as a player.
2. When the login hello of a verified connection names the bot the token was signed for, that connection takes the
   offline branch. Any other hello on it (another name) goes through Mojang as usual.

The rest of the login is the server's own: bans, the whitelist, `AsyncPlayerPreLoginEvent` and other plugins see the
bot as any offline player. Configuration is the same as the Velocity plugin's (`config.properties` with `secret` and
`max-age-seconds`, or `AZALEAJS_HANDSHAKE_SECRET`).

### Paper plugin

```sh
cp paper/build/libs/azaleajs-handshake-paper-0.1.0.jar <server>/plugins/
# then plugins/azaleajs-handshake/config.properties, or AZALEAJS_HANDSHAKE_SECRET in the server's environment
```

It compiles against the Paper API only and reaches the internals by reflection, all looked up when it enables
(`LoginBridge`): a Netty handler goes in front of each connection's packet handler (Paper's
`ChannelInitializeListenerHolder`), and a verified bot's hello runs Paper's offline branch on that connection
(`createOfflineProfile`, `callPlayerPreLoginEvents`, `startClientVerification`). A Paper build where one of those is
missing makes the plugin log an error and admit no bots; it never half-works. It does nothing when `online-mode` is off
(bots get in anyway) or when Paper expects Velocity forwarding (install the Velocity plugin on the proxy instead).

### Fabric mod (vanilla)

```sh
cp fabric/build/libs/azaleajs-handshake-fabric-0.1.0.jar <server>/mods/
# then config/azaleajs-handshake/config.properties, or AZALEAJS_HANDSHAKE_SECRET in the server's environment
```

A vanilla server has no plugin API, so this is a mod for Fabric's loader (no Fabric API needed). Its mixins rewrite the
handshake packet (`ServerHandshakePacketListenerImpl.handleIntention`) and wrap the `usesAuthentication()` check in
`handleHello` (MixinExtras `@ModifyExpressionValue`, so it composes with other mods touching it).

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

For a server, `HandshakeGate` wraps parse and verify into one call that also checks the name is a valid player name:
`gate.check(address)` is `Plain`, `Admit(realHost, username)` or `Refuse(realHost, reason)`. `HandshakeConfig.load`
reads the settings the plugins use.

## Tests

```sh
cd handshake && ./gradlew build           # Java unit and golden tests; builds all three server jars
cargo test -p azaleajs-handshake          # Rust unit and golden tests
```
