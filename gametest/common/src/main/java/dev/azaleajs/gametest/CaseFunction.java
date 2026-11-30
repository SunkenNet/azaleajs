package dev.azaleajs.gametest;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.TreeSet;
import java.util.function.Consumer;

import net.minecraft.commands.CommandResultCallback;
import net.minecraft.commands.CommandSource;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.commands.arguments.blocks.BlockStateParser;
import net.minecraft.core.BlockPos;
import net.minecraft.gametest.framework.GameTestHelper;
import net.minecraft.network.chat.Component;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.permissions.LevelBasedPermissionSet;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.entity.player.Player;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.phys.AABB;
import net.minecraft.world.phys.Vec2;
import net.minecraft.world.phys.Vec3;

/** The test function of one case: runs its lines at their ticks inside the GameTest and writes its trace. */
final class CaseFunction implements Consumer<GameTestHelper> {
	private final Case testCase;
	private final List<String> preamble;
	private final Path traceFile;
	private final int slot;

	CaseFunction(Case testCase, List<String> preamble, Path traceFile, int slot) {
		this.testCase = testCase;
		this.preamble = preamble;
		this.traceFile = traceFile;
		this.slot = slot;
	}

	@Override
	public void accept(GameTestHelper helper) {
		Run run = new Run(helper);
		for (String command : preamble) {
			run.quiet(command);
		}

		Pins.apply(run.server, run.level, testCase.seed());
		if (testCase.randomTicks() > 0) {
			// The forced ticks stand in for the level's own: those land wherever the position LCG says.
			run.quiet("gamerule random_tick_speed 0");
			ForcedRandomTicks.arm(run.level, run.origins, testCase);
		}

		TreeSet<Integer> ticks = new TreeSet<>();
		testCase.lines().forEach(line -> ticks.add(line.tick()));
		ticks.add(testCase.ticks());
		if (testCase.dumpEvery() > 0) {
			for (int tick = 0; tick < testCase.ticks(); tick += testCase.dumpEvery()) {
				ticks.add(tick);
			}
		}

		// Every tick: each one first waits for the light thread (Run.settleLight).
		for (int tick = 0; tick < testCase.ticks(); tick++) {
			ticks.add(tick);
		}

		// One callback per tick: the runAtTickTime map iterates in hash order, the lines of a tick must not.
		for (int tick : ticks) {
			helper.runAtTickTime(tick, () -> run.tick(tick));
		}
	}

	private final class Run {
		private final GameTestHelper helper;
		private final ServerLevel level;
		private final MinecraftServer server;
		/** Every copy's box corner, the first first; {@code copy} is the one whose lines run. */
		private final List<BlockPos> origins;
		private int copy;
		private final List<String> trace = new ArrayList<>();
		private final List<String> failedAsserts = new ArrayList<>();
		private final CommandSource capture;
		private final MockPlayers players;
		private int tick;

		Run(GameTestHelper helper) {
			this.helper = helper;
			this.level = helper.getLevel();
			this.server = level.getServer();
			this.origins = CaseRunner.origins(testCase, slot);
			if (!origins.getFirst().equals(helper.absolutePos(BlockPos.ZERO))) {
				throw new IllegalStateException(testCase.id() + ": the box is not where the slot put it");
			}
			this.capture = Platform.get().commandSource(message -> record("> " + Platform.get().text(message)));
			this.players = new MockPlayers(server, level, origins.getFirst(), slot, this::record, () -> source(CommandSource.NULL, CommandResultCallback.EMPTY));
			trace.add("# " + testCase.id());
		}

		private BlockPos origin() {
			return origins.get(copy);
		}

		private CommandSourceStack source(CommandSource output, CommandResultCallback callback) {
			return new CommandSourceStack(output, Vec3.atLowerCornerOf(origin()), Vec2.ZERO, level, LevelBasedPermissionSet.OWNER, Component.literal("Test"), server)
					.withCallback(callback);
		}

		/** {@code @<tick>} for the first copy, {@code @<tick>/<copy>} for the others. */
		private void record(String line) {
			trace.add("@" + tick + (copy > 0 ? "/" + copy : "") + " " + line.replace("\n", "\\n"));
		}

		void quiet(String command) {
			server.getCommands().performPrefixedCommand(source(CommandSource.NULL, CommandResultCallback.EMPTY), command);
		}

		/** Runs and records {@code command}; true if its last result was a success with a non zero value. */
		private boolean run(String command) {
			boolean[] passed = {false};
			record("$ " + command);
			server.getCommands().performPrefixedCommand(source(capture, (success, result) -> {
				record("= " + (success ? 1 : 0) + " " + result);
				passed[0] = success && result != 0;
			}), command);
			return passed[0];
		}

		void tick(int tick) {
			this.tick = tick;
			if (!Platform.get().forcedRandomTicksInChunkTick()) {
				ForcedRandomTicks.tickBoxes(level);
			}

			settleLight();
			if (tick == 0) {
				checkIdsBeforeFirstLine();
			}
			if (tick > 0) {
				players.tick();
			}

			// Each copy in turn, its lines and its dump: copies run the same case in their own boxes.
			boolean end = tick == testCase.ticks();
			for (copy = 0; copy < testCase.copies(); copy++) {
				for (Case.Line line : testCase.lines()) {
					if (line.tick() == tick) {
						action(line.text());
					}
				}

				if (end || testCase.dumpEvery() > 0 && tick % testCase.dumpEvery() == 0) {
					dump();
				}
			}

			copy = 0;

			if (end) {
				finish();
			}
		}

		/**
		 * Waits until the light thread has nothing queued or running. At 20 ticks a second it is always done long before the
		 * next tick; at the runner's 10000 it races the case, and what light a crop or a mob sees would depend on the wall
		 * clock.
		 */
		private void settleLight() {
			List<ChunkPos> boxChunks = new ArrayList<>();
			int size = testCase.size();
			for (BlockPos origin : origins) {
				for (int z = origin.getZ() >> 4; z <= origin.getZ() + size - 1 >> 4; z++) {
					for (int x = origin.getX() >> 4; x <= origin.getX() + size - 1 >> 4; x++) {
						boxChunks.add(new ChunkPos(x, z));
					}
				}
			}

			Platform.get().settleLight(server, level, boxChunks);
		}

		/**
		 * Every entity but a player, in every level. The framework clears the box; what left it (a projectile, a thrown
		 * item, a mob that wandered off, a vehicle through a portal) would still be there for the next cases: a summon
		 * there fails with "duplicate UUIDs" when it has the UUID the pinned seed gives the next case's first entity, and
		 * selectors count it.
		 */
		private void discardLeftovers() {
			for (ServerLevel each : server.getAllLevels()) {
				List<Entity> left = new ArrayList<>();
				for (Entity entity : each.getAllEntities()) {
					if (!(entity instanceof Player)) {
						left.add(entity);
					}
				}

				left.forEach(Entity::discard);
			}
		}

		private void action(String text) {
			if (text.equals("dump")) {
				dump();
			} else if (text.startsWith("player ")) {
				record("$ " + text);
				players.action(text.substring("player ".length()));
			} else if (text.startsWith("assert ")) {
				String command = text.substring("assert ".length());
				if (!run(command)) {
					record("! assert failed: " + command);
					failedAsserts.add("@" + tick + " " + command);
				}
			} else {
				run(text);
			}
		}

		private void dump() {
			BlockPos origin = origin();
			int size = testCase.size();
			for (BlockPos pos : BlockPos.betweenClosed(origin, origin.offset(size - 1, size - 1, size - 1))) {
				BlockState state = level.getBlockState(pos);
				if (state.isAir()) {
					continue;
				}

				BlockPos rel = pos.subtract(origin);
				String at = rel.getX() + " " + rel.getY() + " " + rel.getZ();
				record("block " + at + " " + BlockStateParser.serialize(state));
				if (level.getBlockEntity(pos) != null) {
					record("be " + at + " " + feedback("data get block " + pos.getX() + " " + pos.getY() + " " + pos.getZ()));
				}
			}

			AABB box = new AABB(Vec3.atLowerCornerOf(origin), Vec3.atLowerCornerOf(origin.offset(size, size, size)));
			List<Entity> entities = new ArrayList<>(level.getEntities((Entity) null, box, entity -> !(entity instanceof Player)));
			entities.sort(Comparator.comparing(Entity::getStringUUID));
			for (Entity entity : entities) {
				record("entity " + entity.getStringUUID() + " id=" + entity.getId() + " " + feedback("data get entity " + entity.getStringUUID()));
			}
		}

		private String feedback(String command) {
			StringBuilder text = new StringBuilder();
			CommandSource output = Platform.get().commandSource(message -> text.append(Platform.get().text(message)));
			server.getCommands().performPrefixedCommand(source(output, CommandResultCallback.EMPTY), command);
			return text.toString();
		}

		/**
		 * Entity ids taken between the pins and tick 0's first line were taken by what an earlier case left running (chunks
		 * loading or generating, here or in another dimension): when that finishes is the wall clock's, and every id the case
		 * hands out moves with it.
		 */
		private void checkIdsBeforeFirstLine() {
			int taken = Platform.get().entityCounter().get() - Pins.ENTITY_ID;
			if (taken != 0) {
				record("! " + taken + " entity ids taken between the pins and the first line: chunks an earlier case loaded, finishing late");
			}
		}

		/** Ids taken off the server thread while the case ran (generation making entities): when it got there moves every later id. */
		private void checkOffThreadIds() {
			int taken = Pins.offThreadIds();
			if (taken != 0) {
				record("! " + taken + " entity ids taken off the server thread during the case: generation, whose timing moves every later id");
			}
		}

		private void finish() {
			checkOffThreadIds();
			try {
				Files.createDirectories(traceFile.getParent());
				Files.write(traceFile, trace);
			} catch (IOException e) {
				throw new UncheckedIOException(e);
			}

			players.leaveAll();
			if (!players.packets().isEmpty()) {
				Path packetsFile = traceFile.resolveSibling(traceFile.getFileName().toString().replaceFirst("\\.trace$", ".packets"));
				try {
					Files.write(packetsFile, players.packets());
				} catch (IOException e) {
					throw new UncheckedIOException(e);
				}
			}

			ForcedRandomTicks.disarm();
			CaseRunner.clearCopies(level, testCase, slot);
			discardLeftovers();
			CaseRunner.forceRing(level, testCase, slot, false);

			if (failedAsserts.isEmpty()) {
				helper.succeed();
			} else {
				helper.fail(String.join("; ", failedAsserts));
			}
		}
	}
}
