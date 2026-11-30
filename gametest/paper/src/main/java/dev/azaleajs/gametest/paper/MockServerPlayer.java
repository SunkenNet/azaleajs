package dev.azaleajs.gametest.paper;

import com.mojang.authlib.GameProfile;

import net.minecraft.network.chat.Component;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ClientInformation;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.level.ServerPlayer;

import dev.azaleajs.gametest.MockPlayers;

/** A mock's player: records every system message it is sent, as Fabric's {@code ServerPlayerMixin} does. */
final class MockServerPlayer extends ServerPlayer {
	MockServerPlayer(MinecraftServer server, ServerLevel level, GameProfile profile, ClientInformation information) {
		super(server, level, profile, information);
	}

	@Override
	public void sendSystemMessage(Component message, boolean overlay) {
		MockPlayers.tap(this, message, overlay);
		super.sendSystemMessage(message, overlay);
	}
}
