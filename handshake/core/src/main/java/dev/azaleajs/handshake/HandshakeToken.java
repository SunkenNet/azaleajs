package dev.azaleajs.handshake;

import java.util.Arrays;
import java.util.HexFormat;
import java.util.Objects;

/** A decoded token: who it was signed for, when, and the HMAC. Not verified by construction. */
public record HandshakeToken(String version, String username, long timestampMillis, byte[] signature) {

    public HandshakeToken {
        Objects.requireNonNull(version, "version");
        Objects.requireNonNull(username, "username");
        Objects.requireNonNull(signature, "signature");
        if (signature.length == 0) {
            throw new IllegalArgumentException("signature must not be empty");
        }
        signature = signature.clone();
    }

    @Override
    public byte[] signature() {
        return signature.clone();
    }

    @Override
    public boolean equals(Object other) {
        return other instanceof HandshakeToken token
                && version.equals(token.version)
                && username.equals(token.username)
                && timestampMillis == token.timestampMillis
                && Arrays.equals(signature, token.signature);
    }

    @Override
    public int hashCode() {
        return Objects.hash(version, username, timestampMillis, Arrays.hashCode(signature));
    }

    @Override
    public String toString() {
        return "HandshakeToken[" + version + ", " + username + ", " + timestampMillis + ", "
                + HexFormat.of().formatHex(signature) + "]";
    }
}
