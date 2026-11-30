package dev.azaleajs.handshake;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

/** Signs tokens: HMAC-SHA256 over {@code "v1|<username>|<epoch millis>"}. */
public final class HandshakeSigner {

    /** The token version this library signs and verifies. */
    public static final String VERSION = "v1";
    private static final String ALGORITHM = "HmacSHA256";

    private HandshakeSigner() {}

    public static HandshakeToken sign(HandshakeSecret secret, String username, long timestampMillis) {
        byte[] signature = mac(secret, VERSION, username, timestampMillis);
        return new HandshakeToken(VERSION, username, timestampMillis, signature);
    }

    /** The server address a bot sends: {@code realHost}, the delimiter, and a token signed now. */
    public static String handshakeHost(String realHost, HandshakeSecret secret, String username) {
        return HandshakeCodec.encode(realHost, sign(secret, username, System.currentTimeMillis()));
    }

    static byte[] mac(HandshakeSecret secret, String version, String username, long timestampMillis) {
        String message = version + '|' + username + '|' + timestampMillis;
        try {
            Mac mac = Mac.getInstance(ALGORITHM);
            mac.init(new SecretKeySpec(secret.key(), ALGORITHM));
            return mac.doFinal(message.getBytes(StandardCharsets.UTF_8));
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException("HMAC computation failed", e);
        }
    }
}
