package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Mutable;
import org.spongepowered.asm.mixin.gen.Accessor;

import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;

/** {@code act id=<n>}: the packet's only public constructor takes an entity; a hostile client writes any id. */
@Mixin(ServerboundPlayerCommandPacket.class)
public interface ServerboundPlayerCommandPacketAccessor {
	@Mutable
	@Accessor("id")
	void gametest$setId(int id);
}
