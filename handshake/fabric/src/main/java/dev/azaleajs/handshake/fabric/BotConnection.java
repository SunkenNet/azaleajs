package dev.azaleajs.handshake.fabric;

import org.jspecify.annotations.Nullable;

/** What {@code ConnectionMixin} adds to a connection: the bot its handshake token admitted, if any. */
public interface BotConnection {

    @Nullable String azaleajs$admittedBot();

    void azaleajs$admitBot(String username);
}
