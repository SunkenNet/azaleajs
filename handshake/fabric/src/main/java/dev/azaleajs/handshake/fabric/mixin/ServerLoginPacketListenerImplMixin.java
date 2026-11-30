package dev.azaleajs.handshake.fabric.mixin;

import com.llamalad7.mixinextras.injector.ModifyExpressionValue;
import dev.azaleajs.handshake.fabric.BotConnection;
import dev.azaleajs.handshake.fabric.HandshakeMod;
import net.minecraft.network.Connection;
import net.minecraft.server.network.ServerLoginPacketListenerImpl;
import org.jspecify.annotations.Nullable;
import org.spongepowered.asm.mixin.Final;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Shadow;
import org.spongepowered.asm.mixin.injection.At;

/**
 * Vanilla's {@code handleHello} sends the encryption request (Mojang login) when {@code server.usesAuthentication()},
 * else logs the player in with an offline profile. For the bot its handshake admitted, and only when the hello names
 * that bot, the check reads false: that one connection takes the offline branch.
 */
@Mixin(ServerLoginPacketListenerImpl.class)
public class ServerLoginPacketListenerImplMixin {

    @Shadow
    @Final
    private Connection connection;

    @Shadow
    private @Nullable String requestedUsername;

    @ModifyExpressionValue(
            method = "handleHello",
            at = @At(value = "INVOKE", target = "Lnet/minecraft/server/MinecraftServer;usesAuthentication()Z"))
    private boolean azaleajs$offlineForAdmittedBot(boolean usesAuthentication) {
        String admitted = ((BotConnection) connection).azaleajs$admittedBot();
        if (usesAuthentication && admitted != null && admitted.equals(requestedUsername)) {
            HandshakeMod.LOG.info("Admitting bot {} in offline mode.", admitted);
            return false;
        }
        return usesAuthentication;
    }
}
