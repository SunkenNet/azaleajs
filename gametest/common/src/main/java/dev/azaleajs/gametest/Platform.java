package dev.azaleajs.gametest;

import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;
import java.util.function.LongPredicate;

import com.mojang.authlib.GameProfile;

import net.minecraft.commands.CommandSource;
import net.minecraft.network.chat.Component;
import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ClientInformation;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.level.ServerPlayer;
import net.minecraft.server.network.ServerCommonPacketListenerImpl;
import net.minecraft.server.network.ServerGamePacketListenerImpl;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.phys.Vec3;

/**
 * What the shared runner needs from the server beyond its public API: private state, and the parts the loader's server
 * does its own way. Fabric reads vanilla's fields through mixin accessors ({@code gametest/fabric}); Paper reads its own
 * through reflection and has its own chunk system and light engine ({@code gametest/paper}). The loader installs one
 * before it registers a case.
 */
public interface Platform {
	/** The directory under the work dir that this loader's traces go to, and the prefix of its JUnit report. */
	String side();

	/**
	 * A command output that hands {@code sink} every message, success and failure alike, and informs no admin. Paper's
	 * {@code CommandSource} also names the Bukkit sender.
	 */
	CommandSource commandSource(Consumer<Component> sink);

	/**
	 * A mock's player. Fabric's is vanilla's, tapped by a mixin ({@link MockPlayers#tap}); a loader without mixins
	 * overrides {@code sendSystemMessage} in a subclass.
	 */
	default ServerPlayer newPlayer(MinecraftServer server, ServerLevel level, GameProfile profile, ClientInformation information) {
		return new ServerPlayer(server, level, profile, information);
	}

	/**
	 * Whether {@code ForcedRandomTicks.tickChunk} is called at the end of each chunk's {@code tickChunk} (Fabric's mixin).
	 * False: the case runs them at the start of each of its ticks ({@code ForcedRandomTicks.tickBoxes}).
	 */
	default boolean forcedRandomTicksInChunkTick() {
		return true;
	}

	/** What a trace records of a message: its text, every part of it. */
	default String text(Component message) {
		return message.getString();
	}

	/** {@code ServerLevel.ENTITY_COUNTER}: the process-wide entity id counter. */
	AtomicInteger entityCounter();

	/** {@code Level.randValue}: the random tick position LCG. */
	void setRandValue(ServerLevel level, int value);

	/**
	 * The pins this loader's server needs beyond vanilla's ({@link Pins#apply}): a random a loader's server added that a
	 * case draws from. Vanilla has none.
	 */
	default void pinExtra(ServerLevel level, long seed) {
	}

	/** {@code MapIndex.lastMapId} of the server's map index. */
	void setLastMapId(MinecraftServer server, int value);

	/** {@code ServerLevel.sleepStatus} emptied: the sleepers counted when the last case's players left. */
	void clearSleepers(ServerLevel level);

	/**
	 * Blocks the server thread until no level has light work queued or running, and the light changes of {@code boxChunks}
	 * in {@code caseLevel} have reached the engine ({@code CaseFunction.Run.settleLight}).
	 */
	void settleLight(MinecraftServer server, ServerLevel caseLevel, List<ChunkPos> boxChunks);

	/**
	 * Removes every ticket of {@code level} at a chunk {@code foreign} accepts (a packed {@link ChunkPos}): what earlier
	 * cases left ({@code CaseRunner.clearForeign}).
	 */
	void removeTickets(ServerLevel level, LongPredicate foreign);

	/** The tickets at {@code chunk}, for a warning: empty if the loader cannot say. */
	default String ticketsAt(ServerLevel level, ChunkPos chunk) {
		return "";
	}

	/** One task of the server's own queue (not the levels' chunk tasks), run as a blocked server runs it. False if none. */
	boolean runServerTask(MinecraftServer server);

	/** {@code ServerGamePacketListenerImpl.awaitingPositionFromClient}: where the last teleport sent the client, or null. */
	Vec3 awaitingPosition(ServerGamePacketListenerImpl listener);

	/** {@code ServerGamePacketListenerImpl.awaitingTeleport}: the id of the last teleport sent. */
	int awaitingTeleport(ServerGamePacketListenerImpl listener);

	/** {@code ServerCommonPacketListenerImpl.keepAlivePending}. */
	boolean keepAlivePending(ServerCommonPacketListenerImpl listener);

	/** {@code ServerCommonPacketListenerImpl.keepAliveChallenge}. */
	long keepAliveChallenge(ServerCommonPacketListenerImpl listener);

	/** {@code ServerboundPlayerCommandPacket.id}, which its only public constructor takes from an entity. */
	void setPlayerCommandId(ServerboundPlayerCommandPacket packet, int id);

	/** The one the loader installed. */
	static Platform get() {
		Platform platform = Installed.platform;
		if (platform == null) {
			throw new IllegalStateException("no platform installed");
		}

		return platform;
	}

	static void install(Platform platform) {
		Installed.platform = platform;
	}

	final class Installed {
		private static volatile Platform platform;

		private Installed() {
		}
	}
}
