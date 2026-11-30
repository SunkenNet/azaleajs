package dev.azaleajs.handshake.fabric.mixin;

import dev.azaleajs.handshake.fabric.BotConnection;
import net.minecraft.network.Connection;
import org.jspecify.annotations.Nullable;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Unique;

@Mixin(Connection.class)
public class ConnectionMixin implements BotConnection {

    @Unique
    private volatile @Nullable String azaleajs$admittedBot;

    @Override
    public @Nullable String azaleajs$admittedBot() {
        return azaleajs$admittedBot;
    }

    @Override
    public void azaleajs$admitBot(String username) {
        azaleajs$admittedBot = username;
    }
}
