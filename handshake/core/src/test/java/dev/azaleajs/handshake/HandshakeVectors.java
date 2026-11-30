package dev.azaleajs.handshake;

import com.google.gson.Gson;
import com.google.gson.GsonBuilder;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Base64;
import java.util.HexFormat;
import java.util.List;

/**
 * Writes the golden vectors that this library and the Rust crate both test against.
 * Run with {@code ./gradlew :core:goldenVectors}; with no argument it prints to standard output.
 */
public final class HandshakeVectors {

    static final String REAL_HOST = "play.example.net";
    static final long MAX_AGE_MILLIS = 30_000L;
    private static final String[] SECRETS = {"00112233445566778899aabbccddeeff", "c2VjcmV0LWtleS1ieXRlcw==", "deadbeef"};
    private static final String[] USERNAMES = {"bot_1", "Steve", "Sixteen_Chars_16"};
    private static final long[] TIMES = {1_750_000_000_000L, 1L};
    private static final Gson GSON = new GsonBuilder().disableHtmlEscaping().create();

    private HandshakeVectors() {}

    public static void main(String[] args) throws IOException {
        String json = render();
        if (args.length == 0) {
            System.out.print(json);
        } else {
            Files.writeString(Path.of(args[0]), json, StandardCharsets.UTF_8);
        }
    }

    static String render() {
        List<String> signed = new ArrayList<>();
        for (String secret : SECRETS) {
            for (String username : USERNAMES) {
                for (long millis : TIMES) {
                    String host = HandshakeCodec.encode(REAL_HOST, HandshakeSigner.sign(HandshakeSecret.parse(secret), username, millis));
                    signed.add("{\"secret\": " + str(secret) + ", \"username\": " + str(username) + ", \"millis\": " + millis
                            + ", \"host\": " + str(host) + "}");
                }
            }
        }

        List<String> plain = List.of(str(REAL_HOST), str(""), str("10.0.0.1"));

        List<String> malformed = new ArrayList<>();
        for (String encoded : List.of("!!!", "abcde", payload(""), payload("v1|bot_1|1"), payload("v1|bot_1|1|ab|cd"),
                payload("v1|bot_1|12x|abcd"), payload("v1|bot_1|+5|abcd"), payload("v1|bot_1|-5|abcd"), payload("v1|bot_1||abcd"),
                payload("v1|bot_1|99999999999999999999|abcd"), payload("v1|bot_1|1|xyz"), payload("v1|bot_1|1|abc"),
                payload("v1|bot_1|1|"))) {
            String host = REAL_HOST + HandshakeCodec.DELIMITER + encoded;
            if (!(HandshakeCodec.parse(host) instanceof HandshakeCodec.Parsed.Malformed m)) {
                throw new IllegalStateException("not malformed: " + encoded);
            }
            malformed.add("{\"host\": " + str(host) + ", \"reason\": " + str(m.reason()) + "}");
        }

        HandshakeSecret secret = HandshakeSecret.parse(SECRETS[0]);
        HandshakeSecret other = HandshakeSecret.parse(SECRETS[2]);
        long at = TIMES[0];
        HandshakeToken token = HandshakeSigner.sign(secret, "bot_1", at);
        byte[] flipped = token.signature();
        flipped[0] ^= 0x01;
        List<String> rejected = new ArrayList<>();
        rejected.add(rejected(secret, new HandshakeToken("v2", "bot_1", at, HandshakeSigner.mac(secret, "v2", "bot_1", at)), at));
        rejected.add(rejected(secret, new HandshakeToken("v1", "bot_1", at, flipped), at));
        rejected.add(rejected(secret, new HandshakeToken("v1", "bot_2", at, token.signature()), at));
        rejected.add(rejected(secret, new HandshakeToken("v1", "bot_1", at + 1, token.signature()), at));
        rejected.add(rejected(other, token, at));
        rejected.add(rejected(secret, token, at + MAX_AGE_MILLIS + 1));
        rejected.add(rejected(secret, token, at - MAX_AGE_MILLIS - 1));

        return "{\n"
                + "  \"realHost\": " + str(REAL_HOST) + ",\n"
                + "  \"maxAgeMillis\": " + MAX_AGE_MILLIS + ",\n"
                + "  \"signed\": [\n    " + String.join(",\n    ", signed) + "\n  ],\n"
                + "  \"plain\": [" + String.join(", ", plain) + "],\n"
                + "  \"malformed\": [\n    " + String.join(",\n    ", malformed) + "\n  ],\n"
                + "  \"rejected\": [\n    " + String.join(",\n    ", rejected) + "\n  ]\n"
                + "}\n";
    }

    private static String rejected(HandshakeSecret secret, HandshakeToken token, long nowMillis) {
        String host = HandshakeCodec.encode(REAL_HOST, token);
        if (!(HandshakeVerifier.verify(secret, token, nowMillis, java.time.Duration.ofMillis(MAX_AGE_MILLIS))
                instanceof HandshakeVerifier.Verdict.Reject reject)) {
            throw new IllegalStateException("accepted: " + token);
        }
        return "{\"secret\": " + str(HexFormat.of().formatHex(secret.key())) + ", \"host\": " + str(host)
                + ", \"nowMillis\": " + nowMillis + ", \"reason\": " + str(reject.reason()) + "}";
    }

    private static String payload(String text) {
        return Base64.getUrlEncoder().withoutPadding().encodeToString(text.getBytes(StandardCharsets.UTF_8));
    }

    private static String str(String value) {
        return GSON.toJson(value);
    }
}
