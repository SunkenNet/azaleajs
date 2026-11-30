package dev.azaleajs.handshake.fabric.mixin;

import dev.azaleajs.handshake.HandshakeGate;
import dev.azaleajs.handshake.fabric.BotConnection;
import dev.azaleajs.handshake.fabric.HandshakeMod;
import net.minecraft.network.Connection;
import net.minecraft.network.protocol.handshake.ClientIntentionPacket;
import net.minecraft.server.network.ServerHandshakePacketListenerImpl;
import org.spongepowered.asm.mixin.Final;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Shadow;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.ModifyVariable;

/** Checks the token in the handshake, marks the connection when it admits a bot, and cuts it off the host. */
@Mixin(ServerHandshakePacketListenerImpl.class)
public class ServerHandshakePacketListenerImplMixin {

    @Shadow
    @Final
    private Connection connection;

    @SuppressWarnings("deprecation") // The record's canonical constructor, the one the packet codec uses too.
    @ModifyVariable(method = "handleIntention", at = @At("HEAD"), argsOnly = true)
    private ClientIntentionPacket azaleajs$checkToken(ClientIntentionPacket packet) {
        HandshakeGate gate = HandshakeMod.gate();
        if (gate == null) {
            return packet;
        }
        HandshakeGate.Result result = gate.check(packet.hostName());
        String realHost = null;
        if (result instanceof HandshakeGate.Result.Admit admit) {
            ((BotConnection) connection).azaleajs$admitBot(admit.username());
            realHost = admit.realHost();
        } else if (result instanceof HandshakeGate.Result.Refuse refuse) {
            HandshakeMod.LOG.warn("Refused the handshake token from {}: {}", connection.getRemoteAddress(), refuse.reason());
            realHost = refuse.realHost();
        }
        if (realHost == null) {
            return packet;
        }
        return new ClientIntentionPacket(packet.protocolVersion(), realHost, packet.port(), packet.intention());
    }
}
