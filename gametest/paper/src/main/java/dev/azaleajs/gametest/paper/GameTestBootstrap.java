package dev.azaleajs.gametest.paper;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.FileSystem;
import java.nio.file.FileSystems;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Map;

import io.papermc.paper.plugin.bootstrap.BootstrapContext;
import io.papermc.paper.plugin.bootstrap.PluginBootstrap;
import io.papermc.paper.plugin.lifecycle.event.types.LifecycleEvents;

import net.minecraft.nbt.NbtIo;
import net.minecraft.nbt.NbtUtils;

import dev.azaleajs.gametest.Bundle;
import dev.azaleajs.gametest.Case;
import dev.azaleajs.gametest.CaseRunner;
import dev.azaleajs.gametest.Platform;

/**
 * Runs before Minecraft's own bootstrap, so the cases go in the way vanilla's do: the test functions into
 * {@code test_function} before it freezes, the test instances, the boxes and the case library's data pack as one data
 * pack the server discovers ({@link #writePack}).
 *
 * <p>The work dir is {@code $GAMETEST_DIR} when {@code scripts/gametest.sh} starts the server. Without it, the
 * plugin's folder: the jar's own case library is unpacked there and every case runs (or those matching
 * {@code -Dgametest.cases='redstone/* player/*'}), as {@code gametest.sh} selects them, so the same cases get the
 * same slots ({@link Bundle#unpack}). Its traces land in {@code plugins/azaleajs-gametest/paper/}; that folder is what to
 * send back ({@code scripts/gametest.sh results}).
 */
public final class GameTestBootstrap implements PluginBootstrap {
	/** The box structures: {@code .snbt} for Fabric's GameTest API, which loads them from the mod. */
	private static final List<Integer> BOX_SIZES = List.of(8, 16, 32);

	@Override
	public void bootstrap(BootstrapContext context) {
		Platform.install(new PaperPlatform());
		String env = System.getenv("GAMETEST_DIR");
		Path work;
		try {
			work = env != null ? Path.of(env) : unpack(context);
		} catch (IOException e) {
			throw new UncheckedIOException(e);
		}

		CaseRunner.load(work);
		CaseRunner.registerFunctions();
		context.getLifecycleManager().registerEventHandler(LifecycleEvents.DATAPACK_DISCOVERY.newHandler(event -> {
			try {
				Path pack = writePack(context, context.getDataDirectory().resolve("datapack"));
				event.registrar().discoverPack(pack, "cases", configurer -> configurer.autoEnableOnServerStart(true));
			} catch (IOException e) {
				throw new UncheckedIOException(e);
			}
		}));
	}

	/** The jar's case library into the plugin's folder ({@link Bundle#unpack}). */
	private static Path unpack(BootstrapContext context) throws IOException {
		Path work = context.getDataDirectory();
		try (FileSystem jar = FileSystems.newFileSystem(context.getPluginSource())) {
			Bundle.unpack(jar.getPath(Bundle.DIR), work);
		}

		return work;
	}

	/**
	 * The data pack the server discovers: the case library's own ({@code files/world/datapacks/gametest} in the checkout),
	 * a {@code test_instance} per case and the boxes, written when the server looks for packs (after Minecraft's bootstrap).
	 */
	private static Path writePack(BootstrapContext context, Path pack) throws IOException {
		Bundle.deleteTree(pack);
		try (FileSystem jar = FileSystems.newFileSystem(context.getPluginSource())) {
			Bundle.copyTree(jar.getPath(Bundle.DIR, "files/world/datapacks/gametest"), pack);
			Path data = pack.resolve("data").resolve(CaseRunner.NAMESPACE);
			for (int size : BOX_SIZES) {
				String snbt = Files.readString(jar.getPath("data/" + CaseRunner.NAMESPACE + "/gametest/structure/box" + size + ".snbt"));
				Path box = data.resolve("structure").resolve("box" + size + ".nbt");
				Files.createDirectories(box.getParent());
				try {
					NbtIo.writeCompressed(NbtUtils.snbtToStructure(snbt), box);
				} catch (com.mojang.brigadier.exceptions.CommandSyntaxException e) {
					throw new IOException("box" + size, e);
				}
			}

			for (Case testCase : CaseRunner.cases()) {
				Path instance = data.resolve("test_instance").resolve(testCase.id() + ".json");
				Files.createDirectories(instance.getParent());
				Files.writeString(instance, json(Map.of(
						"type", "\"minecraft:function\"",
						"function", "\"" + CaseRunner.id(testCase) + "\"",
						"environment", "\"minecraft:default\"",
						"structure", "\"" + CaseRunner.NAMESPACE + ":box" + testCase.size() + "\"",
						"max_ticks", String.valueOf(testCase.ticks() + 1),
						"setup_ticks", "0",
						"required", "true")));
			}
		}

		return pack;
	}

	private static String json(Map<String, String> fields) {
		StringBuilder out = new StringBuilder("{");
		fields.entrySet().stream().sorted(Map.Entry.comparingByKey())
				.forEach(entry -> out.append(out.length() > 1 ? ", " : "").append('"').append(entry.getKey()).append("\": ").append(entry.getValue()));
		return out.append("}\n").toString();
	}
}
