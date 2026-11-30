package dev.azaleajs.gametest;

import java.io.IOException;
import java.io.InputStream;
import java.io.StringReader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.util.Arrays;
import java.util.Comparator;
import java.util.List;
import java.util.Properties;
import java.util.regex.Pattern;
import java.util.stream.Stream;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

/**
 * The case library a jar carries for a server that {@code scripts/gametest.sh} did not start: under {@link #DIR}, the
 * cases, the data pack ({@code files/}), the server.properties they need and the commit it was built from
 * ({@code version.txt}). {@code scripts/gametest.sh jar} builds the one jar both loaders load; either loader unpacks
 * this into its folder and runs it there.
 */
public final class Bundle {
	/** Where the jar keeps it. */
	public static final String DIR = "azaleajs-gametest";
	private static final Logger LOGGER = LoggerFactory.getLogger(Bundle.class);

	private Bundle() {
	}

	/**
	 * The bundle's case library into {@code work}, and its manifest: every case, or those matching
	 * {@code -Dgametest.cases}, sorted as {@code LC_ALL=C sort}, so the same ids get the same slots as
	 * {@code gametest.sh} gives them. Refuses a server.properties the cases cannot run under ({@link #checkProperties}).
	 * Clears the traces of an earlier run ({@code <work>/<side>}).
	 */
	public static void unpack(Path bundle, Path work) throws IOException {
		checkProperties(bundle);
		Path cases = work.resolve("cases");
		deleteTree(cases);
		deleteTree(work.resolve(Platform.get().side()));
		copyTree(bundle.resolve("cases"), cases);
		Files.copy(bundle.resolve("version.txt"), work.resolve("version.txt"), StandardCopyOption.REPLACE_EXISTING);

		List<Pattern> patterns = Stream.of(System.getProperty("gametest.cases", "*").trim().split("\\s+")).map(Bundle::glob).toList();
		List<String> ids;
		try (Stream<Path> files = Files.walk(cases)) {
			ids = files.filter(path -> path.getFileName().toString().endsWith(".case"))
					.map(path -> cases.relativize(path).toString().replace('\\', '/').replaceFirst("\\.case$", ""))
					.sorted(Comparator.comparing(id -> id.getBytes(StandardCharsets.UTF_8), Arrays::compareUnsigned))
					.filter(id -> patterns.stream().anyMatch(pattern -> pattern.matcher(id).matches()))
					.toList();
		}

		StringBuilder manifest = new StringBuilder();
		for (int slot = 0; slot < ids.size(); slot++) {
			manifest.append(ids.get(slot)).append('\t').append(cases.resolve(ids.get(slot) + ".case")).append('\t').append(slot).append('\n');
		}

		Files.writeString(work.resolve("manifest.txt"), manifest);
		Files.copy(cases.resolve("preamble.commands"), work.resolve("preamble.commands"), StandardCopyOption.REPLACE_EXISTING);
		LOGGER.info("{} cases, traces into {}", ids.size(), work.resolve(Platform.get().side()));
	}

	/**
	 * The world the cases are written for (flat, seed 0, creative...): each line of the bundle's server.properties but the
	 * port must be the server's. A server with none yet (a new folder) gets the bundle's, before it reads it. Otherwise the
	 * server stops here, with the file it needs beside its own: a loader that carries on without the plugin (Paper) would
	 * make a world the cases cannot use and wait there.
	 */
	public static void checkProperties(Path bundle) throws IOException {
		Properties wanted = new Properties();
		String bundled = Files.readString(bundle.resolve("server.properties"));
		Path own = Path.of("server.properties");
		if (!Files.exists(own)) {
			Files.writeString(own, bundled);
			LOGGER.info("No server.properties: wrote the one the cases need");
		}

		Properties actual = properties();
		wanted.load(new StringReader(bundled));
		List<String> wrong = wanted.stringPropertyNames().stream().sorted()
				.filter(key -> !wanted.getProperty(key).equals(actual.getProperty(key))).map(key -> key + "=" + wanted.getProperty(key)).toList();
		if (!wrong.isEmpty()) {
			Path needed = Path.of("server.properties.gametest");
			Files.writeString(needed, bundled);
			LOGGER.error("The cases need {} in server.properties, on a world made with them. Start from an empty folder with only "
					+ "the jar (it writes the file itself), or use {} as server.properties and delete the world. Stopping.", wrong, needed.toAbsolutePath());
			System.exit(1);
		}
	}

	/** The server's own server.properties, in its working directory: empty if it has none yet. */
	public static Properties properties() throws IOException {
		Properties properties = new Properties();
		Path own = Path.of("server.properties");
		if (Files.exists(own)) {
			try (InputStream in = Files.newInputStream(own)) {
				properties.load(in);
			}
		}

		return properties;
	}

	/** A shell {@code case} pattern, as {@code gametest.sh} matches ids: {@code *} matches {@code /} too. */
	private static Pattern glob(String glob) {
		StringBuilder regex = new StringBuilder();
		for (char c : glob.toCharArray()) {
			switch (c) {
				case '*' -> regex.append(".*");
				case '?' -> regex.append('.');
				default -> regex.append(Pattern.quote(String.valueOf(c)));
			}
		}

		return Pattern.compile(regex.toString());
	}

	/** {@code from}'s tree under {@code to}; {@code from} may be in the jar's file system. */
	public static void copyTree(Path from, Path to) throws IOException {
		try (Stream<Path> files = Files.walk(from)) {
			for (Path path : (Iterable<Path>) files::iterator) {
				Path target = to.resolve(from.relativize(path).toString());
				if (Files.isDirectory(path)) {
					Files.createDirectories(target);
				} else {
					Files.createDirectories(target.getParent());
					Files.copy(path, target, StandardCopyOption.REPLACE_EXISTING);
				}
			}
		}
	}

	public static void deleteTree(Path path) throws IOException {
		if (!Files.exists(path)) {
			return;
		}

		try (Stream<Path> files = Files.walk(path)) {
			for (Path each : files.sorted(Comparator.reverseOrder()).toList()) {
				Files.delete(each);
			}
		}
	}
}
