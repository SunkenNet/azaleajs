package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

import net.minecraft.network.chat.Component;
import net.minecraft.server.level.ServerPlayer;

import dev.azaleajs.gametest.MockPlayers;

/** A mixin, not a subclass of the mock: {@code PlayerList.respawn} replaces the player object. */
@Mixin(ServerPlayer.class)
public class ServerPlayerMixin {
	@Inject(method = "sendSystemMessage(Lnet/minecraft/network/chat/Component;Z)V", at = @At("HEAD"))
	private void gametest$tapSystemMessage(Component message, boolean overlay, CallbackInfo info) {
		MockPlayers.tap((ServerPlayer) (Object) this, message, overlay);
	}
}
