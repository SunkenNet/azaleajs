package dev.azaleajs.gametest;

import java.time.Instant;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.BitSet;
import java.util.EnumSet;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Optional;
import java.util.OptionalInt;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.locks.LockSupport;
import java.util.function.Consumer;
import java.util.function.Supplier;
import java.util.zip.CRC32;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import com.mojang.authlib.GameProfile;
import com.mojang.brigadier.StringReader;
import com.mojang.brigadier.exceptions.CommandSyntaxException;

import io.netty.buffer.ByteBuf;
import io.netty.buffer.Unpooled;
import io.netty.channel.ChannelInitializer;
import io.netty.channel.embedded.EmbeddedChannel;
import io.netty.util.ReferenceCountUtil;
import it.unimi.dsi.fastutil.ints.Int2ObjectArrayMap;
import it.unimi.dsi.fastutil.ints.Int2ObjectMap;

import net.minecraft.commands.CommandBuildContext;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.commands.arguments.EntityArgument;
import net.minecraft.commands.arguments.item.ItemArgument;
import net.minecraft.commands.arguments.item.ItemInput;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Direction;
import net.minecraft.core.Holder;
import net.minecraft.core.PositionAndRotation;
import net.minecraft.core.Vec3i;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.network.Connection;
import net.minecraft.network.DisconnectionDetails;
import net.minecraft.network.HashedPatchMap;
import net.minecraft.network.HashedStack;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.network.UnconfiguredPipelineHandler;
import net.minecraft.network.VarInt;
import net.minecraft.network.chat.Component;
import net.minecraft.network.chat.LastSeenMessages;
import net.minecraft.network.protocol.Packet;
import net.minecraft.network.protocol.PacketFlow;
import net.minecraft.network.ProtocolInfo;
import net.minecraft.network.protocol.common.custom.BrandPayload;
import net.minecraft.network.protocol.common.ServerboundClientInformationPacket;
import net.minecraft.network.protocol.common.ServerboundCustomPayloadPacket;
import net.minecraft.network.protocol.common.ServerboundKeepAlivePacket;
import net.minecraft.network.protocol.common.ServerboundPongPacket;
import net.minecraft.network.protocol.common.ServerboundResourcePackPacket;
import net.minecraft.network.protocol.cookie.ServerboundCookieResponsePacket;
import net.minecraft.network.protocol.game.GameProtocols;
import net.minecraft.network.protocol.game.ServerGamePacketListener;
import net.minecraft.network.protocol.game.ServerboundAcceptTeleportationPacket;
import net.minecraft.network.protocol.game.ServerboundAttackPacket;
import net.minecraft.network.protocol.game.ServerboundBlockEntityTagQueryPacket;
import net.minecraft.network.protocol.game.ServerboundChangeDifficultyPacket;
import net.minecraft.network.protocol.game.ServerboundChangeGameModePacket;
import net.minecraft.network.protocol.game.ServerboundChatCommandPacket;
import net.minecraft.network.protocol.game.ServerboundChatPacket;
import net.minecraft.network.protocol.game.ServerboundChunkBatchReceivedPacket;
import net.minecraft.network.protocol.game.ServerboundClientCommandPacket;
import net.minecraft.network.protocol.game.ServerboundClientTickEndPacket;
import net.minecraft.network.protocol.game.ServerboundCommandSuggestionPacket;
import net.minecraft.network.protocol.game.ServerboundContainerButtonClickPacket;
import net.minecraft.network.protocol.game.ServerboundContainerClickPacket;
import net.minecraft.network.protocol.game.ServerboundContainerClosePacket;
import net.minecraft.network.protocol.game.ServerboundContainerSlotStateChangedPacket;
import net.minecraft.network.protocol.game.ServerboundEditBookPacket;
import net.minecraft.network.protocol.game.ServerboundEntityTagQueryPacket;
import net.minecraft.network.protocol.game.ServerboundInteractPacket;
import net.minecraft.network.protocol.game.ServerboundJigsawGeneratePacket;
import net.minecraft.network.protocol.game.ServerboundLockDifficultyPacket;
import net.minecraft.network.protocol.game.ServerboundMovePlayerPacket;
import net.minecraft.network.protocol.game.ServerboundMoveVehiclePacket;
import net.minecraft.network.protocol.game.ServerboundPaddleBoatPacket;
import net.minecraft.network.protocol.game.ServerboundPickItemFromBlockPacket;
import net.minecraft.network.protocol.game.ServerboundPickItemFromEntityPacket;
import net.minecraft.network.protocol.game.ServerboundPlaceRecipePacket;
import net.minecraft.network.protocol.game.ServerboundPlayerAbilitiesPacket;
import net.minecraft.network.protocol.game.ServerboundPlayerActionPacket;
import net.minecraft.network.protocol.game.ServerboundPlayerCommandPacket;
import net.minecraft.network.protocol.game.ServerboundPlayerInputPacket;
import net.minecraft.network.protocol.game.ServerboundPlayerLoadedPacket;
import net.minecraft.network.protocol.game.ServerboundPunchPacket;
import net.minecraft.network.protocol.game.ServerboundRecipeBookChangeSettingsPacket;
import net.minecraft.network.protocol.game.ServerboundRecipeBookSeenRecipePacket;
import net.minecraft.network.protocol.game.ServerboundRenameItemPacket;
import net.minecraft.network.protocol.game.ServerboundSeenAdvancementsPacket;
import net.minecraft.network.protocol.game.ServerboundSelectBundleItemPacket;
import net.minecraft.network.protocol.game.ServerboundSelectTradePacket;
import net.minecraft.network.protocol.game.ServerboundSetBeaconPacket;
import net.minecraft.network.protocol.game.ServerboundSetCarriedItemPacket;
import net.minecraft.network.protocol.game.ServerboundSetCommandBlockPacket;
import net.minecraft.network.protocol.game.ServerboundSetCommandMinecartPacket;
import net.minecraft.network.protocol.game.ServerboundSetCreativeModeSlotPacket;
import net.minecraft.network.protocol.game.ServerboundSetGameRulePacket;
import net.minecraft.network.protocol.game.ServerboundSetJigsawBlockPacket;
import net.minecraft.network.protocol.game.ServerboundSetStructureBlockPacket;
import net.minecraft.network.protocol.game.ServerboundSetTestBlockPacket;
import net.minecraft.network.protocol.game.ServerboundSignUpdatePacket;
import net.minecraft.network.protocol.game.ServerboundSpectatorActionPacket;
import net.minecraft.network.protocol.game.ServerboundTeleportToEntityPacket;
import net.minecraft.network.protocol.game.ServerboundTestInstanceBlockActionPacket;
import net.minecraft.network.protocol.game.ServerboundUseItemOnPacket;
import net.minecraft.network.protocol.game.ServerboundUseItemPacket;
import net.minecraft.network.protocol.ping.ServerboundPingRequestPacket;
import net.minecraft.resources.Identifier;
import net.minecraft.resources.ResourceKey;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ClientInformation;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.level.ServerPlayer;
import net.minecraft.server.network.CommonListenerCookie;
import net.minecraft.server.network.ServerGamePacketListenerImpl;
import net.minecraft.server.level.ParticleStatus;
import net.minecraft.world.Difficulty;
import net.minecraft.world.InteractionHand;
import net.minecraft.world.effect.MobEffect;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.entity.HumanoidArm;
import net.minecraft.world.entity.player.Abilities;
import net.minecraft.world.entity.player.ChatVisiblity;
import net.minecraft.world.entity.player.Input;
import net.minecraft.world.inventory.AbstractContainerMenu;
import net.minecraft.world.inventory.ContainerInput;
import net.minecraft.world.inventory.RecipeBookType;
import net.minecraft.world.item.Item;
import net.minecraft.world.item.ItemStack;
import net.minecraft.world.item.crafting.display.RecipeDisplayId;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.GameType;
import net.minecraft.world.level.block.Mirror;
import net.minecraft.world.level.block.Rotation;
import net.minecraft.world.level.block.entity.CommandBlockEntity;
import net.minecraft.world.level.block.entity.JigsawBlockEntity;
import net.minecraft.world.level.block.entity.SignTextSlot;
import net.minecraft.world.level.block.entity.StructureBlockEntity;
import net.minecraft.world.level.block.state.properties.StructureMode;
import net.minecraft.world.level.block.state.properties.TestBlockMode;
import net.minecraft.world.phys.BlockHitResult;
import net.minecraft.world.phys.Vec3;

/**
 * The mock players of one case. Each is {@code GameTestHelper.makeMockServerPlayerInLevel}'s: a real {@code ServerPlayer}
 * through {@code placeNewPlayer} on an {@code EmbeddedChannel}, except that it is ticked and its channel has the pipeline
 * {@code ServerConnectionListener} gives a client's: every packet is encoded, bundles unpacked and frames length-prefixed,
 * and {@link #packets} lists the frames (id, length, CRC-32) for the case's {@code .packets} file.
 *
 * <p>A {@code player} line builds the packet a client would send, encodes it with the serverbound game protocol and writes
 * the frame into the channel's inbound side, on an IO thread of its own: the channel's frame decoder, packet decoder and
 * {@code Connection} take it as they take a real client's, the handlers that run on the netty thread run there, and the
 * others are queued to the {@code PacketProcessor}. The Server thread waits for the IO thread, then drains the processor
 * and the server's task queue, so the handler has run before the case's next line. The grammar is in
 * gametest/README.md.
 */
public final class MockPlayers {
	private static final Logger LOGGER = LoggerFactory.getLogger(MockPlayers.class);
	private static final long UUID_HIGH = 0x6774_0000_0000_0000L;
	/** How long one line may wait for the IO thread: a bound, not a timing. */
	private static final long WAIT_NANOS = 5_000_000_000L;
	/**
	 * The client's side of {@code GameProtocols.Context}: a hostile client encodes what it likes; the server's decoder,
	 * bound to the player, decides (a creative slot from a survival player is skipped there).
	 */
	private static final GameProtocols.Context CLIENT = new GameProtocols.Context() {
		@Override
		public boolean hasInfiniteMaterials() {
			return true;
		}

		@Override
		public boolean canUseCommandBlocks() {
			return true;
		}
	};
	/** The verbs that read {@code key=value} words and the flag words: the rest take their text as it is. */
	private static final Set<String> OPTION_VERBS = Set.of("use", "useitem", "release", "drop", "dropall", "swap", "stab", "mine", "stopmine",
			"abortmine", "attack", "interact", "interactsneak", "pickentity", "spectate", "act", "click", "button", "close", "slotstate", "recipe",
			"move", "air", "look", "status", "settings", "chat");
	private static final Set<String> FLAGS = Set.of("inside", "norot", "collide");
	/** The verbs the library had before they went over the wire: a disconnect they cause is in the packets only. */
	private static final Set<String> FIRST_VERBS = Set.of("leave", "move", "air", "look", "use", "useitem", "release", "drop", "dropall",
			"swap", "stab", "mine", "stopmine", "abortmine", "select", "attack", "interact", "interactsneak", "vehicle", "fly", "recipe", "slotstate",
			"bundle", "spectate", "input", "act", "click", "button", "close", "rename", "trade", "beacon", "sign", "book", "respawn", "command",
			"pick", "pickentity", "paddle");
	/** The netty thread of every mock channel: one, like a client's connection's. */
	private static final Thread[] IO_THREAD = new Thread[1];
	private static final ExecutorService IO = Executors.newSingleThreadExecutor(task -> {
		Thread thread = new Thread(task, "Netty Mock IO");
		thread.setDaemon(true);
		IO_THREAD[0] = thread;
		return thread;
	});
	private static volatile MockPlayers active;

	private final MinecraftServer server;
	private final ServerLevel level;
	private final BlockPos origin;
	private final int slot;
	private final Consumer<String> record;
	private final Supplier<CommandSourceStack> source;
	private final ProtocolInfo<ServerGamePacketListener> protocol;
	private final Map<String, Mock> mocks = new LinkedHashMap<>();
	/** What each named mock withholds, set before or after its join. */
	private final Map<String, EnumSet<Hold>> holds = new HashMap<>();
	private int joined;
	private int sequence;
	/** What the mocks received, frame by frame, each mock's block once it left: {@code <name> <id> <length> <crc32>}. */
	private final List<String> packets = new ArrayList<>();

	/** An answer the mock gives unasked unless a case holds it. */
	private enum Hold {
		TELEPORT,
		KEEPALIVE,
		LOADED,
		TICKEND
	}

	private static final class Mock {
		ServerGamePacketListenerImpl listener;
		final EmbeddedChannel channel;
		final Connection connection;
		final ByteBuf received;
		final List<String> frames;
		final EnumSet<Hold> holds;
		/** The last chat time stamp sent, in milliseconds from the epoch: rising, as a client's clock. */
		long chatTime;

		Mock(EmbeddedChannel channel, Connection connection, ByteBuf received, List<String> frames, EnumSet<Hold> holds) {
			this.channel = channel;
			this.connection = connection;
			this.received = received;
			this.frames = frames;
			this.holds = holds;
		}

		ServerPlayer player() {
			return listener.player;
		}
	}

	/** Thrown by a malformed line. Becomes a {@code ! player} record: the case is wrong, on both servers alike. */
	private static final class BadLine extends RuntimeException {
		BadLine(String message) {
			super(message, null, false, false);
		}
	}

	/** A line's words after the verb: the positional ones, and the {@code key=value} and flag words of an option verb. */
	private static final class Words {
		final String[] w;
		final Map<String, String> options = new LinkedHashMap<>();
		final Set<String> flags = new HashSet<>();

		Words(String rest, boolean options) {
			String[] all = rest.isEmpty() ? new String[0] : rest.split(" +");
			if (!options) {
				w = all;
				return;
			}

			List<String> positional = new ArrayList<>();
			for (String word : all) {
				int eq = word.indexOf('=');
				if (FLAGS.contains(word)) {
					flags.add(word);
				} else if (eq > 0 && word.substring(0, eq).chars().allMatch(c -> c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
						&& Character.isLetter(word.charAt(0))) {
					this.options.put(word.substring(0, eq), word.substring(eq + 1));
				} else {
					positional.add(word);
				}
			}

			w = positional.toArray(String[]::new);
		}

		boolean any() {
			return !options.isEmpty() || !flags.isEmpty();
		}

		String get(String key) {
			return options.get(key);
		}

		int intOr(String key, int fallback) {
			String value = options.get(key);
			return value == null ? fallback : Integer.parseInt(value);
		}
	}

	MockPlayers(MinecraftServer server, ServerLevel level, BlockPos origin, int slot, Consumer<String> record, Supplier<CommandSourceStack> source) {
		this.server = server;
		this.level = level;
		this.origin = origin;
		this.slot = slot;
		this.record = record;
		this.source = source;
		this.protocol = GameProtocols.SERVERBOUND_TEMPLATE.bind(RegistryFriendlyByteBuf.decorator(server.registryAccess()), CLIENT);
		active = this;
	}

	/** From Fabric's {@code ServerPlayerMixin} and Paper's agent: a system message sent to anyone, recorded if it is to a mock of the running case. */
	public static void tap(ServerPlayer player, Component message, boolean overlay) {
		MockPlayers running = active;
		if (running != null && running.mocks.containsKey(player.getGameProfile().name())) {
			running.record.accept((overlay ? "> [overlay " : "> [") + player.getGameProfile().name() + "] " + Platform.get().text(message));
		}
	}

	/** Every tick of a case, before its lines: what a client does unasked, then {@code Connection.tick()}. */
	void tick() {
		for (Mock mock : new ArrayList<>(mocks.values())) {
			if (!mock.holds.contains(Hold.TICKEND)) {
				send(mock, ServerboundClientTickEndPacket.INSTANCE);
			}

			if (!mock.holds.contains(Hold.TELEPORT)) {
				acceptTeleport(mock);
			}

			mock.connection.tick();
			if (!mock.holds.contains(Hold.KEEPALIVE)) {
				answerKeepAlive(mock);
			}

			drain(mock);
		}
	}

	private void acceptTeleport(Mock mock) {
		Platform platform = Platform.get();
		Vec3 target = platform.awaitingPosition(mock.listener);
		if (target != null) {
			ServerPlayer player = mock.player();
			send(mock, new ServerboundAcceptTeleportationPacket(platform.awaitingTeleport(mock.listener), target.x, target.y, target.z, player.getYRot(), player.getXRot()));
		}
	}

	private void answerKeepAlive(Mock mock) {
		Platform platform = Platform.get();
		if (platform.keepAlivePending(mock.listener)) {
			send(mock, new ServerboundKeepAlivePacket(platform.keepAliveChallenge(mock.listener)));
		}
	}

	// ------------------------------------------------------------------ the wire

	/** Encodes {@code packet} as the client would and sends its frame. */
	private void send(Mock mock, Packet<? super ServerGamePacketListener> packet) {
		ByteBuf body = Unpooled.buffer();
		try {
			protocol.codec().encode(body, packet);
		} catch (RuntimeException e) {
			body.release();
			throw new BadLine("the client cannot encode this packet");
		}

		sendBody(mock, body);
	}

	/** One frame: {@code body} (packet id and fields) behind its VarInt length, as {@code Varint21LengthFieldPrepender} writes it. */
	private void sendBody(Mock mock, ByteBuf body) {
		ByteBuf frame = Unpooled.buffer(body.readableBytes() + 5);
		VarInt.write(frame, body.readableBytes());
		frame.writeBytes(body);
		body.release();
		write(mock, frame);
	}

	/**
	 * Hands {@code bytes} to the channel's inbound side on the IO thread and waits until it has read them, then runs what
	 * they queued: the processor's packets and the server's tasks. A closed connection reads nothing. While the IO thread
	 * waits for the Server thread ({@code executeBlocking}: a disconnect from a netty-thread handler), the server's tasks
	 * run, as they would at the Server thread's next poll.
	 */
	private void write(Mock mock, ByteBuf bytes) {
		if (!mock.connection.isConnected()) {
			bytes.release();
			return;
		}

		Future<?> done = IO.submit(() -> {
			mock.channel.writeInbound(bytes);
		});
		long deadline = System.nanoTime() + WAIT_NANOS;
		while (!done.isDone()) {
			Thread io = IO_THREAD[0];
			Thread.State state = io == null ? Thread.State.RUNNABLE : io.getState();
			if ((state == Thread.State.WAITING || state == Thread.State.TIMED_WAITING) && !done.isDone() && runServerTask()) {
				continue;
			}

			if (System.nanoTime() > deadline) {
				record.accept("! player: the IO thread did not finish in " + WAIT_NANOS / 1_000_000 + " ms");
				return;
			}

			LockSupport.parkNanos(10_000L);
		}

		try {
			done.get();
		} catch (ExecutionException e) {
			record.accept("! player: io: " + e.getCause());
		} catch (InterruptedException e) {
			Thread.currentThread().interrupt();
		}

		// What passed a closed channel's pipeline unread
		Object message;
		while ((message = mock.channel.readInbound()) != null) {
			ReferenceCountUtil.release(message);
		}

		server.packetProcessor().processQueuedPackets();
		while (runServerTask()) {
			server.packetProcessor().processQueuedPackets();
		}
	}

	/** One task of the server's own queue, whatever its tick (as a blocked server runs them). False when there is none. */
	private boolean runServerTask() {
		return Platform.get().runServerTask(server);
	}

	/** The bytes a client would have read so far, cut into frames; a frame not yet whole waits for the next drain. */
	private static void drain(Mock mock) {
		Object message;
		while ((message = mock.channel.readOutbound()) != null) {
			if (message instanceof ByteBuf bytes) {
				mock.received.writeBytes(bytes);
			}

			ReferenceCountUtil.release(message);
		}

		ByteBuf in = mock.received;
		while (true) {
			int start = in.readerIndex();
			int length = 0;
			int shift = 0;
			boolean whole = false;
			while (in.isReadable() && shift < 21) {
				byte b = in.readByte();
				length |= (b & 0x7F) << shift;
				shift += 7;
				if ((b & 0x80) == 0) {
					whole = true;
					break;
				}
			}

			if (!whole || in.readableBytes() < length) {
				in.readerIndex(start);
				break;
			}

			ByteBuf frame = in.readSlice(length);
			int id = 0;
			for (int i = 0, s = 0; i < length && s < 35; i++, s += 7) {
				byte b = frame.getByte(frame.readerIndex() + i);
				id |= (b & 0x7F) << s;
				if ((b & 0x80) == 0) {
					break;
				}
			}

			CRC32 crc = new CRC32();
			crc.update(frame.nioBuffer());
			mock.frames.add(String.format(Locale.ROOT, "%02x %d %08x", id, length, crc.getValue()));
		}

		in.discardReadBytes();
	}

	/** The frames of every mock that left, for the case's {@code .packets} file. */
	List<String> packets() {
		return packets;
	}

	/** The end of a case. */
	void leaveAll() {
		for (String name : new ArrayList<>(mocks.keySet())) {
			leave(name);
		}
		active = null;
	}

	private void leave(String name) {
		Mock mock = mocks.get(name);
		mock.connection.disconnect(Component.literal("gametest"));
		mock.connection.tick();
		drain(mock);
		mock.frames.forEach(frame -> packets.add(name + " " + frame));
		mock.received.release();
		mock.channel.finishAndReleaseAll();
		mocks.remove(name);
	}

	private void join(String name, Vec3 pos, float yaw, float pitch) {
		if (mocks.containsKey(name)) {
			throw new BadLine("already joined: " + name);
		}

		GameProfile profile = new GameProfile(new UUID(UUID_HIGH | slot, joined++), name);
		CommonListenerCookie cookie = CommonListenerCookie.createInitial(profile, false);
		ServerPlayer player = Platform.get().newPlayer(server, level, profile, cookie.clientInformation());
		Connection connection = new Connection(PacketFlow.SERVERBOUND);
		// ServerConnectionListener's pipeline, then what the configuration phase leaves: the inbound decoder its terminal
		// packet unset (placeNewPlayer sets the game protocol's), the game protocol outbound.
		EmbeddedChannel channel = new EmbeddedChannel(new ChannelInitializer<EmbeddedChannel>() {
			@Override
			protected void initChannel(EmbeddedChannel ch) {
				Connection.configureSerialization(ch.pipeline(), PacketFlow.SERVERBOUND, false, null);
				ch.pipeline().replace("decoder", "decoder", new UnconfiguredPipelineHandler.Inbound());
				connection.configurePacketHandler(ch.pipeline());
			}
		});
		connection.setupOutboundProtocol(GameProtocols.CLIENTBOUND_TEMPLATE.bind(RegistryFriendlyByteBuf.decorator(server.registryAccess())));
		player.snapTo(pos, yaw, pitch);
		Mock mock = new Mock(channel, connection, Unpooled.buffer(), new ArrayList<>(), holds.computeIfAbsent(name, n -> EnumSet.noneOf(Hold.class)));
		mocks.put(name, mock);
		// the tap reads names only until `listener` is set
		server.getPlayerList().placeNewPlayer(connection, player, cookie);
		mock.listener = player.connection;
		if (!mock.holds.contains(Hold.LOADED)) {
			send(mock, new ServerboundPlayerLoadedPacket());
		}

		// What the listener's first tick does before a real client's answer can arrive.
		player.connection.resetPosition();
		if (!mock.holds.contains(Hold.TELEPORT)) {
			acceptTeleport(mock);
		}

		// Its first chunks ready before the case goes on: a chunk is sent once its light is done, which runs between
		// ticks, and at the runner's rate a few ticks may or may not leave room for that.
		long deadline = System.currentTimeMillis() + VIEW_READY_WAIT_MS;
		server.managedBlock(() -> {
			if (viewReady(player)) {
				return true;
			}
			if (System.currentTimeMillis() < deadline) {
				return false;
			}
			LOGGER.warn("{}'s chunks still not ready to send {} ms after its join: the case goes on", name, VIEW_READY_WAIT_MS);
			return true;
		});
	}

	/** How long {@code join} waits for the new player's chunks to be ready to send. */
	private static final long VIEW_READY_WAIT_MS = 10_000;

	/** Every chunk the player sees is waiting to go out: ready to send, nothing sent yet. */
	private static boolean viewReady(ServerPlayer player) {
		boolean[] all = {true};
		player.getChunkTrackingView().forEach(pos -> {
			if (!player.connection.chunkSender.isPending(ChunkPos.pack(pos.x(), pos.z()))) {
				all[0] = false;
			}
		});
		return all[0];
	}

	/** {@code text} is a {@code player} line without that word: {@code <name> <verb> [arguments]}. */
	void action(String text) {
		try {
			perform(text);
		} catch (BadLine e) {
			record.accept("! player: " + e.getMessage());
		} catch (RuntimeException e) {
			// a number, an enum constant or an identifier that does not parse
			record.accept("! player: bad argument in: " + text);
		}
	}

	private void perform(String text) {
		String[] line = text.split(" +", 3);
		if (line.length < 2) {
			throw new BadLine("expected <name> <verb>: " + text);
		}

		String name = line[0];
		String verb = line[1];
		String rest = line.length > 2 ? line[2] : "";
		Words words = new Words(rest, OPTION_VERBS.contains(verb));
		String[] w = words.w;

		switch (verb) {
			case "join" -> {
				need(w, 3);
				join(name, at(w, 0), w.length > 3 ? Float.parseFloat(w[3]) : 0.0F, w.length > 4 ? Float.parseFloat(w[4]) : 0.0F);
				return;
			}
			case "hold", "unhold" -> {
				need(w, 1);
				EnumSet<Hold> set = holds.computeIfAbsent(name, n -> EnumSet.noneOf(Hold.class));
				for (String word : w) {
					Hold hold = switch (word) {
						case "teleport" -> Hold.TELEPORT;
						case "keepalive" -> Hold.KEEPALIVE;
						case "loaded" -> Hold.LOADED;
						case "tickend" -> Hold.TICKEND;
						default -> throw new BadLine("nothing to hold: " + word);
					};
					if (verb.equals("hold")) {
						set.add(hold);
					} else {
						set.remove(hold);
					}
				}

				return;
			}
			default -> {
			}
		}

		Mock mock = mocks.get(name);
		if (mock == null) {
			throw new BadLine("no such player: " + name);
		}

		// A mock whose connection closed (kicked, banned) sends nothing: a closed channel reads no more
		if (!mock.connection.isConnected()) {
			if (verb.equals("leave")) {
				leave(name);
			}

			return;
		}

		perform(mock, name, verb, rest, words, w);
		if (verb.equals("leave")) {
			return;
		}

		// A disconnect the line caused, with its reason: the texts are compared, not only the frame's CRC
		if (!mock.connection.isConnected() && (!FIRST_VERBS.contains(verb) || words.any())) {
			DisconnectionDetails details = mock.connection.getDisconnectionDetails();
			record.accept("> [disconnect " + name + "] " + (details == null ? "" : Platform.get().text(details.reason())));
		}
	}

	private void perform(Mock mock, String name, String verb, String rest, Words words, String[] w) {
		ServerPlayer player = mock.player();
		switch (verb) {
			case "leave" -> leave(name);
			case "move", "air" -> {
				need(w, 3);
				boolean ground = verb.equals("move");
				Vec3 pos = at(w, 0);
				boolean collide = words.flags.contains("collide");
				if (words.flags.contains("norot")) {
					send(mock, new ServerboundMovePlayerPacket.Pos(pos, ground, collide));
				} else {
					float yaw = w.length > 3 ? Float.parseFloat(w[3]) : player.getYRot();
					float pitch = w.length > 4 ? Float.parseFloat(w[4]) : player.getXRot();
					send(mock, new ServerboundMovePlayerPacket.PosRot(pos, yaw, pitch, ground, collide));
				}
			}
			case "look" -> {
				need(w, 2);
				send(mock, new ServerboundMovePlayerPacket.Rot(Float.parseFloat(w[0]), Float.parseFloat(w[1]), player.onGround(), words.flags.contains("collide")));
			}
			case "status" -> send(mock, new ServerboundMovePlayerPacket.StatusOnly(!(w.length > 0 && w[0].equals("air")), words.flags.contains("collide")));
			case "use" -> {
				need(w, 4);
				BlockPos pos = block(w, 0);
				Direction face = face(w[3]);
				Vec3 hit = Vec3.atCenterOf(pos).add(face.getStepX() * 0.5, face.getStepY() * 0.5, face.getStepZ() * 0.5);
				String at = words.get("hit");
				if (at != null) {
					String[] xyz = at.split(",");
					if (xyz.length != 3) {
						throw new BadLine("hit=<x>,<y>,<z>: " + at);
					}

					hit = Vec3.atLowerCornerOf(pos).add(Double.parseDouble(xyz[0]), Double.parseDouble(xyz[1]), Double.parseDouble(xyz[2]));
				}

				send(mock, new ServerboundUseItemOnPacket(hand(w, 4), new BlockHitResult(hit, face, pos, words.flags.contains("inside")), seq(words)));
			}
			case "useitem" -> send(mock, new ServerboundUseItemPacket(hand(w, 0), seq(words), player.getYRot(), player.getXRot()));
			case "release" -> playerAction(mock, ServerboundPlayerActionPacket.Action.RELEASE_USE_ITEM, words);
			case "drop" -> playerAction(mock, ServerboundPlayerActionPacket.Action.DROP_ITEM, words);
			case "dropall" -> playerAction(mock, ServerboundPlayerActionPacket.Action.DROP_ALL_ITEMS, words);
			case "swap" -> playerAction(mock, ServerboundPlayerActionPacket.Action.SWAP_ITEM_WITH_OFFHAND, words);
			case "stab" -> playerAction(mock, ServerboundPlayerActionPacket.Action.STAB, words);
			case "mine" -> mine(mock, ServerboundPlayerActionPacket.Action.START_DESTROY_BLOCK, w, words);
			case "stopmine" -> mine(mock, ServerboundPlayerActionPacket.Action.STOP_DESTROY_BLOCK, w, words);
			case "abortmine" -> mine(mock, ServerboundPlayerActionPacket.Action.ABORT_DESTROY_BLOCK, w, words);
			case "select" -> {
				need(w, 1);
				send(mock, new ServerboundSetCarriedItemPacket(Integer.parseInt(w[0])));
			}
			case "attack" -> send(mock, new ServerboundAttackPacket(entityId(mock, words, words.any() ? String.join(" ", w) : rest)));
			case "interact", "interactsneak" -> {
				// <selector> [off] [x y z], or id=<n> [off] [x y z]
				int first = words.get("id") != null ? 0 : 1;
				need(w, first);
				int id = entityId(mock, words, first == 0 ? null : w[0]);
				Vec3 at = w.length >= first + 3 ? new Vec3(Double.parseDouble(w[w.length - 3]), Double.parseDouble(w[w.length - 2]), Double.parseDouble(w[w.length - 1])) : Vec3.ZERO;
				InteractionHand hand = w.length > first && w[first].equals("off") ? InteractionHand.OFF_HAND : InteractionHand.MAIN_HAND;
				send(mock, new ServerboundInteractPacket(id, hand, at, verb.equals("interactsneak")));
			}
			case "vehicle" -> {
				need(w, 3);
				Entity vehicle = player.getRootVehicle();
				float yaw = w.length > 3 ? Float.parseFloat(w[3]) : vehicle.getYRot();
				float pitch = w.length > 4 ? Float.parseFloat(w[4]) : vehicle.getXRot();
				send(mock, new ServerboundMoveVehiclePacket(PositionAndRotation.of(at(w, 0), yaw, pitch), w.length > 5 && w[5].equals("ground")));
			}
			case "fly" -> {
				need(w, 1);
				Abilities abilities = new Abilities();
				abilities.flying = w[0].equals("on");
				send(mock, new ServerboundPlayerAbilitiesPacket(abilities));
			}
			case "recipe" -> {
				need(w, 1);
				send(mock, new ServerboundPlaceRecipePacket(words.intOr("container", player.containerMenu.containerId), recipeDisplay(w[0]), w.length > 1 && w[1].equals("max")));
			}
			case "slotstate" -> {
				need(w, 2);
				send(mock, new ServerboundContainerSlotStateChangedPacket(Integer.parseInt(w[0]), words.intOr("container", player.containerMenu.containerId), w[1].equals("on")));
			}
			case "bundle" -> {
				need(w, 2);
				send(mock, new ServerboundSelectBundleItemPacket(Integer.parseInt(w[0]), Integer.parseInt(w[1])));
			}
			case "spectate" -> {
				String uuid = words.get("uuid");
				if (uuid != null) {
					send(mock, new ServerboundTeleportToEntityPacket(UUID.fromString(uuid)));
				} else {
					need(w, 1);
					send(mock, new ServerboundTeleportToEntityPacket(entity(words.any() ? String.join(" ", w) : rest).getUUID()));
				}
			}
			case "input" -> {
				List<String> keys = Arrays.asList(w);
				send(mock, new ServerboundPlayerInputPacket(new Input(keys.contains("forward"), keys.contains("backward"),
						keys.contains("left"), keys.contains("right"), keys.contains("jump"), keys.contains("sneak"), keys.contains("sprint"))));
			}
			case "act" -> {
				need(w, 1);
				int data = w.length > 1 ? Integer.parseInt(w[1]) : 0;
				ServerboundPlayerCommandPacket.Action action = ServerboundPlayerCommandPacket.Action.valueOf(w[0].toUpperCase(Locale.ROOT));
				ServerboundPlayerCommandPacket packet = new ServerboundPlayerCommandPacket(player, action, data);
				if (words.get("id") != null) {
					Platform.get().setPlayerCommandId(packet, entityId(mock, words, null));
				}

				send(mock, packet);
			}
			case "click" -> {
				need(w, 3);
				AbstractContainerMenu menu = player.containerMenu;
				ContainerInput input = ContainerInput.valueOf(w[2].toUpperCase(Locale.ROOT));
				Int2ObjectMap<HashedStack> changed = new Int2ObjectArrayMap<>();
				for (Map.Entry<String, String> option : words.options.entrySet()) {
					if (option.getKey().startsWith("slot") && option.getKey().length() > 4) {
						changed.put(Integer.parseInt(option.getKey().substring(4)), hashed(option.getValue()));
					}
				}

				String carried = words.get("carried");
				send(mock, new ServerboundContainerClickPacket(words.intOr("container", menu.containerId), words.intOr("state", menu.getStateId()),
						Short.parseShort(w[0]), Byte.parseByte(w[1]), input, changed, carried == null ? HashedStack.EMPTY : hashed(carried)));
			}
			case "button" -> {
				need(w, 1);
				send(mock, new ServerboundContainerButtonClickPacket(words.intOr("container", player.containerMenu.containerId), Integer.parseInt(w[0])));
			}
			case "close" -> send(mock, new ServerboundContainerClosePacket(words.intOr("container", player.containerMenu.containerId)));
			case "rename" -> send(mock, new ServerboundRenameItemPacket(rest));
			case "trade" -> {
				need(w, 1);
				send(mock, new ServerboundSelectTradePacket(Integer.parseInt(w[0])));
			}
			case "beacon" -> {
				need(w, 2);
				send(mock, new ServerboundSetBeaconPacket(effect(w[0]), effect(w[1])));
			}
			case "sign" -> {
				String[] parts = rest.split(" +", 5);
				if (parts.length < 5) {
					throw new BadLine("sign needs <x> <y> <z> <front|back> <lines>");
				}

				List<String> lines = new ArrayList<>(Arrays.asList(parts[4].split("\\|", -1)));
				while (lines.size() < 4) {
					lines.add("");
				}

				send(mock, new ServerboundSignUpdatePacket(block(parts, 0), lines.subList(0, 4), parts[3].equals("back") ? SignTextSlot.BACK : SignTextSlot.FRONT));
			}
			case "book" -> {
				String[] parts = rest.split(" +", 3);
				if (parts.length < 3) {
					throw new BadLine("book needs <slot> <title|-> <pages>");
				}

				Optional<String> title = parts[1].equals("-") ? Optional.empty() : Optional.of(parts[1]);
				send(mock, new ServerboundEditBookPacket(Integer.parseInt(parts[0]), Arrays.asList(parts[2].split("\\|", -1)), title));
			}
			case "respawn" -> {
				// A client answers its respawn with the loaded packet, as it does its login.
				send(mock, new ServerboundClientCommandPacket(ServerboundClientCommandPacket.Action.PERFORM_RESPAWN));
				if (!mock.holds.contains(Hold.LOADED)) {
					send(mock, new ServerboundPlayerLoadedPacket());
				}
			}
			case "command" -> send(mock, new ServerboundChatCommandPacket(rest));
			case "pick" -> {
				need(w, 3);
				send(mock, new ServerboundPickItemFromBlockPacket(block(w, 0), w.length > 3 && w[3].equals("data")));
			}
			case "pickentity" -> send(mock, new ServerboundPickItemFromEntityPacket(entityId(mock, words, words.any() ? String.join(" ", w) : rest), false));
			case "paddle" -> {
				need(w, 2);
				send(mock, new ServerboundPaddleBoatPacket(w[0].equals("1"), w[1].equals("1")));
			}

			// The answers a mock gives unasked, sent by hand
			case "accept" -> {
				Platform platform = Platform.get();
				String which = w.length > 0 ? w[0] : "pending";
				int id = switch (which) {
					case "pending" -> platform.awaitingTeleport(mock.listener);
					case "old" -> platform.awaitingTeleport(mock.listener) - 1;
					default -> Integer.parseInt(which);
				};
				Vec3 target = platform.awaitingPosition(mock.listener);
				Vec3 pos = w.length >= 4 ? at(w, 1) : target != null ? target : player.position();
				send(mock, new ServerboundAcceptTeleportationPacket(id, pos.x, pos.y, pos.z, player.getYRot(), player.getXRot()));
			}
			case "keepalive" -> {
				long id = w.length == 0 || w[0].equals("pending") ? Platform.get().keepAliveChallenge(mock.listener) : Long.parseLong(w[0]);
				send(mock, new ServerboundKeepAlivePacket(id));
			}
			case "loaded" -> send(mock, new ServerboundPlayerLoadedPacket());
			case "tickend" -> send(mock, ServerboundClientTickEndPacket.INSTANCE);

			// Packets no other verb sends
			case "creative" -> {
				need(w, 2);
				send(mock, new ServerboundSetCreativeModeSlotPacket(Short.parseShort(w[0]), stack(w[1], w.length > 2 ? Integer.parseInt(w[2]) : 1)));
			}
			case "chat" -> {
				mock.chatTime = words.get("time") != null ? Long.parseLong(words.get("time")) : mock.chatTime + 1;
				String message = words.any() ? String.join(" ", w) : rest;
				send(mock, new ServerboundChatPacket(message, Instant.ofEpochMilli(mock.chatTime), 0L, Optional.empty(),
						new LastSeenMessages.Update(0, new BitSet(), LastSeenMessages.Update.IGNORE_CHECKSUM)));
			}
			case "swing" -> send(mock, ServerboundPunchPacket.INSTANCE);
			case "settings" -> {
				ClientInformation defaults = ClientInformation.createDefault();
				send(mock, new ServerboundClientInformationPacket(new ClientInformation(
						words.options.getOrDefault("lang", defaults.language()),
						w.length > 0 ? Integer.parseInt(w[0]) : defaults.viewDistance(),
						words.get("chat") != null ? ChatVisiblity.valueOf(words.get("chat").toUpperCase(Locale.ROOT)) : defaults.chatVisibility(),
						words.get("colors") != null ? words.get("colors").equals("on") : defaults.chatColors(),
						words.intOr("skin", defaults.modelCustomisation()),
						words.get("hand") != null ? HumanoidArm.valueOf(words.get("hand").toUpperCase(Locale.ROOT)) : defaults.mainHand(),
						words.get("filter") != null ? words.get("filter").equals("on") : defaults.textFilteringEnabled(),
						words.get("listing") != null ? words.get("listing").equals("on") : defaults.allowsListing(),
						words.get("particles") != null ? ParticleStatus.valueOf(words.get("particles").toUpperCase(Locale.ROOT)) : defaults.particleStatus())));
			}
			case "spectatoraction" -> send(mock, new ServerboundSpectatorActionPacket(w.length > 0 ? OptionalInt.of(Integer.parseInt(w[0])) : OptionalInt.empty()));
			case "recipebook" -> {
				need(w, 3);
				send(mock, new ServerboundRecipeBookChangeSettingsPacket(RecipeBookType.valueOf(w[0].toUpperCase(Locale.ROOT)), w[1].equals("on"), w[2].equals("on")));
			}
			case "recipeseen" -> {
				need(w, 1);
				send(mock, new ServerboundRecipeBookSeenRecipePacket(recipeDisplay(w[0])));
			}
			case "advancementtab" -> {
				need(w, 1);
				send(mock, w[0].equals("close") ? ServerboundSeenAdvancementsPacket.closedScreen()
						: new ServerboundSeenAdvancementsPacket(ServerboundSeenAdvancementsPacket.Action.OPENED_TAB, Identifier.parse(w[0])));
			}
			case "difficulty" -> {
				need(w, 1);
				send(mock, new ServerboundChangeDifficultyPacket(Difficulty.valueOf(w[0].toUpperCase(Locale.ROOT))));
			}
			case "lockdifficulty" -> {
				need(w, 1);
				send(mock, new ServerboundLockDifficultyPacket(w[0].equals("true")));
			}
			case "gamemode" -> {
				need(w, 1);
				send(mock, new ServerboundChangeGameModePacket(GameType.valueOf(w[0].toUpperCase(Locale.ROOT))));
			}
			case "gamerulepacket" -> {
				need(w, 2);
				List<ServerboundSetGameRulePacket.Entry> entries = new ArrayList<>();
				for (int i = 0; i + 1 < w.length; i += 2) {
					entries.add(new ServerboundSetGameRulePacket.Entry(ResourceKey.create(Registries.GAME_RULE, Identifier.parse(w[i])), w[i + 1]));
				}

				send(mock, new ServerboundSetGameRulePacket(entries));
			}
			case "suggest" -> {
				need(w, 2);
				send(mock, new ServerboundCommandSuggestionPacket(Integer.parseInt(w[0]), rest.split(" +", 2)[1]));
			}
			case "payload" -> {
				// Hand-built: the client's codec writes nothing for a payload type it does not know
				need(w, 1);
				ByteBuf body = Unpooled.buffer();
				VarInt.write(body, packetId(new ServerboundCustomPayloadPacket(new BrandPayload("vanilla"))));
				new RegistryFriendlyByteBuf(body, server.registryAccess()).writeIdentifier(Identifier.parse(w[0]));
				body.writeBytes(hex(w.length > 1 ? String.join("", Arrays.copyOfRange(w, 1, w.length)) : ""));
				sendBody(mock, body);
			}
			case "batchreceived" -> {
				need(w, 1);
				send(mock, new ServerboundChunkBatchReceivedPacket(Float.parseFloat(w[0])));
			}
			case "ping" -> {
				need(w, 1);
				send(mock, new ServerboundPingRequestPacket(Long.parseLong(w[0])));
			}
			case "pong" -> {
				need(w, 1);
				send(mock, new ServerboundPongPacket(Integer.parseInt(w[0])));
			}
			case "commandblock" -> {
				// <x> <y> <z> <sequence|auto|redstone> <flags: c conditional, a automatic, t track output, or -> <command>
				String[] parts = rest.split(" +", 6);
				if (parts.length < 5) {
					throw new BadLine("commandblock needs <x> <y> <z> <mode> <flags> [command]");
				}

				String flags = parts[4];
				send(mock, new ServerboundSetCommandBlockPacket(block(parts, 0), parts.length > 5 ? parts[5] : "", CommandBlockEntity.Mode.valueOf(parts[3].toUpperCase(Locale.ROOT)),
						flags.contains("t"), flags.contains("c"), flags.contains("a")));
			}
			case "cartcommand" -> {
				// <selector|id=<n>> <command>
				need(w, 1);
				String[] parts = rest.split(" +", 2);
				int id = parts[0].startsWith("id=") ? entityId(mock, new Words(parts[0], true), null) : entity(parts[0]).getId();
				send(mock, new ServerboundSetCommandMinecartPacket(id, parts.length > 1 ? parts[1] : "", true));
			}
			case "structureblock" -> {
				need(w, 6);
				send(mock, new ServerboundSetStructureBlockPacket(block(w, 0), StructureBlockEntity.UpdateType.valueOf(w[3].toUpperCase(Locale.ROOT)),
						StructureMode.valueOf(w[4].toUpperCase(Locale.ROOT)), w[5], new BlockPos(0, 1, 0), new Vec3i(1, 1, 1), Mirror.NONE, Rotation.NONE, "",
						true, false, false, true, 1.0F, 0L));
			}
			case "jigsaw" -> {
				need(w, 7);
				send(mock, new ServerboundSetJigsawBlockPacket(block(w, 0), Identifier.parse(w[3]), Identifier.parse(w[4]), Identifier.parse(w[5]), w[6],
						JigsawBlockEntity.JointType.ROLLABLE, 0, 0));
			}
			case "jigsawgenerate" -> {
				need(w, 4);
				send(mock, new ServerboundJigsawGeneratePacket(block(w, 0), Integer.parseInt(w[3]), w.length > 4 && w[4].equals("keep")));
			}
			case "testblock" -> {
				String[] parts = rest.split(" +", 5);
				if (parts.length < 4) {
					throw new BadLine("testblock needs <x> <y> <z> <mode> [message]");
				}

				send(mock, new ServerboundSetTestBlockPacket(block(parts, 0), TestBlockMode.valueOf(parts[3].toUpperCase(Locale.ROOT)), parts.length > 4 ? parts[4] : ""));
			}
			case "testinstance" -> {
				need(w, 4);
				send(mock, new ServerboundTestInstanceBlockActionPacket(block(w, 0), ServerboundTestInstanceBlockActionPacket.Action.valueOf(w[3].toUpperCase(Locale.ROOT)),
						Optional.empty(), new Vec3i(1, 1, 1), Rotation.NONE, false));
			}
			case "entityquery" -> {
				need(w, 2);
				int id = w[1].startsWith("id=") ? entityId(mock, new Words(w[1], true), null) : entity(w[1]).getId();
				send(mock, new ServerboundEntityTagQueryPacket(Integer.parseInt(w[0]), id));
			}
			case "blockquery" -> {
				need(w, 4);
				send(mock, new ServerboundBlockEntityTagQueryPacket(Integer.parseInt(w[0]), block(w, 1)));
			}
			case "cookie" -> {
				need(w, 1);
				send(mock, new ServerboundCookieResponsePacket(Identifier.parse(w[0]), w.length > 1 ? hexBytes(w[1]) : null));
			}
			case "resourcepack" -> {
				need(w, 2);
				send(mock, new ServerboundResourcePackPacket(UUID.fromString(w[0]), ServerboundResourcePackPacket.Action.valueOf(w[1].toUpperCase(Locale.ROOT))));
			}

			// Bytes as given: one frame body behind its length, or the stream itself
			case "raw" -> sendBody(mock, hex(rest));
			case "rawframe" -> write(mock, hex(rest));
			default -> throw new BadLine("unknown verb: " + verb);
		}
	}

	/** The packet id {@code packet} encodes with: the first VarInt of its body. */
	private int packetId(Packet<? super ServerGamePacketListener> packet) {
		ByteBuf body = Unpooled.buffer();
		try {
			protocol.codec().encode(body, packet);
			return VarInt.read(body);
		} finally {
			body.release();
		}
	}

	private int seq(Words words) {
		String value = words.get("seq");
		return value != null ? Integer.parseInt(value) : ++sequence;
	}

	private void playerAction(Mock mock, ServerboundPlayerActionPacket.Action action, Words words) {
		send(mock, new ServerboundPlayerActionPacket(action, BlockPos.ZERO, Direction.DOWN, seq(words)));
	}

	private void mine(Mock mock, ServerboundPlayerActionPacket.Action action, String[] w, Words words) {
		need(w, 4);
		send(mock, new ServerboundPlayerActionPacket(action, block(w, 0), face(w[3]), seq(words)));
	}

	private static void need(String[] w, int count) {
		if (w.length < count) {
			throw new BadLine("expected " + count + " arguments, got " + w.length);
		}
	}

	private Vec3 at(String[] w, int first) {
		return new Vec3(origin.getX() + Double.parseDouble(w[first]), origin.getY() + Double.parseDouble(w[first + 1]), origin.getZ() + Double.parseDouble(w[first + 2]));
	}

	private BlockPos block(String[] w, int first) {
		return origin.offset(Integer.parseInt(w[first]), Integer.parseInt(w[first + 1]), Integer.parseInt(w[first + 2]));
	}

	private static Direction face(String name) {
		Direction face = Direction.byName(name);
		if (face == null) {
			throw new BadLine("no such face: " + name);
		}

		return face;
	}

	private static InteractionHand hand(String[] w, int at) {
		return w.length > at && w[at].equals("off") ? InteractionHand.OFF_HAND : InteractionHand.MAIN_HAND;
	}

	private Entity entity(String selector) {
		try {
			return EntityArgument.entity().parse(new StringReader(selector)).findSingleEntity(source.get());
		} catch (CommandSyntaxException e) {
			throw new BadLine("no entity: " + selector);
		}
	}

	/** {@code id=<n>} or {@code id=self} if given, else the entity {@code selector} names. */
	private int entityId(Mock mock, Words words, String selector) {
		String id = words.get("id");
		if (id != null) {
			return id.equals("self") ? mock.player().getId() : Integer.parseInt(id);
		}

		if (selector == null || selector.isEmpty()) {
			throw new BadLine("expected an entity");
		}

		return entity(selector).getId();
	}

	private RecipeDisplayId recipeDisplay(String recipe) {
		int[] display = {-1};
		server.getRecipeManager().listDisplaysForRecipe(ResourceKey.create(Registries.RECIPE, Identifier.parse(recipe)), entry -> {
			if (display[0] < 0) {
				display[0] = entry.id().index();
			}
		});
		if (display[0] < 0) {
			throw new BadLine("no such recipe: " + recipe);
		}

		return new RecipeDisplayId(display[0]);
	}

	/** {@code <item>[,<count>]} or {@code empty}: a stack as a client hashes it, without components. */
	private static HashedStack hashed(String text) {
		if (text.equals("empty")) {
			return HashedStack.EMPTY;
		}

		String[] parts = text.split(",");
		Holder<Item> item = BuiltInRegistries.ITEM.get(Identifier.parse(parts[0])).<Holder<Item>>map(reference -> reference)
				.orElseThrow(() -> new BadLine("no such item: " + parts[0]));
		return new HashedStack.ActualItem(item, parts.length > 1 ? Integer.parseInt(parts[1]) : 1, new HashedPatchMap(Map.of(), Set.of()));
	}

	/** {@code <item>[components]} as {@code give} reads it, {@code count} of it whatever its stack size; {@code empty}. */
	private ItemStack stack(String text, int count) {
		if (text.equals("empty")) {
			return ItemStack.EMPTY;
		}

		try {
			ItemInput input = ItemArgument.item(CommandBuildContext.simple(server.registryAccess(), server.getWorldData().enabledFeatures())).parse(new StringReader(text));
			return new ItemStack(input.item(), count, input.components());
		} catch (CommandSyntaxException e) {
			throw new BadLine("no such item: " + text);
		}
	}

	private static ByteBuf hex(String text) {
		return Unpooled.wrappedBuffer(hexBytes(text));
	}

	/** Hex digits, spaces ignored. */
	private static byte[] hexBytes(String text) {
		String digits = text.replace(" ", "");
		if (digits.length() % 2 != 0 || !digits.chars().allMatch(c -> Character.digit(c, 16) >= 0)) {
			throw new BadLine("not hex: " + text);
		}

		byte[] bytes = new byte[digits.length() / 2];
		for (int i = 0; i < bytes.length; i++) {
			bytes[i] = (byte) Integer.parseInt(digits, 2 * i, 2 * i + 2, 16);
		}

		return bytes;
	}

	private static Optional<Holder<MobEffect>> effect(String name) {
		if (name.equals("none")) {
			return Optional.empty();
		}

		return BuiltInRegistries.MOB_EFFECT.get(Identifier.parse(name)).map(reference -> (Holder<MobEffect>) reference);
	}
}
