package dev.azaleajs.handshake;

import static org.assertj.core.api.Assertions.assertThat;

import java.time.Duration;
import org.junit.jupiter.api.Test;

class HandshakeGateTest {

    private static final HandshakeSecret SECRET = HandshakeSecret.fromHex("00112233445566778899aabbccddeeff");
    private static final HandshakeGate GATE = new HandshakeGate(SECRET, Duration.ofSeconds(30));
    private static final long NOW = 1_700_000_000_000L;

    @Test
    void plainHostIsPlain() {
        assertThat(GATE.check("play.example.net", NOW)).isEqualTo(new HandshakeGate.Result.Plain());
    }

    @Test
    void signedHostAdmitsItsBot() {
        String host = HandshakeCodec.encode("play.example.net", HandshakeSigner.sign(SECRET, "bot_0", NOW));
        assertThat(GATE.check(host, NOW + 1_000)).isEqualTo(new HandshakeGate.Result.Admit("play.example.net", "bot_0"));
    }

    @Test
    void wrongSecretIsRefusedWithItsRealHost() {
        HandshakeSecret other = HandshakeSecret.fromHex("ffeeddccbbaa99887766554433221100");
        String host = HandshakeCodec.encode("play.example.net", HandshakeSigner.sign(other, "bot_0", NOW));
        assertThat(GATE.check(host, NOW)).isEqualTo(new HandshakeGate.Result.Refuse("play.example.net", "bad signature"));
    }

    @Test
    void staleTokenIsRefused() {
        String host = HandshakeCodec.encode("play.example.net", HandshakeSigner.sign(SECRET, "bot_0", NOW));
        assertThat(GATE.check(host, NOW + 31_000)).isInstanceOf(HandshakeGate.Result.Refuse.class);
    }

    @Test
    void nameNoServerAcceptsIsRefused() {
        String host = HandshakeCodec.encode("play.example.net", HandshakeSigner.sign(SECRET, "not a name", NOW));
        assertThat(GATE.check(host, NOW))
                .isEqualTo(new HandshakeGate.Result.Refuse("play.example.net", "not a valid player name: not a name"));
    }

    @Test
    void garbageAfterTheDelimiterIsRefusedWithoutAHost() {
        HandshakeGate.Result result = GATE.check("play.example.net" + HandshakeCodec.DELIMITER + "!!!", NOW);
        assertThat(result).isInstanceOf(HandshakeGate.Result.Refuse.class);
        assertThat(((HandshakeGate.Result.Refuse) result).realHost()).isNull();
    }
}
