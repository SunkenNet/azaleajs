package dev.azaleajs.handshake.velocity;

import com.google.inject.Inject;
import com.velocitypowered.api.event.Subscribe;
import com.velocitypowered.api.event.connection.PreLoginEvent;
import com.velocitypowered.api.event.connection.PreLoginEvent.PreLoginComponentResult;
import com.velocitypowered.api.event.player.PlayerChooseInitialServerEvent;
import com.velocitypowered.api.event.proxy.ProxyInitializeEvent;
import com.velocitypowered.api.plugin.Plugin;
import com.velocitypowered.api.plugin.annotation.DataDirectory;
import com.velocitypowered.api.proxy.InboundConnection;
import com.velocitypowered.api.proxy.ProxyServer;
import com.velocitypowered.api.proxy.server.RegisteredServer;
import dev.azaleajs.handshake.HandshakeCodec;
import dev.azaleajs.handshake.HandshakeConfig;
import dev.azaleajs.handshake.HandshakeCodec.Parsed;
import dev.azaleajs.handshake.HandshakeSecret;
import dev.azaleajs.handshake.HandshakeVerifier;
import dev.azaleajs.handshake.HandshakeVerifier.Verdict;
import java.net.InetSocketAddress;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Locale;
import java.util.Optional;
import org.slf4j.Logger;

/**
 * Admits bots that sign their handshake with the shared secret: a verified bot logs in in offline mode, past the
 * proxy's Mojang authentication and any earlier pre-login denial. Everyone else logs in as usual.
 */
@Plugin(
        id = "azaleajs-handshake",
        name = "azaleajs-handshake",
        version = BuildInfo.VERSION,
        description = "Admits bots that sign their handshake with a shared secret, in offline mode.")
public final class HandshakePlugin {

    private final ProxyServer proxy;
    private final Logger log;
    private final Path dataDirectory;
    private volatile Gate gate;

    @Inject
    public HandshakePlugin(ProxyServer proxy, Logger log, @DataDirectory Path dataDirectory) {
        this.proxy = proxy;
        this.log = log;
        this.dataDirectory = dataDirectory;
    }

    @Subscribe
    public void onProxyInitialize(ProxyInitializeEvent event) {
        HandshakeConfig config = HandshakeConfig.load(dataDirectory, log::warn);
        if (config.secret().isEmpty()) {
            log.warn("No handshake secret (set {} or {} in {}); bots will not be admitted.",
                    HandshakeConfig.SECRET_ENV, HandshakeConfig.SECRET_KEY, dataDirectory.resolve(HandshakeConfig.FILE_NAME));
            this.gate = null;
            return;
        }
        this.gate = new Gate(config.secret().get(), config.maxAge());
        log.info("Admitting bots with a signed handshake (max age {}s).", config.maxAge().toSeconds());
    }

    /** Runs last so that its result is the one Velocity acts on. */
    @Subscribe(priority = Short.MIN_VALUE)
    public void onPreLogin(PreLoginEvent event) {
        Gate active = gate;
        if (active == null) {
            return;
        }
        switch (parse(event.getConnection())) {
            case Parsed.Plain plain -> {
            }
            case Parsed.Malformed malformed ->
                    log.debug("Malformed handshake token from {}: {}", event.getUsername(), malformed.reason());
            case Parsed.Bot bot -> admit(event, active, bot);
        }
    }

    private void admit(PreLoginEvent event, Gate active, Parsed.Bot bot) {
        Verdict verdict = HandshakeVerifier.verify(active.secret(), bot.token(), System.currentTimeMillis(), active.maxAge());
        switch (verdict) {
            case Verdict.Reject reject -> log.warn("Rejected the handshake token of {}: {}", event.getUsername(), reject.reason());
            case Verdict.Accept accept -> {
                if (!accept.username().equals(event.getUsername())) {
                    log.warn("Handshake token for {} sent by {}; ignoring it.", accept.username(), event.getUsername());
                    return;
                }
                event.setResult(PreLoginComponentResult.forceOfflineMode());
                log.info("Admitting bot {} in offline mode.", event.getUsername());
            }
        }
    }

    /**
     * Velocity looks forced hosts up by the whole virtual host, token included, so a bot would always land on the
     * default try list. This routes it by the real host instead. Runs early so other plugins can still override it.
     */
    @Subscribe(priority = Short.MAX_VALUE / 2)
    public void onChooseInitialServer(PlayerChooseInitialServerEvent event) {
        if (!(parse(event.getPlayer()) instanceof Parsed.Bot bot)) {
            return;
        }
        List<String> forced = proxy.getConfiguration().getForcedHosts().get(bot.realHost().toLowerCase(Locale.ROOT));
        if (forced == null) {
            return;
        }
        forced.stream()
                .map(proxy::getServer)
                .flatMap(Optional::stream)
                .findFirst()
                .ifPresent((RegisteredServer server) -> event.setInitialServer(server));
    }

    private static Parsed parse(InboundConnection connection) {
        Optional<InetSocketAddress> virtualHost = connection.getVirtualHost();
        if (virtualHost.isEmpty()) {
            return new Parsed.Plain("");
        }
        return HandshakeCodec.parse(virtualHost.get().getHostString());
    }

    private record Gate(HandshakeSecret secret, Duration maxAge) {}
}
