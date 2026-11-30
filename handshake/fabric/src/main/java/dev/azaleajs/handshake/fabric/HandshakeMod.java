package dev.azaleajs.handshake.fabric;

import dev.azaleajs.handshake.HandshakeConfig;
import dev.azaleajs.handshake.HandshakeGate;
import java.nio.file.Path;
import net.fabricmc.api.DedicatedServerModInitializer;
import net.fabricmc.loader.api.FabricLoader;
import org.jspecify.annotations.Nullable;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

/**
 * Admits bots that sign their handshake with the shared secret on an online-mode vanilla server with no proxy: the
 * handshake mixin checks the token and cuts it off the host, and the login mixin lets a verified bot's hello take the
 * offline branch, for its connection alone. Everyone else logs in through Mojang as usual.
 */
public final class HandshakeMod implements DedicatedServerModInitializer {

    public static final Logger LOG = LoggerFactory.getLogger("azaleajs-handshake");
    private static volatile @Nullable HandshakeGate gate;

    @Override
    public void onInitializeServer() {
        Path dir = FabricLoader.getInstance().getConfigDir().resolve("azaleajs-handshake");
        HandshakeConfig config = HandshakeConfig.load(dir, LOG::warn);
        gate = config.gate().orElse(null);
        if (gate == null) {
            LOG.warn("No handshake secret (set {} or {} in {}); bots will not be admitted.",
                    HandshakeConfig.SECRET_ENV, HandshakeConfig.SECRET_KEY, dir.resolve(HandshakeConfig.FILE_NAME));
            return;
        }
        LOG.info("Admitting bots with a signed handshake in offline mode (max age {}s).", config.maxAge().toSeconds());
    }

    /** The gate, or null when there is no secret and the mod does nothing. */
    public static @Nullable HandshakeGate gate() {
        return gate;
    }
}
