package dev.azaleajs.handshake;

import java.time.Duration;
import java.util.Objects;
import java.util.regex.Pattern;

/**
 * What a server or proxy does with the address a connection sent in its handshake: no token, a token that admits a bot,
 * or a token it refuses. The plugins and the mod share it, so they decide the same way.
 */
public final class HandshakeGate {

    /** The names a verified bot may log in with: what the vanilla client and server accept as a player name. */
    private static final Pattern PLAYER_NAME = Pattern.compile("[A-Za-z0-9_]{1,16}");

    private final HandshakeSecret secret;
    private final Duration maxAge;

    public HandshakeGate(HandshakeSecret secret, Duration maxAge) {
        this.secret = Objects.requireNonNull(secret, "secret");
        this.maxAge = Objects.requireNonNull(maxAge, "maxAge");
    }

    public Duration maxAge() {
        return maxAge;
    }

    /** The outcome for one handshake address. */
    public sealed interface Result {
        /** No token: an ordinary connection. */
        record Plain() implements Result {}

        /** A valid token: the bot may log in as {@code username} in offline mode. */
        record Admit(String realHost, String username) implements Result {}

        /** A token that does not verify; {@code realHost} is null when the token could not even be parsed. */
        record Refuse(String realHost, String reason) implements Result {}
    }

    public Result check(String virtualHost, long nowMillis) {
        HandshakeCodec.Parsed parsed = HandshakeCodec.parse(virtualHost);
        if (parsed instanceof HandshakeCodec.Parsed.Plain) {
            return new Result.Plain();
        }
        if (parsed instanceof HandshakeCodec.Parsed.Malformed malformed) {
            return new Result.Refuse(null, malformed.reason());
        }
        HandshakeCodec.Parsed.Bot bot = (HandshakeCodec.Parsed.Bot) parsed;
        HandshakeVerifier.Verdict verdict = HandshakeVerifier.verify(secret, bot.token(), nowMillis, maxAge);
        if (verdict instanceof HandshakeVerifier.Verdict.Reject reject) {
            return new Result.Refuse(bot.realHost(), reject.reason());
        }
        String username = ((HandshakeVerifier.Verdict.Accept) verdict).username();
        if (!PLAYER_NAME.matcher(username).matches()) {
            return new Result.Refuse(bot.realHost(), "not a valid player name: " + username);
        }
        return new Result.Admit(bot.realHost(), username);
    }

    /** {@link #check(String, long)} now. */
    public Result check(String virtualHost) {
        return check(virtualHost, System.currentTimeMillis());
    }
}
