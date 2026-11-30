package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

import net.minecraft.server.network.ServerGamePacketListenerImpl;
import net.minecraft.world.phys.Vec3;

/** What a client knows from the teleport packet it was sent: the mock player answers it. */
@Mixin(ServerGamePacketListenerImpl.class)
public interface ServerGamePacketListenerAccessor {
	@Accessor("awaitingPositionFromClient")
	Vec3 gametest$awaitingPosition();

	@Accessor("awaitingTeleport")
	int gametest$awaitingTeleport();
}
