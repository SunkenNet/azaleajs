package dev.azaleajs.gametest;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.Set;

/** One parsed {@code .case} file. The grammar is in gametest/README.md. */
public record Case(String id, int size, int ticks, long seed, int dumpEvery, int randomTicks, Place place, int copies, Forceload forceload,
		ForceloadIn forceloadIn, List<Line> lines) {
	private static final Set<Integer> SIZES = Set.of(8, 16, 32);
	/** {@code copies} at most. */
	public static final int COPIES_MAX = 4;
	/** How far a {@code forceload} area may reach from the box, in blocks on each axis. */
	public static final int FORCELOAD_REACH_MAX = 512;

	/**
	 * {@code forceload <x0> <z0> <x1> <z1>}: blocks relative to each copy's box corner whose chunks are forced and ticking
	 * before tick 0 and released after the case, as the box's are. For what a case does past its box: a far write.
	 */
	public record Forceload(int x0, int z0, int x1, int z1) {
	}

	/** A {@code forceload-in} area's widest side, in blocks. */
	public static final int FORCELOAD_IN_SPAN_MAX = 512;

	/**
	 * {@code forceload-in <dimension> <x0> <z0> <x1> <z1>}: blocks of another dimension whose chunks are forced and ticking
	 * before tick 0 and released after the case, so what generating them makes (the End's crystals) is made before the pins.
	 * For a case that goes there. Absolute, or with {@code relative} ({@code ~} on all four) from the box corner where
	 * {@code execute in <dimension>} puts it: scaled by the teleport scale, so a Nether portal's exit lies at {@code ~ ~}.
	 */
	public record ForceloadIn(String dimension, int x0, int z0, int x1, int z1, boolean relative) {
	}

	public record Line(int tick, String text) {
	}

	/**
	 * {@code place}: where a box stands in its slot. {@code middle} (the default) puts it at block 48 of its 128-block slot
	 * on both axes, so the box and its player ring are chunks of one 128-block region (8 chunks); {@code slot} at the
	 * slot's corner; {@code corner} centred on the slot's corner, a corner of four regions.
	 */
	public enum Place {
		MIDDLE, SLOT, CORNER
	}

	/** Whether the case has mock players: its chunks are settled first, and its players tick every tick. */
	public boolean usesPlayers() {
		return lines.stream().anyMatch(line -> line.text().startsWith("player "));
	}

	public static Case parse(String id, Path file) throws IOException {
		int size = 8;
		int ticks = -1;
		long seed = 1;
		int dumpEvery = 0;
		int randomTicks = 0;
		Place place = Place.MIDDLE;
		int copies = 1;
		Forceload forceload = null;
		ForceloadIn forceloadIn = null;
		List<Line> lines = new ArrayList<>();

		for (String raw : Files.readAllLines(file)) {
			String text = raw.strip();
			if (text.isEmpty() || text.startsWith("#")) {
				continue;
			}

			int space = text.indexOf(' ');
			if (space < 0) {
				throw new IllegalArgumentException(file + ": expected '<key> <value>' or '<tick> <action>': " + text);
			}

			String head = text.substring(0, space);
			String rest = text.substring(space + 1).strip();
			switch (head) {
				case "size" -> size = Integer.parseInt(rest);
				case "ticks" -> ticks = Integer.parseInt(rest);
				case "seed" -> seed = Long.parseLong(rest);
				case "dump-every" -> dumpEvery = Integer.parseInt(rest);
				case "random-ticks" -> randomTicks = Integer.parseInt(rest);
				case "place" -> place = switch (rest) {
					case "middle" -> Place.MIDDLE;
					case "slot" -> Place.SLOT;
					case "corner" -> Place.CORNER;
					default -> throw new IllegalArgumentException(file + ": place must be middle, slot or corner: " + rest);
				};
				case "copies" -> copies = Integer.parseInt(rest);
				case "forceload" -> {
					String[] parts = rest.split("\\s+");
					if (parts.length != 4) {
						throw new IllegalArgumentException(file + ": forceload takes <x0> <z0> <x1> <z1>: " + rest);
					}

					forceload = new Forceload(Integer.parseInt(parts[0]), Integer.parseInt(parts[1]), Integer.parseInt(parts[2]), Integer.parseInt(parts[3]));
				}
				case "forceload-in" -> {
					String[] parts = rest.split("\\s+");
					if (parts.length != 5 || net.minecraft.resources.Identifier.tryParse(parts[0]) == null) {
						throw new IllegalArgumentException(file + ": forceload-in takes <dimension> <x0> <z0> <x1> <z1>: " + rest);
					}

					// All four relative (`~`, `~-16`) or none.
					int relativeCount = 0;
					int[] area = new int[4];
					for (int i = 0; i < 4; i++) {
						String word = parts[i + 1];
						boolean relative = word.startsWith("~");
						relativeCount += relative ? 1 : 0;
						String number = relative ? word.substring(1) : word;
						area[i] = relative && number.isEmpty() ? 0 : Integer.parseInt(number);
					}

					if (relativeCount != 0 && relativeCount != 4) {
						throw new IllegalArgumentException(file + ": forceload-in's corners are all relative (~) or all absolute: " + rest);
					}

					forceloadIn = new ForceloadIn(parts[0], area[0], area[1], area[2], area[3], relativeCount == 4);
				}
				// Read by scripts/gametest-compare.py: packets whose bytes vanilla does not repeat in this case.
				case "volatile-packets" -> {
				}
				default -> lines.add(new Line(Integer.parseInt(head), rest));
			}
		}

		if (ticks < 0) {
			throw new IllegalArgumentException(file + ": no 'ticks' line");
		}

		if (!SIZES.contains(size)) {
			throw new IllegalArgumentException(file + ": size must be 8, 16 or 32");
		}

		if (randomTicks < 0) {
			throw new IllegalArgumentException(file + ": random-ticks must be 0 (off) or more");
		}

		if (copies < 1 || copies > COPIES_MAX) {
			throw new IllegalArgumentException(file + ": copies must be 1 to " + COPIES_MAX);
		}

		if (forceload != null && (forceload.x0() > forceload.x1() || forceload.z0() > forceload.z1()
				|| Math.max(Math.max(Math.abs(forceload.x0()), Math.abs(forceload.x1())), Math.max(Math.abs(forceload.z0()), Math.abs(forceload.z1()))) > FORCELOAD_REACH_MAX)) {
			throw new IllegalArgumentException(file + ": forceload is <x0> <z0> <x1> <z1>, low before high, within " + FORCELOAD_REACH_MAX + " blocks of the box");
		}

		if (forceloadIn != null && (forceloadIn.x0() > forceloadIn.x1() || forceloadIn.z0() > forceloadIn.z1()
				|| forceloadIn.x1() - forceloadIn.x0() > FORCELOAD_IN_SPAN_MAX || forceloadIn.z1() - forceloadIn.z0() > FORCELOAD_IN_SPAN_MAX)) {
			throw new IllegalArgumentException(file + ": forceload-in is <dimension> <x0> <z0> <x1> <z1>, low before high, at most " + FORCELOAD_IN_SPAN_MAX + " blocks a side");
		}

		for (Line line : lines) {
			if (copies > 1 && line.text().startsWith("player ")) {
				throw new IllegalArgumentException(file + ": a case with copies has no mock players");
			}

			if (line.tick() < 0 || line.tick() > ticks) {
				throw new IllegalArgumentException(file + ": tick outside 0.." + ticks + ": " + line.text());
			}
		}

		return new Case(id, size, ticks, seed, dumpEvery, randomTicks, place, copies, forceload, forceloadIn, List.copyOf(lines));
	}
}
