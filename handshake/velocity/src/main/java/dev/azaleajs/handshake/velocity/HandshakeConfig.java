package dev.azaleajs.handshake.velocity;

import dev.azaleajs.handshake.HandshakeSecret;
import dev.azaleajs.handshake.HandshakeVerifier;
import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.Optional;
import java.util.Properties;
import org.slf4j.Logger;

/** The plugin's settings: {@code config.properties} in its data directory, with the secret overridable from the environment. */
record HandshakeConfig(Optional<HandshakeSecret> secret, Duration maxAge) {

    static final String FILE_NAME = "config.properties";
    static final String SECRET_ENV = "AZALEAJS_HANDSHAKE_SECRET";
    static final String SECRET_KEY = "secret";
    static final String MAX_AGE_KEY = "max-age-seconds";

    static HandshakeConfig load(Path dataDirectory, Logger log) {
        Properties properties = readProperties(dataDirectory.resolve(FILE_NAME), log);

        String rawSecret = firstNonBlank(System.getenv(SECRET_ENV), properties.getProperty(SECRET_KEY));
        Optional<HandshakeSecret> secret = Optional.empty();
        if (rawSecret != null) {
            try {
                secret = Optional.of(HandshakeSecret.parse(rawSecret));
            } catch (IllegalArgumentException e) {
                log.error("The handshake secret is neither hex nor base64; bots will not be admitted.");
            }
        }

        Duration maxAge = HandshakeVerifier.DEFAULT_MAX_AGE;
        String rawMaxAge = properties.getProperty(MAX_AGE_KEY);
        if (rawMaxAge != null && !rawMaxAge.isBlank()) {
            try {
                maxAge = Duration.ofSeconds(Long.parseLong(rawMaxAge.strip()));
            } catch (NumberFormatException e) {
                log.warn("Invalid {} '{}'; using {}s.", MAX_AGE_KEY, rawMaxAge, maxAge.toSeconds());
            }
        }

        return new HandshakeConfig(secret, maxAge);
    }

    private static Properties readProperties(Path file, Logger log) {
        Properties properties = new Properties();
        if (!Files.exists(file)) {
            return properties;
        }
        try (InputStream in = Files.newInputStream(file)) {
            properties.load(in);
        } catch (IOException e) {
            log.warn("Could not read {}: {}", file, e.toString());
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
