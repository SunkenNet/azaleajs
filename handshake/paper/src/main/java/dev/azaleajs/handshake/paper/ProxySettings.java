package dev.azaleajs.handshake.paper;

/** Paper's proxy settings, read by reflection (they are not in the API). */
final class ProxySettings {

    private ProxySettings() {}

    /** Whether Paper expects its logins forwarded by Velocity; false when the setting cannot be read. */
    static boolean velocityForwarding() {
        try {
            Class<?> global = Class.forName("io.papermc.paper.configuration.GlobalConfiguration");
            Object config = global.getMethod("get").invoke(null);
            Object proxies = config.getClass().getField("proxies").get(config);
            Object velocity = proxies.getClass().getField("velocity").get(proxies);
            return velocity.getClass().getField("enabled").getBoolean(velocity);
        } catch (ReflectiveOperationException | RuntimeException e) {
            return false;
        }
    }
}
