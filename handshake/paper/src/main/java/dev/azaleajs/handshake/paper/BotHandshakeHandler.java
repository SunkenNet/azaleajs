package dev.azaleajs.handshake.paper;

import dev.azaleajs.handshake.HandshakeGate;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.ChannelInboundHandlerAdapter;
import org.slf4j.Logger;

/**
 * Sits in front of the server's packet handler on one connection until its login starts. It checks the token in the
 * handshake, cuts it off the host, and, when the token admits a bot and its hello names the same player, starts the
 * offline login instead of passing the hello on. Then it takes itself out of the pipeline.
 */
final class BotHandshakeHandler extends ChannelInboundHandlerAdapter {

    private final LoginBridge bridge;
    private final HandshakeGate gate;
    private final Logger log;
    private String admitted;

    BotHandshakeHandler(LoginBridge bridge, HandshakeGate gate, Logger log) {
        this.bridge = bridge;
        this.gate = gate;
        this.log = log;
    }

    @Override
    public void channelRead(ChannelHandlerContext ctx, Object msg) throws Exception {
        if (bridge.isIntention(msg)) {
            msg = intention(ctx, msg);
        } else if (bridge.isHello(msg)) {
            ctx.pipeline().remove(this);
            if (admitted != null && admitted.equals(bridge.helloName(msg))
                    && bridge.loginOffline(ctx.pipeline().get("packet_handler"), msg)) {
                return;
            }
        }
        super.channelRead(ctx, msg);
    }

    private Object intention(ChannelHandlerContext ctx, Object packet) {
        String host = bridge.hostName(packet);
        HandshakeGate.Result result = gate.check(host);
        if (result instanceof HandshakeGate.Result.Admit admit) {
            admitted = admit.username();
            return bridge.withHostName(packet, admit.realHost());
        }
        if (result instanceof HandshakeGate.Result.Refuse refuse) {
            log.warn("Refused the handshake token from {}: {}", ctx.channel().remoteAddress(), refuse.reason());
            ctx.pipeline().remove(this);
            return refuse.realHost() == null ? packet : bridge.withHostName(packet, refuse.realHost());
        }
        ctx.pipeline().remove(this);
        return packet;
    }
}
