package dev.azaleajs.gametest;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import net.minecraft.commands.CommandSourceStack;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Holder;
import net.minecraft.core.Registry;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.gametest.framework.FunctionGameTestInstance;
import net.minecraft.gametest.framework.GameTestBatch;
import net.minecraft.gametest.framework.GameTestBatchFactory;
import net.minecraft.gametest.framework.GameTestBatchListener;
import net.minecraft.gametest.framework.GameTestInfo;
import net.minecraft.gametest.framework.GameTestInstance;
import net.minecraft.gametest.framework.GameTestRunner;
import net.minecraft.gametest.framework.GlobalTestReporter;
import net.minecraft.gametest.framework.JUnitLikeTestReporter;
import net.minecraft.gametest.framework.RetryOptions;
import net.minecraft.gametest.framework.TestData;
import net.minecraft.gametest.framework.TestEnvironmentDefinition;
import net.minecraft.resources.Identifier;
import net.minecraft.resources.ResourceKey;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.util.Mth;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.Level;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.Blocks;
import net.minecraft.world.level.block.Rotation;
import net.minecraft.world.level.dimension.DimensionType;
import net.minecraft.world.phys.AABB;
import net.minecraft.world.phys.Vec3;

/**
 * Registers every case of a work dir's {@code manifest.txt} as a test function and test instance, and runs them through
 * Mojang's {@code GameTestRunner} once the dedicated server is up, one per batch, each in the slot its manifest line names.
 * {@code GAMETEST_JAVA=false} leaves the Java GameTests out: {@code scripts/gametest.sh} runs them in one shard.
 *
 * <p>The loader calls it in this order, having installed its {@link Platform}: {@link #load} as early as it can,
 * {@link #registerFunctions} while {@code test_function} takes writes, then the test instances ({@link #registerInstances}
 * as the dynamic registries load, or a data pack of them), {@link #runAll} once the server has started. Fabric's mod is
 * {@code gametest/fabric}, Paper's plugin {@code gametest/paper}.
 */
public final class CaseRunner {
	public static final String NAMESPACE = "azaleajs_gametest";
	private static final Logger LOGGER = LoggerFactory.getLogger(CaseRunner.class);
	private static final int SLOT_SPACING = 128;
	/** {@code place middle}: a box of 32 and its ring of {@link #PLAYER_CHUNK_RING} chunks fill a slot's 8 chunks. */
	private static final int MIDDLE_OFFSET = 48;
	private static final int SLOTS_PER_ROW = 32;
	private static final int SLOT_Y = 4;
	/** Past the box in chunks: over the simulation distance, so a mock player never changes which chunks tick. */
	private static final int PLAYER_CHUNK_RING = 3;
	/**
	 * Between a case's copies, east: 33 slots of 128 blocks, past the last slot's column. On a server that ticks 128-block
	 * regions in parallel the copies are in regions far apart, which it may tick at once on different threads.
	 */
	private static final int COPY_SPACING = 33 * 128;

	private static final List<Case> CASES = new ArrayList<>();
	/** {@code SLOTS.get(i)} is case {@code i}'s slot: its manifest line's third column, else its line number. */
	private static final List<Integer> SLOTS = new ArrayList<>();
	/** {@code FUNCTIONS.get(i)} runs case {@code i}. */
	private static final List<CaseFunction> FUNCTIONS = new ArrayList<>();
	private static Path work;

	private CaseRunner() {
	}

	/**
	 * Reads the manifest of the work dir ({@code $GAMETEST_DIR}, from {@code scripts/gametest.sh}), and the cases
	 * it names. Traces go to {@code <work>/<side>/}, {@link Platform#side}.
	 */
	public static void load(Path dir) {
		work = dir;
		Path traces = work.resolve(Platform.get().side());
		try {
			List<String> preamble = commands(work.resolve("preamble.commands"));
			for (String line : Files.readAllLines(work.resolve("manifest.txt"))) {
				String[] entry = line.split("\t", 3);
				Case testCase = Case.parse(entry[0], Path.of(entry[1]));
				int slot = entry.length > 2 ? Integer.parseInt(entry[2]) : CASES.size();
				CASES.add(testCase);
				SLOTS.add(slot);
				FUNCTIONS.add(new CaseFunction(testCase, preamble, traces.resolve(testCase.id() + ".trace"), slot));
			}
		} catch (IOException e) {
			throw new UncheckedIOException(e);
		}
	}

	/** The cases of the manifest, in its order. */
	public static List<Case> cases() {
		return List.copyOf(CASES);
	}

	/** Every case's test function, into {@code BuiltInRegistries.TEST_FUNCTION}, which must take writes. */
	public static void registerFunctions() {
		for (int i = 0; i < CASES.size(); i++) {
			Registry.register(BuiltInRegistries.TEST_FUNCTION, id(CASES.get(i)), FUNCTIONS.get(i));
		}
	}

	private static List<String> commands(Path file) throws IOException {
		return Files.readAllLines(file).stream().map(String::strip).filter(line -> !line.isEmpty() && !line.startsWith("#")).toList();
	}

	/** A case's test function and test instance: {@code azaleajs_gametest:<id>}. */
	public static Identifier id(Case testCase) {
		return Identifier.fromNamespaceAndPath(NAMESPACE, testCase.id());
	}

	/**
	 * Every case's test instance, into {@code test_instance}, a dynamic registry, which must take writes: Fabric calls it from
	 * its hook as the dynamic registries freeze, Paper once they have.
	 */
	public static void registerInstances(Registry<GameTestInstance> instances, Registry<TestEnvironmentDefinition<?>> environments) {
		Holder<TestEnvironmentDefinition<?>> environment = environments.getOrThrow(ResourceKey.create(Registries.TEST_ENVIRONMENT, Identifier.withDefaultNamespace("default")));
		for (Case testCase : CASES) {
			Identifier structure = Identifier.fromNamespaceAndPath(NAMESPACE, "box" + testCase.size());
			Registry.register(instances, id(testCase), new FunctionGameTestInstance(
					ResourceKey.create(Registries.TEST_FUNCTION, id(testCase)),
					new TestData<>(environment, structure, testCase.ticks() + 1, 0, true, Rotation.NONE)
			));
		}
	}

	/** Runs every case, then the Java tests, then halts the server. On the server thread, once it has started. */
	public static void runAll(MinecraftServer server) {
		CommandSourceStack console = server.createCommandSourceStack().withSuppressedOutput();
		server.getCommands().performPrefixedCommand(console, "tick rate 10000");

		ServerLevel level = server.overworld();
		Registry<GameTestInstance> registry = server.registryAccess().lookupOrThrow(Registries.TEST_INSTANCE);
		List<GameTestBatch> batches = new ArrayList<>();
		for (Case testCase : CASES) {
			batches.add(batch(registry.getOrThrow(ResourceKey.create(Registries.TEST_INSTANCE, id(testCase))), level, batches.size()));
		}

		// The Java tests: no trace, they only pass or fail on vanilla. Outside a development environment Fabric registers
		// their instances but not their functions (each the instance's id): those are left out.
		boolean javaTests = !"false".equals(System.getenv("GAMETEST_JAVA"));
		registry.listElements()
				.filter(test -> javaTests && BuiltInRegistries.TEST_FUNCTION.containsKey(test.key().identifier()))
				.filter(test -> !test.value().manualOnly() && test.key().identifier().getNamespace().equals(NAMESPACE) && !isCase(test))
				.sorted((a, b) -> a.key().identifier().compareTo(b.key().identifier()))
				.forEach(test -> batches.add(batch(test, level, batches.size())));

		try {
			GlobalTestReporter.replaceWith(new JUnitLikeTestReporter(work.resolve(Platform.get().side() + "-junit.xml").toFile()));
		} catch (Exception e) {
			throw new IllegalStateException(e);
		}

		GameTestRunner runner = GameTestRunner.Builder.fromBatches(batches, server)
				.newStructureSpawner(new SlotSpawner())
				.clearBetweenBatches()
				.build();
		int total = batches.size();
		int[] finished = {0};
		runner.addListener(new GameTestBatchListener() {
			@Override
			public void testBatchStarting(GameTestBatch batch) {
			}

			@Override
			public void testBatchFinished(GameTestBatch batch) {
				if (++finished[0] == total) {
					GlobalTestReporter.finish();
					LOGGER.info("All {} game tests finished", total);
					server.halt(false);
				}
			}
		});
		LOGGER.info("Running {} game tests", total);
		runner.start();
	}

	/**
	 * The lower north-west corner of copy {@code copy}'s box in slot {@code slot}. The test block stands at {@code (0, -1, -1)}
	 * from it. A slot is 128 blocks, one region of 8 chunks on a server that ticks regions in parallel. By default
	 * ({@code place middle}) the box stands at block 48 of it on both axes, so the box and its player ring are chunks of that
	 * region; with {@code place slot} at the slot's corner; with {@code place corner} centred on that corner, a corner of
	 * four regions.
	 */
	static BlockPos origin(Case testCase, int slot, int copy) {
		int x = slot % SLOTS_PER_ROW * SLOT_SPACING + copy * COPY_SPACING;
		int z = slot / SLOTS_PER_ROW * SLOT_SPACING;
		int shift = testCase.size() / 2;
		return switch (testCase.place()) {
			case MIDDLE -> new BlockPos(x + MIDDLE_OFFSET, SLOT_Y + 1, z + MIDDLE_OFFSET);
			case SLOT -> new BlockPos(x, SLOT_Y + 1, z + 1);
			case CORNER -> new BlockPos(x - shift, SLOT_Y + 1, z - shift);
		};
	}

	/** Every copy's origin, the first first. */
	static List<BlockPos> origins(Case testCase, int slot) {
		List<BlockPos> origins = new ArrayList<>();
		for (int copy = 0; copy < testCase.copies(); copy++) {
			origins.add(origin(testCase, slot, copy));
		}

		return origins;
	}

	/**
	 * Forces a case's chunks and waits until they tick, before it starts. Random ticks and the level random are drawn per
	 * ticking chunk, and a forced chunk only ticks once its neighbours have loaded, on the wall clock: without the wait a
	 * case's first ticks would draw a run-dependent number of times. A case with a mock player forces a ring around its
	 * box too, so the player's tickets cannot change which chunks tick.
	 */
	static void forceRing(ServerLevel level, Case testCase, int slot, boolean forced) {
		List<int[]> own = ownAreas(testCase, slot);
		for (int[] area : own) {
			forceArea(level, area[0], area[1], area[2], area[3], forced);
		}

		Case.ForceloadIn far = testCase.forceloadIn();
		if (far != null) {
			ServerLevel other = level.getServer().getLevel(ResourceKey.create(Registries.DIMENSION, Identifier.parse(far.dimension())));
			if (other == null) {
				throw new IllegalStateException("forceload-in: no dimension " + far.dimension());
			}

			int[] area = forceloadInArea(far, origin(testCase, slot, 0), DimensionType.getTeleportationScale(level.dimensionType(), other.dimensionType()));
			forceArea(other, area[0] >> 4, area[1] >> 4, area[2] >> 4, area[3] >> 4, forced);
		}

		if (forced) {
			clearForeign(level, own);
		}
	}

	/**
	 * A {@code forceload-in} area in blocks of its dimension, {@code {x0, z0, x1, z1}}. A relative one counts from the first
	 * box's corner where {@code execute in <dimension>} puts the case's command source: its x and z times the teleport scale
	 * ({@code CommandSourceStack.withLevel}), floored as a command's {@code ~} is.
	 */
	static int[] forceloadInArea(Case.ForceloadIn far, BlockPos corner, double scale) {
		if (!far.relative()) {
			return new int[] {far.x0(), far.z0(), far.x1(), far.z1()};
		}

		int x = Mth.floor(corner.getX() * scale);
		int z = Mth.floor(corner.getZ() * scale);
		return new int[] {x + far.x0(), z + far.z0(), x + far.x1(), z + far.z1()};
	}

	/**
	 * The overworld areas a case forces, chunk coordinates {@code {lowX, lowZ, highX, highZ}}, in the order it forces them:
	 * per copy its box with the player ring, then its {@code forceload} area.
	 */
	private static List<int[]> ownAreas(Case testCase, int slot) {
		List<int[]> areas = new ArrayList<>();
		for (BlockPos origin : origins(testCase, slot)) {
			int ring = testCase.usesPlayers() ? PLAYER_CHUNK_RING : 0;
			int size = testCase.size();
			areas.add(new int[] {(origin.getX() >> 4) - ring, (origin.getZ() >> 4) - ring, (origin.getX() + size - 1 >> 4) + ring, (origin.getZ() + size - 1 >> 4) + ring});
			Case.Forceload area = testCase.forceload();
			if (area != null) {
				areas.add(new int[] {origin.getX() + area.x0() >> 4, origin.getZ() + area.z0() >> 4, origin.getX() + area.x1() >> 4, origin.getZ() + area.z1() >> 4});
			}
		}

		return areas;
	}

	private static boolean holds(List<int[]> areas, int x, int z) {
		for (int[] area : areas) {
			if (x >= area[0] && x <= area[2] && z >= area[1] && z <= area[3]) {
				return true;
			}
		}

		return false;
	}

	/** How long {@link #clearForeign} waits for the chunks it released to stop ticking before it gives up with a warning. */
	private static final long CLEAR_FOREIGN_WAIT_MS = 10_000L;

	/**
	 * Once its own chunks tick, nothing else in the overworld may. Every ticket outside the case's areas goes (what earlier
	 * cases left: released rings still settling, portal and pearl tickets, a {@code forceload}), and the server thread waits
	 * until the chunks they held stop ticking. Then the level random and the random tick LCG are drawn by the case's chunks
	 * alone, however long ago and in what order earlier cases ran.
	 */
	private static void clearForeign(ServerLevel level, List<int[]> own) {
		Platform.get().removeTickets(level, pos -> !holds(own, ChunkPos.getX(pos), ChunkPos.getZ(pos)));
		long deadline = System.currentTimeMillis() + CLEAR_FOREIGN_WAIT_MS;
		level.getServer().managedBlock(() -> {
			ChunkPos[] foreign = new ChunkPos[1];
			level.getChunkSource().chunkMap.forEachBlockTickingChunk(chunk -> {
				if (foreign[0] == null && !holds(own, chunk.getPos().x(), chunk.getPos().z())) {
					foreign[0] = chunk.getPos();
				}
			});
			if (foreign[0] == null) {
				return true;
			}

			if (System.currentTimeMillis() < deadline) {
				return false;
			}

			LOGGER.warn("chunk {} still ticks {} ms after its tickets went: the case starts with it {}", foreign[0], CLEAR_FOREIGN_WAIT_MS,
					Platform.get().ticketsAt(level, foreign[0]));
			return true;
		});
	}

	private static void forceArea(ServerLevel level, int lowX, int lowZ, int highX, int highZ, boolean forced) {
		for (int z = lowZ; z <= highZ; z++) {
			for (int x = lowX; x <= highX; x++) {
				level.setChunkForced(x, z, forced);
			}
		}

		if (forced) {
			level.getServer().managedBlock(() -> {
				for (int z = lowZ; z <= highZ; z++) {
					for (int x = lowX; x <= highX; x++) {
						if (!level.getChunkSource().isPositionTicking(ChunkPos.pack(x, z))) {
							return false;
						}
					}
				}

				return true;
			});
			for (int z = lowZ; z <= highZ; z++) {
				for (int x = lowX; x <= highX; x++) {
					level.waitForEntities(new ChunkPos(x, z), 0);
				}
			}
		}
	}

	/**
	 * The barrier shell of a copy, as {@code TestInstanceBlockEntity.processStructureBoundary} builds the first's with a
	 * ceiling. The framework places and clears the first copy; the others are ours.
	 */
	static void forEachShellBlock(BlockPos origin, int size, Consumer<BlockPos> each) {
		for (int z = -1; z <= size; z++) {
			for (int y = -1; y <= size; y++) {
				for (int x = -1; x <= size; x++) {
					if (x == -1 || x == size || y == -1 || y == size || z == -1 || z == size) {
						each.accept(origin.offset(x, y, z));
					}
				}
			}
		}
	}

	/** What {@code GameTestInfo}'s cleanup does to the first copy, for the others: entities gone, box and shell air. */
	static void clearCopies(ServerLevel level, Case testCase, int slot) {
		int size = testCase.size();
		for (BlockPos origin : origins(testCase, slot).subList(1, testCase.copies())) {
			AABB box = new AABB(Vec3.atLowerCornerOf(origin), Vec3.atLowerCornerOf(origin.offset(size, size, size))).inflate(1.0);
			for (Entity entity : level.getEntities((Entity) null, box, entity -> true)) {
				entity.discard();
			}

			for (BlockPos pos : BlockPos.betweenClosed(origin, origin.offset(size - 1, size - 1, size - 1))) {
				level.setBlock(pos, Blocks.AIR.defaultBlockState(), Block.UPDATE_CLIENTS);
			}

			forEachShellBlock(origin, size, pos -> level.setBlock(pos, Blocks.AIR.defaultBlockState(), Block.UPDATE_CLIENTS));
		}
	}

	private static boolean isCase(Holder.Reference<GameTestInstance> test) {
		return CASES.stream().anyMatch(testCase -> id(testCase).equals(test.key().identifier()));
	}

	private static GameTestBatch batch(Holder.Reference<GameTestInstance> test, ServerLevel level, int index) {
		// One test per batch: nothing else ticks or draws from the level random while a case runs.
		GameTestInfo info = new GameTestInfo(test, Rotation.NONE, level, RetryOptions.noRetries());
		return GameTestBatchFactory.toGameTestBatch(List.of(info), test.value().batch(), index, Level.OVERWORLD);
	}

	/**
	 * Puts case {@code n} at its slot, and the Java tests after them at the slots past the highest. Every server puts a case
	 * in the same slot, so absolute positions in feedback match.
	 */
	private static final class SlotSpawner implements GameTestRunner.StructureSpawner {
		private int next;

		@Override
		public java.util.Optional<GameTestInfo> spawnStructure(GameTestInfo info) {
			int index = next++;
			int slot = index < CASES.size() ? SLOTS.get(index) : SLOTS.stream().mapToInt(Integer::intValue).max().orElse(-1) + 1 + index - CASES.size();
			BlockPos testPos = new BlockPos(slot % SLOTS_PER_ROW * SLOT_SPACING, SLOT_Y, slot / SLOTS_PER_ROW * SLOT_SPACING);
			if (index < CASES.size()) {
				Case testCase = CASES.get(index);
				testPos = origin(testCase, slot, 0).offset(0, -1, -1);
				forceRing(info.getLevel(), testCase, slot, true);
				for (BlockPos copy : origins(testCase, slot).subList(1, testCase.copies())) {
					forEachShellBlock(copy, testCase.size(), pos -> info.getLevel().setBlockAndUpdate(pos, Blocks.BARRIER.defaultBlockState()));
				}
			}

			info.setTestBlockPos(testPos);

			GameTestInfo placed = info.prepareTestStructure();
			if (placed == null) {
				return java.util.Optional.empty();
			}

			placed.startExecution(1);
			return java.util.Optional.of(placed);
		}
	}
}
