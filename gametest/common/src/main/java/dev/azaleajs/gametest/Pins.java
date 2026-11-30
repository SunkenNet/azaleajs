package dev.azaleajs.gametest;

import java.util.concurrent.atomic.AtomicInteger;

import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.MinecraftServer;
import net.minecraft.world.level.block.entity.EnchantingTableBlockEntity;
import net.minecraft.world.level.storage.ServerLevelData;

/**
 * Takes the wall clock and the process's entropy out of a case, so that two runs of the same case are the same run.
 * Vanilla seeds the level random, the random tick LCG and every entity's random from {@code System.nanoTime()}.
 */
public final class Pins {
	/** The game time every case starts at: daylight sensors, beacons and the like act on {@code gameTime % n}. */
	public static final long GAME_TIME = 1_000_000L;
	/** The entity id counter at every case start: items and others act on {@code (tickCount + getId()) % n}. */
	public static final int ENTITY_ID = 1_000_000;
	/** The last map id at every case start, a fresh world's: the first map a case makes is map 0. */
	public static final int LAST_MAP_ID = -1;
	private static final long UNIQUE_SEED_MULTIPLIER = 1181783497276652981L;

	private static volatile Thread serverThread;
	private static long uniqueSeed;
	/** Entity ids taken off the server thread since the pins (generation): when they are taken decides every later id. */
	private static final AtomicInteger OFF_THREAD_IDS = new AtomicInteger();

	private Pins() {
	}

	public static void apply(MinecraftServer server, ServerLevel level, long seed) {
		// A class initializer that takes a unique seed (EnchantingTableBlockEntity's static RANDOM, the only one) runs
		// before the pins: else the first case in a JVM to place an enchanting table takes a seed there, and every
		// entity after it gets the next one's UUID and random (blocks/coverage/mobs_path_over_blocks).
		try {
			Class.forName(EnchantingTableBlockEntity.class.getName(), true, EnchantingTableBlockEntity.class.getClassLoader());
		} catch (ClassNotFoundException e) {
			throw new IllegalStateException(e);
		}
		((ServerLevelData) level.getLevelData()).setGameTime(GAME_TIME);
		// The preamble's `weather clear` stops the rain; this stops the last case's rain from still fading out.
		level.setRainLevel(0.0F);
		level.setThunderLevel(0.0F);
		Platform platform = Platform.get();
		platform.entityCounter().set(ENTITY_ID);
		// What the last case left that the next would read: the map id counter (saved data), and the sleepers counted
		// when its last player left. ServerLevel only recounts while someone is on, so the next case's first player
		// would be told "0/1 players sleeping" on joining.
		platform.setLastMapId(server, LAST_MAP_ID);
		platform.clearSleepers(level);
		// The overworld only, where the cases run. The other dimensions keep the randoms they were made with: their
		// LCG starts from ThreadLocalRandom, and what draws from JDK randoms stays nondeterministic, as in vanilla.
		level.getRandom().setSeed(seed);
		platform.setRandValue(level, (int) seed);
		platform.pinExtra(level, seed);
		uniqueSeed = seed | 1L;
		serverThread = server.getRunningThread();
		OFF_THREAD_IDS.set(0);
	}

	/** {@code ServerLevel.getNextEntityId()}: counted when another thread than the server's takes an id. */
	public static void countEntityId() {
		Thread server = serverThread;
		if (server != null && Thread.currentThread() != server) {
			OFF_THREAD_IDS.incrementAndGet();
		}
	}

	/** Ids taken off the server thread since the pins. */
	public static int offThreadIds() {
		return OFF_THREAD_IDS.get();
	}

	/**
	 * {@code RandomSupport.generateUniqueSeed()} on the server thread once a case has started, else null for the server's
	 * own. Fabric's mixin returns it in place of vanilla's; Paper's agent hook in place of the value Paper computed.
	 */
	public static Long nextUniqueSeed() {
		if (Thread.currentThread() != serverThread) {
			return null;
		}

		uniqueSeed *= UNIQUE_SEED_MULTIPLIER;
		return uniqueSeed;
	}
}
