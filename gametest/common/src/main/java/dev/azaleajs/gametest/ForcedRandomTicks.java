package dev.azaleajs.gametest;

import java.util.Comparator;
import java.util.List;
import java.util.TreeSet;

import net.minecraft.core.BlockPos;
import net.minecraft.server.level.ServerLevel;
import net.minecraft.util.RandomSource;
import net.minecraft.world.level.ChunkPos;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.level.chunk.LevelChunk;
import net.minecraft.world.level.material.FluidState;

/**
 * A case's {@code random-ticks <every>}: every {@code every} game ticks, each randomly ticking block and fluid in the box gets
 * one random tick, at the end of {@code ServerLevel.tickChunk} for its chunk (Fabric's {@code ServerLevelMixin}; a loader
 * without mixins runs them at the start of the case's tick, {@link Platform#forcedRandomTicksInChunkTick}). So the forced
 * ticks run where the level's own do, on whatever thread ticks that chunk, and what they decide does not depend on the
 * position LCG or on how many draws came before: before each position the level random and the position LCG are seeded
 * from the case seed, the tick and the position relative to the box ({@link #seed}).
 *
 * Within a chunk the positions go copy by copy, then z, y, x as {@code BlockPos.betweenClosed}; across chunks the order
 * is the server's own, so a case should not let the forced ticks of two chunks read each other's writes in one tick.
 */
public final class ForcedRandomTicks {
	private record Armed(ServerLevel level, List<BlockPos> origins, int size, int every, long seed) {
	}

	private static volatile Armed armed;

	private ForcedRandomTicks() {
	}

	static void arm(ServerLevel level, List<BlockPos> origins, Case testCase) {
		armed = new Armed(level, List.copyOf(origins), testCase.size(), testCase.randomTicks(), testCase.seed());
	}

	static void disarm() {
		armed = null;
	}

	/** The seed of position {@code (x, y, z)} of the box at forced round {@code n}. {@code GameTestCases.forcedSeed}. */
	static long seed(long caseSeed, long n, int x, int y, int z) {
		return caseSeed ^ n * 0x9E3779B97F4A7C15L ^ (long) (x | y << 10 | z << 20) * 0xC2B2AE3D27D4EB4FL;
	}

	/**
	 * Every chunk the boxes touch, z then x, as if each ticked now: where the loader has no hook in {@code tickChunk}
	 * ({@link Platform#forcedRandomTicksInChunkTick}), at the start of the case's tick, at the same game time.
	 */
	static void tickBoxes(ServerLevel level) {
		Armed a = armed;
		if (a == null || a.level != level) {
			return;
		}

		TreeSet<Long> chunks = new TreeSet<>(Comparator.comparingInt((Long pos) -> ChunkPos.getZ(pos)).thenComparingInt(ChunkPos::getX));
		for (BlockPos origin : a.origins) {
			for (int z = origin.getZ() >> 4; z <= origin.getZ() + a.size - 1 >> 4; z++) {
				for (int x = origin.getX() >> 4; x <= origin.getX() + a.size - 1 >> 4; x++) {
					chunks.add(ChunkPos.pack(x, z));
				}
			}
		}

		for (long pos : chunks) {
			tickChunk(level, level.getChunk(ChunkPos.getX(pos), ChunkPos.getZ(pos)));
		}
	}

	/** At the end of {@code tickChunk(chunk, tickSpeed)}. */
	public static void tickChunk(ServerLevel level, LevelChunk chunk) {
		Armed a = armed;
		if (a == null || a.level != level) {
			return;
		}

		long n = level.getGameTime() - Pins.GAME_TIME;
		if (n <= 0 || n % a.every != 0) {
			return;
		}

		ChunkPos chunkPos = chunk.getPos();
		for (BlockPos origin : a.origins) {
			int lowX = Math.max(origin.getX(), chunkPos.getMinBlockX());
			int highX = Math.min(origin.getX() + a.size - 1, chunkPos.getMaxBlockX());
			int lowZ = Math.max(origin.getZ(), chunkPos.getMinBlockZ());
			int highZ = Math.min(origin.getZ() + a.size - 1, chunkPos.getMaxBlockZ());
			for (int z = lowZ; z <= highZ; z++) {
				for (int y = origin.getY(); y < origin.getY() + a.size; y++) {
					for (int x = lowX; x <= highX; x++) {
						BlockPos pos = new BlockPos(x, y, z);
						BlockState blockState = level.getBlockState(pos);
						FluidState fluidState = blockState.getFluidState();
						boolean blockTicks = blockState.isRandomlyTicking();
						boolean fluidTicks = fluidState.isRandomlyTicking();
						if (!blockTicks && !fluidTicks) {
							continue;
						}

						long seed = seed(a.seed, n, x - origin.getX(), y - origin.getY(), z - origin.getZ());
						RandomSource random = level.getRandom();
						random.setSeed(seed);
						Platform.get().setRandValue(level, (int) (seed >>> 32));
						// As tickChunk: the fluid of the state read before the block's tick.
						if (blockTicks) {
							blockState.randomTick(level, pos, random);
						}

						if (fluidTicks) {
							fluidState.randomTick(level, pos, random);
						}
					}
				}
			}
		}
	}
}
