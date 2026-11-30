package dev.azaleajs.handshake;

import static org.assertj.core.api.Assertions.assertThat;

import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import dev.azaleajs.handshake.HandshakeCodec.Parsed;
import dev.azaleajs.handshake.HandshakeVerifier.Verdict;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;

/** Checks the shared golden vectors, which the Rust crate checks too. */
class HandshakeGoldenTest {

    private static String text;
    private static JsonObject golden;
    private static String realHost;
    private static Duration maxAge;

    @BeforeAll
    static void load() throws IOException {
        text = Files.readString(Path.of(System.getProperty("azaleajs.golden")), StandardCharsets.UTF_8);
        golden = JsonParser.parseString(text).getAsJsonObject();
        realHost = golden.get("realHost").getAsString();
        maxAge = Duration.ofMillis(golden.get("maxAgeMillis").getAsLong());
    }

    @Test
    void theFileIsWhatTheGeneratorWrites() {
        assertThat(text).isEqualTo(HandshakeVectors.render());
    }

    @Test
    void signedVectorsEncodeParseAndVerify() {
        assertThat(golden.getAsJsonArray("signed")).hasSize(18);
        for (JsonElement element : golden.getAsJsonArray("signed")) {
            JsonObject vector = element.getAsJsonObject();
            HandshakeSecret secret = HandshakeSecret.parse(vector.get("secret").getAsString());
            String username = vector.get("username").getAsString();
            long millis = vector.get("millis").getAsLong();
            String host = vector.get("host").getAsString();

            HandshakeToken token = HandshakeSigner.sign(secret, username, millis);
            assertThat(HandshakeCodec.encode(realHost, token)).isEqualTo(host);
            assertThat(HandshakeCodec.parse(host)).isEqualTo(new Parsed.Bot(realHost, token));
            assertThat(HandshakeVerifier.verify(secret, token, millis, maxAge)).isEqualTo(new Verdict.Accept(username));

            byte[] flipped = token.signature();
            flipped[flipped.length - 1] ^= 0x40;
            for (HandshakeToken tampered : new HandshakeToken[] {
                new HandshakeToken("v1", username, millis, flipped),
                new HandshakeToken("v1", username + "x", millis, token.signature()),
                new HandshakeToken("v1", username, millis + 1, token.signature()),
            }) {
                assertThat(HandshakeVerifier.verify(secret, tampered, millis, maxAge)).isEqualTo(new Verdict.Reject("bad signature"));
            }
        }
    }

    @Test
    void plainHostsParseAsPlain() {
        for (JsonElement element : golden.getAsJsonArray("plain")) {
            String host = element.getAsString();
            assertThat(HandshakeCodec.parse(host)).isEqualTo(new Parsed.Plain(host));
        }
    }

    @Test
    void malformedHostsParseAsMalformed() {
        for (JsonElement element : golden.getAsJsonArray("malformed")) {
            JsonObject vector = element.getAsJsonObject();
            assertThat(HandshakeCodec.parse(vector.get("host").getAsString()))
                    .isEqualTo(new Parsed.Malformed(vector.get("reason").getAsString()));
        }
    }

    @Test
    void rejectedTokensAreRejectedForTheirReason() {
        for (JsonElement element : golden.getAsJsonArray("rejected")) {
            JsonObject vector = element.getAsJsonObject();
            HandshakeSecret secret = HandshakeSecret.parse(vector.get("secret").getAsString());
            Parsed parsed = HandshakeCodec.parse(vector.get("host").getAsString());
            assertThat(parsed).isInstanceOf(Parsed.Bot.class);
            Verdict verdict = HandshakeVerifier.verify(secret, ((Parsed.Bot) parsed).token(), vector.get("nowMillis").getAsLong(), maxAge);
            assertThat(verdict).isEqualTo(new Verdict.Reject(vector.get("reason").getAsString()));
        }
    }
}
