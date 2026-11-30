package dev.azaleajs.handshake;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import dev.azaleajs.handshake.HandshakeCodec.Parsed;
import dev.azaleajs.handshake.HandshakeVerifier.Verdict;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.Base64;
import org.junit.jupiter.api.Test;

class HandshakeRoundTripTest {

    private static final HandshakeSecret SECRET = HandshakeSecret.fromHex("00112233445566778899aabbccddeeff");
    private static final Duration MAX_AGE = Duration.ofSeconds(30);
    private static final long NOW = 1_700_000_000_000L;

    @Test
    void signEncodeParseVerifyAccepts() {
        HandshakeToken token = HandshakeSigner.sign(SECRET, "Alice", NOW);
        String host = HandshakeCodec.encode("mc.example.org", token);

        Parsed parsed = HandshakeCodec.parse(host);
        assertThat(parsed).isEqualTo(new Parsed.Bot("mc.example.org", token));

        Verdict verdict = HandshakeVerifier.verify(SECRET, ((Parsed.Bot) parsed).token(), NOW + 1_000L, MAX_AGE);
        assertThat(verdict).isEqualTo(new Verdict.Accept("Alice"));
    }

    @Test
    void handshakeHostSignsNow() {
        long before = System.currentTimeMillis();
        Parsed parsed = HandshakeCodec.parse(HandshakeSigner.handshakeHost("mc.example.org", SECRET, "Alice"));
        HandshakeToken token = ((Parsed.Bot) parsed).token();
        assertThat(token.timestampMillis()).isBetween(before, System.currentTimeMillis());
        assertThat(HandshakeVerifier.verify(SECRET, token, System.currentTimeMillis(), MAX_AGE)).isEqualTo(new Verdict.Accept("Alice"));
    }

    @Test
    void plainHostnameParsesAsPlain() {
        assertThat(HandshakeCodec.parse("mc.example.org")).isEqualTo(new Parsed.Plain("mc.example.org"));
    }

    @Test
    void tokensDoNotShareTheirSignatureArray() {
        HandshakeToken token = HandshakeSigner.sign(SECRET, "Alice", NOW);
        token.signature()[0] ^= 0x01;
        assertThat(HandshakeVerifier.verify(SECRET, token, NOW, MAX_AGE)).isEqualTo(new Verdict.Accept("Alice"));
    }

    @Test
    void wrongSecretRejected() {
        HandshakeToken token = HandshakeSigner.sign(SECRET, "Alice", NOW);
        HandshakeSecret other = HandshakeSecret.fromHex("ffeeddccbbaa99887766554433221100");
        assertThat(HandshakeVerifier.verify(other, token, NOW, MAX_AGE)).isEqualTo(new Verdict.Reject("bad signature"));
    }

    @Test
    void theAgeWindowIsSymmetric() {
        HandshakeToken token = HandshakeSigner.sign(SECRET, "Alice", NOW);
        assertThat(HandshakeVerifier.verify(SECRET, token, NOW + 30_000L, MAX_AGE)).isInstanceOf(Verdict.Accept.class);
        assertThat(HandshakeVerifier.verify(SECRET, token, NOW - 30_000L, MAX_AGE)).isInstanceOf(Verdict.Accept.class);
        assertThat(HandshakeVerifier.verify(SECRET, token, NOW + 30_001L, MAX_AGE)).isEqualTo(new Verdict.Reject("token expired by 1ms"));
        assertThat(HandshakeVerifier.verify(SECRET, token, NOW - 30_001L, MAX_AGE))
                .isEqualTo(new Verdict.Reject("token timestamp is in the future by 30001ms"));
    }

    @Test
    void paddedBase64urlIsAccepted() {
        String encoded = Base64.getUrlEncoder().encodeToString("v1|Ali|1|abcd".getBytes(StandardCharsets.UTF_8));
        assertThat(encoded).endsWith("=");
        assertThat(HandshakeCodec.parse("h" + HandshakeCodec.DELIMITER + encoded)).isInstanceOf(Parsed.Bot.class);
    }

    @Test
    void secretsParseAsHexThenBase64() {
        assertThat(HandshakeSecret.parse(" deadbeef\n").key()).containsExactly(0xde, 0xad, 0xbe, 0xef);
        assertThat(HandshakeSecret.parse("c2VjcmV0").key()).isEqualTo("secret".getBytes(StandardCharsets.UTF_8));
        assertThatThrownBy(() -> HandshakeSecret.parse("")).isInstanceOf(IllegalArgumentException.class);
        assertThatThrownBy(() -> HandshakeSecret.parse("not a secret!")).isInstanceOf(IllegalArgumentException.class);
    }
}
