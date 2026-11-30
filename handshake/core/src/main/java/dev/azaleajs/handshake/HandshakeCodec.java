package dev.azaleajs.handshake;

import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.HexFormat;

/**
 * The wire form: the real host, U+0001, then
 * {@code base64url-no-pad("v1|<username>|<epoch millis>|<hex signature>")}, in the server address of the handshake
 * packet.
 */
public final class HandshakeCodec {

    public static final char DELIMITER = '\u0001';
    private static final String FIELD = "|";

    /** What a server address holds. */
    public sealed interface Parsed {
        /** A host with a token after it. The token is not verified yet. */
        record Bot(String realHost, HandshakeToken token) implements Parsed {}

        /** A host without a token. */
        record Plain(String host) implements Parsed {}

        /** A host with something after the delimiter that is not a token. */
        record Malformed(String reason) implements Parsed {}
    }

    private HandshakeCodec() {}

    public static String encode(String realHost, HandshakeToken token) {
        String payload = String.join(FIELD,
                token.version(),
                token.username(),
                Long.toString(token.timestampMillis()),
                HexFormat.of().formatHex(token.signature()));
        String encoded = Base64.getUrlEncoder().withoutPadding()
                .encodeToString(payload.getBytes(StandardCharsets.UTF_8));
        return realHost + DELIMITER + encoded;
    }

    public static Parsed parse(String virtualHost) {
        int marker = virtualHost.indexOf(DELIMITER);
        if (marker < 0) {
            return new Parsed.Plain(virtualHost);
        }
        String realHost = virtualHost.substring(0, marker);
        String encoded = virtualHost.substring(marker + 1);

        String payload;
        try {
            payload = new String(Base64.getUrlDecoder().decode(encoded), StandardCharsets.UTF_8);
        } catch (IllegalArgumentException e) {
            return new Parsed.Malformed("payload is not valid base64url");
        }

        String[] fields = payload.split("[|]", -1);
        if (fields.length != 4) {
            return new Parsed.Malformed("expected 4 fields, got " + fields.length);
        }

        long timestampMillis;
        try {
            timestampMillis = parseDigits(fields[2]);
        } catch (NumberFormatException e) {
            return new Parsed.Malformed("timestamp is not a number: " + fields[2]);
        }

        byte[] signature;
        try {
            signature = HexFormat.of().parseHex(fields[3]);
        } catch (IllegalArgumentException e) {
            return new Parsed.Malformed("signature is not valid hex");
        }
        if (signature.length == 0) {
            return new Parsed.Malformed("signature is empty");
        }

        return new Parsed.Bot(realHost, new HandshakeToken(fields[0], fields[1], timestampMillis, signature));
    }

    /** ASCII digits only: no sign and no other scripts' digits, so every timestamp has one spelling. */
    private static long parseDigits(String text) {
        if (text.isEmpty() || !text.chars().allMatch(c -> c >= '0' && c <= '9')) {
            throw new NumberFormatException(text);
        }
        return Long.parseLong(text);
    }
}
