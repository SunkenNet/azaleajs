package dev.azaleajs.handshake;

import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.Optional;
import java.util.Properties;
import java.util.function.Consumer;

/**
 * The settings the Velocity plugin, the Paper plugin and the Fabric mod share: {@code config.properties} in their data
 * directory ({@code secret}, {@code max-age-seconds}), with the secret overridable by {@code AZALEAJS_HANDSHAKE_SECRET}.
 */
public record HandshakeConfig(Optional<HandshakeSecret> secret, Duration maxAge) {

    public static final String FILE_NAME = "config.properties";
    public static final String SECRET_ENV = "AZALEAJS_HANDSHAKE_SECRET";
    public static final String SECRET_KEY = "secret";
    public static final String MAX_AGE_KEY = "max-age-seconds";

    /** Reads the settings; problems go to {@code warn} and leave the default in place. */
    public static HandshakeConfig load(Path dataDirectory, Consumer<String> warn) {
        Properties properties = readProperties(dataDirectory.resolve(FILE_NAME), warn);

        String rawSecret = firstNonBlank(System.getenv(SECRET_ENV), properties.getProperty(SECRET_KEY));
        Optional<HandshakeSecret> secret = Optional.empty();
        if (rawSecret != null) {
            try {
                secret = Optional.of(HandshakeSecret.parse(rawSecret));
            } catch (IllegalArgumentException e) {
                warn.accept("The handshake secret is neither hex nor base64; bots will not be admitted.");
            }
        }

        Duration maxAge = HandshakeVerifier.DEFAULT_MAX_AGE;
        String rawMaxAge = properties.getProperty(MAX_AGE_KEY);
        if (rawMaxAge != null && !rawMaxAge.isBlank()) {
            try {
                maxAge = Duration.ofSeconds(Long.parseLong(rawMaxAge.strip()));
            } catch (NumberFormatException e) {
                warn.accept("Invalid " + MAX_AGE_KEY + " '" + rawMaxAge + "'; using " + maxAge.toSeconds() + "s.");
            }
        }

        return new HandshakeConfig(secret, maxAge);
    }

    /** The gate these settings describe, if there is a secret. */
    public Optional<HandshakeGate> gate() {
        return secret.map(key -> new HandshakeGate(key, maxAge));
    }

    private static Properties readProperties(Path file, Consumer<String> warn) {
        Properties properties = new Properties();
        if (!Files.exists(file)) {
            return properties;
        }
        try (InputStream in = Files.newInputStream(file)) {
            properties.load(in);
        } catch (IOException e) {
            warn.accept("Could not read " + file + ": " + e);
        }
        return properties;
    }

    private static String firstNonBlank(String a, String b) {
        if (a != null && !a.isBlank()) {
            return a;
        }
        if (b != null && !b.isBlank()) {
            return b;
        }
        return null;
    }
}
