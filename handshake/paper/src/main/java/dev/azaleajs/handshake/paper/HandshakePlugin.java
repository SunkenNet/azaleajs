package dev.azaleajs.handshake.paper;

import dev.azaleajs.handshake.HandshakeConfig;
import dev.azaleajs.handshake.HandshakeGate;
import java.util.Optional;
import org.bukkit.plugin.java.JavaPlugin;

/**
 * Admits bots that sign their handshake with the shared secret on an online-mode Paper server that has no proxy in
 * front of it: a verified bot logs in through Paper's own offline login (its offline profile and the pre-login events),
 * everyone else through Mojang as usual. Behind Velocity, install the Velocity plugin on the proxy instead.
 */
public final class HandshakePlugin extends JavaPlugin {

    private LoginBridge bridge;

    @Override
    public void onEnable() {
        HandshakeConfig config = HandshakeConfig.load(getDataPath(), getSLF4JLogger()::warn);
        Optional<HandshakeGate> gate = config.gate();
        if (gate.isEmpty()) {
            getSLF4JLogger().warn("No handshake secret (set {} or {} in {}); bots will not be admitted.",
                    HandshakeConfig.SECRET_ENV, HandshakeConfig.SECRET_KEY, getDataPath().resolve(HandshakeConfig.FILE_NAME));
            return;
        }
        if (!getServer().getOnlineMode()) {
            getSLF4JLogger().info("online-mode is off: bots log in without a handshake token; nothing to do.");
            return;
        }
        if (ProxySettings.velocityForwarding()) {
            getSLF4JLogger().warn("Velocity forwarding is on: logins come from the proxy, so install the plugin there; "
                    + "not admitting bots here.");
            return;
        }
        try {
            bridge = LoginBridge.resolve(getServer().getClass().getClassLoader(), getSLF4JLogger());
            bridge.install(gate.get());
        } catch (ReflectiveOperationException | RuntimeException e) {
            bridge = null;
            getSLF4JLogger().error("This Paper build does not have the login internals the plugin uses; bots will not "
                    + "be admitted. Everyone else logs in as usual.", e);
            return;
        }
        getSLF4JLogger().info("Admitting bots with a signed handshake in offline mode (max age {}s).",
                gate.get().maxAge().toSeconds());
    }

    @Override
    public void onDisable() {
        if (bridge != null) {
            bridge.uninstall();
            bridge = null;
        }
    }
}
