package dev.azaleajs.gametest.fabric;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;
import java.util.function.LongPredicate;

import net.minecraft.commands.CommandSource;
import net.minecraft.network.chat.Component;
import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.level.ThreadedLevelLightEngine;
import net.minecraft.server.network.ServerCommonPacketListenerImpl;
import net.minecraft.server.network.ServerGamePacketListenerImpl;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.TicketStorage;
import net.minecraft.world.level.saveddata.maps.MapIndex;
import net.minecraft.world.phys.Vec3;

import dev.azaleajs.gametest.Platform;
import dev.azaleajs.gametest.fabric.mixin.BlockableEventLoopAccessor;
import dev.azaleajs.gametest.fabric.mixin.LevelAccessor;
import dev.azaleajs.gametest.fabric.mixin.MapIndexAccessor;
import dev.azaleajs.gametest.fabric.mixin.ServerCommonPacketListenerAccessor;
import dev.azaleajs.gametest.fabric.mixin.ServerGamePacketListenerAccessor;
import dev.azaleajs.gametest.fabric.mixin.ServerLevelAccessor;
import dev.azaleajs.gametest.fabric.mixin.ServerboundPlayerCommandPacketAccessor;
import dev.azaleajs.gametest.fabric.mixin.ThreadedLevelLightEngineAccessor;

/** Vanilla's private state through the mixin accessors. */
final class FabricPlatform implements Platform {
	@Override
	public String side() {
		return "vanilla";
	}

	@Override
	public CommandSource commandSource(Consumer<Component> sink) {
		return new CommandSource() {
			@Override
			public void sendSystemMessage(Component message) {
				sink.accept(message);
			}

			@Override
			public boolean acceptsSuccess() {
				return true;
			}

			@Override
			public boolean acceptsFailure() {
				return true;
			}

			@Override
			public boolean shouldInformAdmins() {
				return false;
			}
		};
	}

	@Override
	public AtomicInteger entityCounter() {
		return ServerLevelAccessor.gametest$entityCounter();
	}

	@Override
	public void setRandValue(ServerLevel level, int value) {
		((LevelAccessor) level).gametest$setRandValue(value);
	}

	@Override
	public void setLastMapId(MinecraftServer server, int value) {
		((MapIndexAccessor) server.getDataStorage().computeIfAbsent(MapIndex.TYPE)).gametest$setLastMapId(value);
	}

	@Override
	public void clearSleepers(ServerLevel level) {
		((ServerLevelAccessor) level).gametest$sleepStatus().update(List.of());
	}

	@Override
	public void settleLight(MinecraftServer server, ServerLevel caseLevel, List<ChunkPos> boxChunks) {
		for (ServerLevel each : server.getAllLevels()) {
			ThreadedLevelLightEngine engine = each.getChunkSource().getLightEngine();
			ThreadedLevelLightEngineAccessor queue = (ThreadedLevelLightEngineAccessor) engine;
			// A light change reaches lightTasks through the chunk task dispatcher: a marker task behind it, per box chunk
			// (forced, so the dispatcher runs it), says the dispatcher has passed it. Other levels have no forced chunks.
			List<CompletableFuture<?>> passed = new ArrayList<>();
			if (each == caseLevel) {
				for (ChunkPos chunk : boxChunks) {
					passed.add(engine.waitForPendingTasks(chunk.x(), chunk.z()));
				}
			}
			server.managedBlock(() -> {
				engine.tryScheduleUpdate();
				return passed.stream().allMatch(CompletableFuture::isDone)
						&& !queue.gametest$scheduled().get() && queue.gametest$lightTasks().isEmpty() && !engine.hasLightWork();
			});
		}
	}

	@Override
	public void removeTickets(ServerLevel level, LongPredicate foreign) {
		level.getDataStorage().computeIfAbsent(TicketStorage.TYPE).removeTicketIf((ticket, pos) -> foreign.test(pos), null);
	}

	@Override
	public boolean runServerTask(MinecraftServer server) {
		BlockableEventLoopAccessor loop = (BlockableEventLoopAccessor) server;
		Runnable task = loop.gametest$pending().poll();
		if (task == null) {
			return false;
		}

		loop.gametest$doRunTask(task);
		return true;
	}

	@Override
	public Vec3 awaitingPosition(ServerGamePacketListenerImpl listener) {
		return ((ServerGamePacketListenerAccessor) listener).gametest$awaitingPosition();
	}

	@Override
	public int awaitingTeleport(ServerGamePacketListenerImpl listener) {
		return ((ServerGamePacketListenerAccessor) listener).gametest$awaitingTeleport();
	}

	@Override
	public boolean keepAlivePending(ServerCommonPacketListenerImpl listener) {
		return ((ServerCommonPacketListenerAccessor) listener).gametest$keepAlivePending();
	}

	@Override
	public long keepAliveChallenge(ServerCommonPacketListenerImpl listener) {
		return ((ServerCommonPacketListenerAccessor) listener).gametest$keepAliveChallenge();
	}

	@Override
	public void setPlayerCommandId(ServerboundPlayerCommandPacket packet, int id) {
		((ServerboundPlayerCommandPacketAccessor) packet).gametest$setId(id);
	}
}
