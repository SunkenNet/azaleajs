package dev.azaleajs.gametest.fabric;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.Path;
import java.util.Optional;

import net.minecraft.server.MinecraftServer;

import net.fabricmc.api.EnvType;
import net.fabricmc.api.ModInitializer;
import net.fabricmc.fabric.api.event.lifecycle.v1.ServerLifecycleEvents;
import net.fabricmc.loader.api.FabricLoader;

import dev.azaleajs.gametest.Bundle;
import dev.azaleajs.gametest.CaseRunner;
import dev.azaleajs.gametest.Platform;

/**
 * The Fabric loader of the case library: vanilla's oracle. The built-in registries take writes until mod initialization
 * ends, the test instances go in from {@code FabricGameTestModInitializerMixin} as the dynamic registries freeze, and the
 * cases start once the server has.
 *
 * <p>The work dir is {@code $GAMETEST_DIR} when {@code scripts/gametest.sh} starts the server. Without it, on a
 * dedicated server whose jar carries the case library ({@code scripts/gametest.sh jar}, the one jar Paper loads too),
 * {@code azaleajs-gametest/} in the server's folder, as Paper's plugin folder: the library is unpacked there
 * ({@link Bundle#unpack}), its data pack goes into the world, and the traces land in {@code azaleajs-gametest/vanilla/}.
 * Otherwise (this project's own jar, or a client) the mod does nothing.
 */
public final class GameTestMod implements ModInitializer {
	private static final String MOD_ID = "azaleajs_gametest";
	/** The folder of a run not started by {@code gametest.sh}: the name of Paper's plugin folder. */
	private static final String FOLDER = "azaleajs-gametest";
	/** The running server ({@code DataPackCommandMixin}): null before it starts and after it stops. */
	private static volatile MinecraftServer server;

	@Override
	public void onInitialize() {
		Platform.install(new FabricPlatform());
		String dir = System.getenv("GAMETEST_DIR");
		Path work;
		if (dir != null) {
			work = Path.of(dir);
		} else {
			FabricLoader loader = FabricLoader.getInstance();
			Optional<Path> bundle = loader.getModContainer(MOD_ID).flatMap(mod -> mod.findPath(Bundle.DIR));
			if (bundle.isEmpty() || loader.getEnvironmentType() != EnvType.SERVER) {
				return;
			}

			work = loader.getGameDir().resolve(FOLDER);
			try {
				Bundle.unpack(bundle.get(), work);
				installDataPack(bundle.get(), loader.getGameDir());
			} catch (IOException e) {
				throw new UncheckedIOException(e);
			}
		}

		CaseRunner.load(work);

		CaseRunner.registerFunctions();
		ServerLifecycleEvents.SERVER_STARTING.register(s -> server = s);
		ServerLifecycleEvents.SERVER_STOPPED.register(s -> server = null);
		ServerLifecycleEvents.SERVER_STARTED.register(CaseRunner::runAll);
	}

	/** The server the case library runs on, null outside a run. */
	public static MinecraftServer server() {
		return server;
	}

	/**
	 * The case library's data pack into the world's {@code datapacks/}, where {@code gametest.sh} copies {@code gametest/files}
	 * to: the new world the cases need enables it as it is made.
	 */
	private static void installDataPack(Path bundle, Path gameDir) throws IOException {
		String level = Bundle.properties().getProperty("level-name", "world");
		Path pack = gameDir.resolve(level).resolve("datapacks").resolve("gametest");
		Bundle.deleteTree(pack);
		Bundle.copyTree(bundle.resolve("files/world/datapacks/gametest"), pack);
	}
}
