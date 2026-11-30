package dev.azaleajs.handshake;

import java.security.MessageDigest;
import java.time.Duration;

/** Checks a token's version, signature (in constant time) and age. */
public final class HandshakeVerifier {

    /** How old (or how far in the future) a token may be, unless configured otherwise. */
    public static final Duration DEFAULT_MAX_AGE = Duration.ofSeconds(30);

    public sealed interface Verdict {
        record Accept(String username) implements Verdict {}

        record Reject(String reason) implements Verdict {}
    }

    private HandshakeVerifier() {}

    /** Accepts a token signed with {@code secret} at most {@code maxAge} before or after {@code nowMillis}. */
    public static Verdict verify(HandshakeSecret secret, HandshakeToken token, long nowMillis, Duration maxAge) {
        if (!HandshakeSigner.VERSION.equals(token.version())) {
            return new Verdict.Reject("unsupported handshake version: " + token.version());
        }
        byte[] expected = HandshakeSigner.mac(secret, token.version(), token.username(), token.timestampMillis());
        if (!MessageDigest.isEqual(expected, token.signature())) {
            return new Verdict.Reject("bad signature");
        }
        long ageMillis = nowMillis - token.timestampMillis();
        long maxMillis = maxAge.toMillis();
        if (ageMillis > maxMillis) {
            return new Verdict.Reject("token expired by " + (ageMillis - maxMillis) + "ms");
        }
        if (ageMillis < -maxMillis) {
            return new Verdict.Reject("token timestamp is in the future by " + (-ageMillis) + "ms");
        }
        return new Verdict.Accept(token.username());
    }
}
