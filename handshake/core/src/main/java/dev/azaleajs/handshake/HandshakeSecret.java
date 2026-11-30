package dev.azaleajs.handshake;

import java.util.Base64;
import java.util.HexFormat;
import java.util.Objects;

/** The shared key that bots sign with and the proxy verifies with. */
public record HandshakeSecret(byte[] key) {

    public HandshakeSecret {
        Objects.requireNonNull(key, "key");
        if (key.length == 0) {
            throw new IllegalArgumentException("handshake secret must not be empty");
        }
        key = key.clone();
    }

    @Override
    public byte[] key() {
        return key.clone();
    }

    @Override
    public String toString() {
        return "HandshakeSecret[" + key.length + " bytes]";
    }

    public static HandshakeSecret fromHex(String hex) {
        return new HandshakeSecret(HexFormat.of().parseHex(hex.strip()));
    }

    public static HandshakeSecret fromBase64(String base64) {
        return new HandshakeSecret(Base64.getDecoder().decode(base64.strip()));
    }

    /** Parses hex first, then standard base64. Throws {@link IllegalArgumentException} if it is neither or empty. */
    public static HandshakeSecret parse(String raw) {
        try {
            return fromHex(raw);
        } catch (IllegalArgumentException notHex) {
            return fromBase64(raw);
        }
    }
}
