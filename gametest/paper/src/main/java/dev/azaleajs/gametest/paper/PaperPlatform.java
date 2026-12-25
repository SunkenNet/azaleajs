package dev.azaleajs.gametest.paper;

import java.lang.invoke.MethodHandle;
import java.lang.invoke.MethodHandles;
import java.lang.invoke.MethodType;
import java.lang.invoke.VarHandle;
import java.lang.reflect.Field;
import java.util.Collection;
import java.util.Collections;
import java.util.IdentityHashMap;
import java.util.List;
import java.util.Optional;
import java.util.Queue;
import java.util.Set;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;
import java.util.function.LongPredicate;

import com.mojang.authlib.GameProfile;

import ca.spottedleaf.moonrise.common.util.SimpleThreadUnsafeRandom;
import ca.spottedleaf.moonrise.common.util.ThreadUnsafeRandom;
import ca.spottedleaf.moonrise.patches.chunk_system.player.RegionizedPlayerChunkLoader;
import ca.spottedleaf.moonrise.patches.chunk_system.scheduling.ChunkHolderManager;
import ca.spottedleaf.moonrise.patches.starlight.light.StarLightInterface;
import ca.spottedleaf.moonrise.patches.starlight.light.StarLightLightingProvider;
import io.papermc.paper.brigadier.NullCommandSender;
import io.papermc.paper.util.KeepAlive;
import it.unimi.dsi.fastutil.longs.Long2ObjectMap;

import org.bukkit.command.CommandSender;

import net.minecraft.commands.CommandSource;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.network.chat.Component;
import net.minecraft.network.chat.FormattedText;
import net.minecraft.network.chat.contents.TranslatableContents;
import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ClientInformation;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.level.ServerPlayer;
import net.minecraft.server.level.Ticket;
import net.minecraft.server.level.TicketType;
import net.minecraft.server.network.ServerCommonPacketListenerImpl;
import net.minecraft.server.network.ServerGamePacketListenerImpl;
import net.minecraft.server.players.SleepStatus;
import net.minecraft.util.thread.BlockableEventLoop;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.levelgen.MarsagliaPolarGaussian;
import net.minecraft.world.level.Level;
import net.minecraft.world.level.saveddata.maps.MapIndex;
import net.minecraft.world.phys.Vec3;

import dev.azaleajs.gametest.Platform;

/**
 * Paper's private state through reflection (it runs Mojang's names, so the names are vanilla's), the classes it overrides
 * ({@link MockServerPlayer}), and the parts Paper does its own way: Moonrise's chunk system holds the tickets, Starlight
 * does the light, a listener keeps every keep-alive it sent until it is answered, and its entities and random ticks draw
 * from randoms of their own.
 */
final class PaperPlatform implements Platform {
	/**
	 * The server's fields and methods, looked up on first use: the plugin's bootstrapper installs this platform before
	 * Minecraft's own bootstrap, when these classes must not load yet.
	 */
	private static final class Fields {
		/**
		 * The tickets {@code clearForeign} removes: vanilla's own types, the ones vanilla's {@code TicketStorage} holds, and
		 * the player chunk loader's, which stand in for vanilla's player tickets. Its delayed ticket holds a player's chunks,
		 * ticking, for {@code delay-chunk-unloads-by} after the player left. The chunk system's other tickets (loads in
		 * flight, unload cooldowns, light work) finish or expire by themselves. By identity: a ticket type is a record of its
		 * timeout and flags, and two types can be equal.
		 */
		private static final Set<TicketType> FOREIGN_TYPES = identitySet(TicketType.PLAYER_SPAWN, TicketType.SPAWN_SEARCH, TicketType.DRAGON,
				TicketType.PLAYER_LOADING, TicketType.PLAYER_SIMULATION, TicketType.PORTAL, TicketType.ENDER_PEARL, TicketType.POST_TELEPORT,
				TicketType.PLUGIN, TicketType.PLUGIN_TICKET, RegionizedPlayerChunkLoader.PLAYER_TICKET, RegionizedPlayerChunkLoader.PLAYER_TICKET_DELAYED);

		private static Set<TicketType> identitySet(TicketType... types) {
			Set<TicketType> set = Collections.newSetFromMap(new IdentityHashMap<>());
			set.addAll(List.of(types));
			return Collections.unmodifiableSet(set);
		}

		private static final VarHandle ENTITY_COUNTER;
		private static final VarHandle RAND_VALUE;
		private static final VarHandle SIMPLE_RANDOM;
		private static final VarHandle RANDOM_VALUE;
		private static final VarHandle RANDOM_GAUSSIAN;
		private static final VarHandle LAST_MAP_ID;
		private static final VarHandle SLEEP_STATUS;
		private static final VarHandle PENDING_RUNNABLES;
		private static final MethodHandle DO_RUN_TASK;
		private static final VarHandle AWAITING_POSITION;
		private static final VarHandle AWAITING_TELEPORT;
		private static final VarHandle KEEP_ALIVE;
		private static final Field PLAYER_COMMAND_ID;
		private static final MethodHandle DECOMPOSE;
		private static final VarHandle DECOMPOSED_PARTS;

		static {
			try {
				ENTITY_COUNTER = field(ServerLevel.class, "ENTITY_COUNTER", AtomicInteger.class, true);
				RAND_VALUE = field(Level.class, "randValue", int.class, false);
				SIMPLE_RANDOM = field(ServerLevel.class, "simpleRandom", SimpleThreadUnsafeRandom.class, false);
				RANDOM_VALUE = field(ThreadUnsafeRandom.class, "value", long.class, false);
				RANDOM_GAUSSIAN = field(ThreadUnsafeRandom.class, "gaussianSource", MarsagliaPolarGaussian.class, false);
				LAST_MAP_ID = field(MapIndex.class, "lastMapId", int.class, false);
				SLEEP_STATUS = field(ServerLevel.class, "sleepStatus", SleepStatus.class, false);
				PENDING_RUNNABLES = field(BlockableEventLoop.class, "pendingRunnables", Queue.class, false);
				DO_RUN_TASK = MethodHandles.privateLookupIn(BlockableEventLoop.class, MethodHandles.lookup())
						.findVirtual(BlockableEventLoop.class, "doRunTask", MethodType.methodType(void.class, Runnable.class));
				AWAITING_POSITION = field(ServerGamePacketListenerImpl.class, "awaitingPositionFromClient", Vec3.class, false);
				AWAITING_TELEPORT = field(ServerGamePacketListenerImpl.class, "awaitingTeleport", int.class, false);
				KEEP_ALIVE = field(ServerCommonPacketListenerImpl.class, "keepAlive", KeepAlive.class, false);
				// A final field: a VarHandle cannot write it, Field.set can.
				PLAYER_COMMAND_ID = ServerboundPlayerCommandPacket.class.getDeclaredField("id");
				PLAYER_COMMAND_ID.setAccessible(true);
				MethodHandles.Lookup translatable = MethodHandles.privateLookupIn(TranslatableContents.class, MethodHandles.lookup());
				DECOMPOSE = translatable.findVirtual(TranslatableContents.class, "decompose", MethodType.methodType(void.class));
				DECOMPOSED_PARTS = translatable.findVarHandle(TranslatableContents.class, "decomposedParts", List.class);
			} catch (ReflectiveOperationException e) {
				throw new ExceptionInInitializerError(e);
			}
		}

		private static VarHandle field(Class<?> owner, String name, Class<?> type, boolean isStatic) throws ReflectiveOperationException {
			MethodHandles.Lookup lookup = MethodHandles.privateLookupIn(owner, MethodHandles.lookup());
			return isStatic ? lookup.findStaticVarHandle(owner, name, type) : lookup.findVarHandle(owner, name, type);
		}
	}

	@Override
	public String side() {
		return "paper";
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

			@Override
			public CommandSender getBukkitSender(CommandSourceStack stack) {
				return NullCommandSender.INSTANCE;
			}
		};
	}

	/**
	 * Paper's {@code TranslatableContents.visit} stops after 32 parts and writes {@code ...} (a guard against messages
	 * that nest without end): a {@code data get} of a block entity or an entity is cut off. The client is sent the whole
	 * component, so the trace records the whole text, as {@code getString} does on vanilla: contents, then siblings, a
	 * translation as its parts.
	 */
	@Override
	public String text(Component message) {
		StringBuilder out = new StringBuilder();
		append(message, out);
		return out.toString();
	}

	@SuppressWarnings("unchecked")
	private static void append(FormattedText text, StringBuilder out) {
		FormattedText.ContentConsumer<Object> collect = part -> {
			out.append(part);
			return Optional.empty();
		};
		if (!(text instanceof Component component)) {
			text.visitUnbounded(collect);
			return;
		}

		if (component.getContents() instanceof TranslatableContents translatable) {
			try {
				Fields.DECOMPOSE.invoke(translatable);
			} catch (Throwable e) {
				throw new IllegalStateException(e);
			}

			for (FormattedText part : (List<FormattedText>) Fields.DECOMPOSED_PARTS.get(translatable)) {
				append(part, out);
			}
		} else {
			component.getContents().visitUnbounded(collect);
		}

		for (Component sibling : component.getSiblings()) {
			append(sibling, out);
		}
	}

	@Override
	public AtomicInteger entityCounter() {
		return (AtomicInteger) Fields.ENTITY_COUNTER.get();
	}

	@Override
	public void setRandValue(ServerLevel level, int value) {
		Fields.RAND_VALUE.set((Level) level, value);
	}

	/**
	 * Two randoms Paper added that a case draws from. Every entity's random is {@code Entity.SHARED_RANDOM}, one for the
	 * process, seeded from {@code generateUniqueSeed} when the class loads and locked against {@code setSeed}: an entity's
	 * UUID and every draw it makes would differ run to run. It is seeded here past the lock, the way {@code setSeed} does.
	 * The level's {@code simpleRandom}, which Paper's random ticks draw from, is seeded too; Paper ticks chunks in the
	 * order the chunk system made them entity ticking, so a case whose natural random ticks span chunks still varies.
	 */
	@Override
	public void pinExtra(ServerLevel level, long seed) {
		ThreadUnsafeRandom shared = (ThreadUnsafeRandom) Entity.SHARED_RANDOM;
		synchronized (shared) {
			Fields.RANDOM_VALUE.set(shared, (seed ^ 0x5DEECE66DL) & (1L << 48) - 1);
			((MarsagliaPolarGaussian) Fields.RANDOM_GAUSSIAN.get(shared)).reset();
		}

		((SimpleThreadUnsafeRandom) Fields.SIMPLE_RANDOM.get(level)).setSeed(seed);
	}

	/** The mock's player, which records its system messages: Paper keeps the player object through a respawn. */
	@Override
	public ServerPlayer newPlayer(MinecraftServer server, ServerLevel level, GameProfile profile, ClientInformation information) {
		return new MockServerPlayer(server, level, profile, information);
	}

	/** No hook in {@code tickChunk} without bytecode: the case runs them at the start of its tick. */
	@Override
	public boolean forcedRandomTicksInChunkTick() {
		return false;
	}

	@Override
	public void setLastMapId(MinecraftServer server, int value) {
		Fields.LAST_MAP_ID.set(server.getDataStorage().computeIfAbsent(MapIndex.TYPE), value);
	}

	@Override
	public void clearSleepers(ServerLevel level) {
		((SleepStatus) Fields.SLEEP_STATUS.get(level)).update(List.of());
	}

	/**
	 * Starlight takes a light change straight into its queue ({@code checkBlock} on the thread that made it), and a queued
	 * chunk holds a light work ticket until its task has run: the light is settled when no level has either. Vanilla's
	 * dispatcher stage, which {@code boxChunks} waits out on Fabric, does not exist here.
	 */
	@Override
	public void settleLight(MinecraftServer server, ServerLevel caseLevel, List<ChunkPos> boxChunks) {
		for (ServerLevel level : server.getAllLevels()) {
			StarLightInterface light = ((StarLightLightingProvider) level.getChunkSource().getLightEngine()).starlight$getLightEngine();
			ChunkHolderManager tickets = level.moonrise$getChunkTaskScheduler().chunkHolderManager;
			server.managedBlock(() -> !light.hasUpdates() && !hasTicket(tickets, StarLightInterface.CHUNK_WORK_TICKET));
		}
	}

	private static boolean hasTicket(ChunkHolderManager manager, TicketType type) {
		for (Collection<Ticket> tickets : manager.getTicketsCopy().values()) {
			for (Ticket ticket : tickets) {
				if (ticket.getType() == type) {
					return true;
				}
			}
		}

		return false;
	}

	/**
	 * Paper's {@code TicketStorage.removeTicketIf} throws: Moonrise's chunk holder manager holds the tickets. A forced chunk
	 * is unforced through the level, so the saved forced set forgets it too, as vanilla's removal does.
	 *
	 * <p>Moonrise holds a chunk at its level for one more tick when a ticket goes: the removal leaves an {@code UNKNOWN}
	 * ticket that expires at the manager's next tick. The last case's chunks, released at its end, still hold theirs when
	 * the next case starts in the same server tick, and {@code clearForeign} blocks the server thread, so they would tick
	 * on through its wait. One tick of the manager here expires them; it only counts down timed tickets, and between cases
	 * the case's own are forced.
	 */
	@Override
	@SuppressWarnings({"rawtypes", "unchecked"})
	public void removeTickets(ServerLevel level, LongPredicate foreign) {
		ChunkHolderManager manager = level.moonrise$getChunkTaskScheduler().chunkHolderManager;
		for (Long2ObjectMap.Entry<Collection<Ticket>> entry : manager.getTicketsCopy().long2ObjectEntrySet()) {
			long pos = entry.getLongKey();
			if (!foreign.test(pos)) {
				continue;
			}

			for (Ticket ticket : entry.getValue()) {
				TicketType type = ticket.getType();
				if (type == TicketType.FORCED) {
					level.setChunkForced(ChunkPos.getX(pos), ChunkPos.getZ(pos), false);
				} else if (Fields.FOREIGN_TYPES.contains(type)) {
					manager.removeTicketAtLevel(type, pos, ticket.getTicketLevel(), ticket.moonrise$getIdentifier());
				}
			}
		}

		manager.tick();
	}

	@Override
	public String ticketsAt(ServerLevel level, ChunkPos chunk) {
		return level.moonrise$getChunkTaskScheduler().chunkHolderManager.getTicketDebugString(chunk.pack());
	}

	@Override
	@SuppressWarnings("unchecked")
	public boolean runServerTask(MinecraftServer server) {
		Runnable task = ((Queue<Runnable>) Fields.PENDING_RUNNABLES.get((BlockableEventLoop<?>) server)).poll();
		if (task == null) {
			return false;
		}

		try {
			Fields.DO_RUN_TASK.invoke((BlockableEventLoop<?>) server, task);
		} catch (RuntimeException | Error e) {
			throw e;
		} catch (Throwable e) {
			throw new IllegalStateException(e);
		}

		return true;
	}

	@Override
	public Vec3 awaitingPosition(ServerGamePacketListenerImpl listener) {
		return (Vec3) Fields.AWAITING_POSITION.get(listener);
	}

	@Override
	public int awaitingTeleport(ServerGamePacketListenerImpl listener) {
		return (int) Fields.AWAITING_TELEPORT.get(listener);
	}

	/** Paper keeps every challenge it sent until it is answered, and wants them answered oldest first. */
	@Override
	public boolean keepAlivePending(ServerCommonPacketListenerImpl listener) {
		return ((KeepAlive) Fields.KEEP_ALIVE.get(listener)).pendingKeepAlives.peek() != null;
	}

	@Override
	public long keepAliveChallenge(ServerCommonPacketListenerImpl listener) {
		KeepAlive.PendingKeepAlive oldest = ((KeepAlive) Fields.KEEP_ALIVE.get(listener)).pendingKeepAlives.peek();
		return oldest == null ? 0L : oldest.challengeId();
	}

	@Override
	public void setPlayerCommandId(ServerboundPlayerCommandPacket packet, int id) {
		try {
			Fields.PLAYER_COMMAND_ID.setInt(packet, id);
		} catch (IllegalAccessException e) {
			throw new IllegalStateException(e);
		}
	}
}
