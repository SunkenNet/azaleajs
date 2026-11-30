package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

import net.minecraft.server.network.ServerCommonPacketListenerImpl;

/** The keepalive a client answers: a mock answers it too, or a case longer than 15 s of wall time loses its player. */
@Mixin(ServerCommonPacketListenerImpl.class)
public interface ServerCommonPacketListenerAccessor {
	@Accessor("keepAlivePending")
	boolean gametest$keepAlivePending();

	@Accessor("keepAliveChallenge")
	long gametest$keepAliveChallenge();
}
