// Writes the vanilla 26.4.1 fixtures the world package tests read: a chunk data
// payload encoded by the server's own ClientboundLevelChunkPacketData codec,
// with sections, palettes and heightmaps built by the server's classes, and
// SimpleBitStorage packing vectors with its magic divide table.
//
// Run it with JDK 25 on the unpacked server classpath (cmd/gen unpacks the
// bundler into its cache), from go/internal/world:
//
//   java -cp "$(find ~/.cache/azaleajs/gen/jar-* -name '*.jar' | paste -sd:)" \
//       testdata/fixturegen/ChunkFixture.java testdata

import com.google.gson.GsonBuilder;
import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import io.netty.buffer.Unpooled;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.EnumMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import net.minecraft.SharedConstants;
import net.minecraft.core.IdMapper;
import net.minecraft.core.RegistryAccess;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.core.registries.Registries;
import net.minecraft.data.registries.VanillaRegistries;
import net.minecraft.nbt.CompoundTag;
import net.minecraft.network.FriendlyByteBuf;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.network.protocol.game.ClientboundLevelChunkPacketData;
import net.minecraft.server.Bootstrap;
import net.minecraft.util.Mth;
import net.minecraft.util.SimpleBitStorage;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.Blocks;
import net.minecraft.world.level.block.SlabBlock;
import net.minecraft.world.level.block.entity.BlockEntityType;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.level.chunk.LevelChunkSection;
import net.minecraft.world.level.chunk.PalettedContainer;
import net.minecraft.world.level.chunk.Strategy;
import net.minecraft.world.level.levelgen.Heightmap;

public class ChunkFixture {
    static final int MIN_Y = -64;
    static final int HEIGHT = 384;
    static final int SECTIONS = HEIGHT / 16;

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        Path out = Path.of(args[0]);

        writeBitStorage(out.resolve("bitstorage_26.4.1.json"));

        int biomeCount = (int) VanillaRegistries.createWorldLookup()
            .lookupOrThrow(Registries.BIOME).listElementIds().count();
        IdMapper<Integer> biomes = new IdMapper<>();
        for (int i = 0; i < biomeCount; i++) {
            biomes.add(Integer.valueOf(i));
        }
        Strategy<BlockState> blockStrategy = Strategy.createForBlockStates(Block.BLOCK_STATE_REGISTRY);
        Strategy<Integer> biomeStrategy = Strategy.createForBiomes(biomes);

        LevelChunkSection[] sections = new LevelChunkSection[SECTIONS];
        for (int s = 0; s < SECTIONS; s++) {
            sections[s] = buildSection(s, blockStrategy, biomeStrategy, biomeCount);
        }

        FriendlyByteBuf buffer = new FriendlyByteBuf(Unpooled.buffer());
        JsonArray sectionsJson = new JsonArray();
        for (int s = 0; s < SECTIONS; s++) {
            LevelChunkSection section = sections[s];
            int start = buffer.writerIndex();
            section.write(buffer);
            JsonObject o = new JsonObject();
            o.addProperty("start", start);
            o.addProperty("end", buffer.writerIndex());
            o.addProperty("statesBits", section.getStates().bitsPerEntry());
            o.addProperty("biomesBits", ((PalettedContainer<?>) section.getBiomes()).bitsPerEntry());
            long hash = 0xcbf29ce484222325L;
            int nonAir = 0;
            for (int y = 0; y < 16; y++) {
                for (int z = 0; z < 16; z++) {
                    for (int x = 0; x < 16; x++) {
                        BlockState state = section.getBlockState(x, y, z);
                        hash = fnv(hash, Block.BLOCK_STATE_REGISTRY.getId(state));
                        if (!state.isAir()) {
                            nonAir++;
                        }
                    }
                }
            }
            o.addProperty("statesHash", Long.toUnsignedString(hash));
            o.addProperty("nonAir", nonAir);
            JsonArray biomeIds = new JsonArray();
            // one biome a block: every fifth of them, and the last
            for (int i = 0; i < 4096; i += i + 5 < 4096 || i == 4095 ? 5 : 4095 - i) {
                biomeIds.add(biomesOf(section).get(i & 15, i >> 8, i >> 4 & 15));
            }
            o.add("biomes", biomeIds);
            sectionsJson.add(o);
        }
        byte[] sectionBytes = new byte[buffer.writerIndex()];
        buffer.getBytes(0, sectionBytes);

        Map<Heightmap.Types, long[]> heightmaps = new EnumMap<>(Heightmap.Types.class);
        JsonObject heightmapsJson = new JsonObject();
        int bits = Mth.ceillog2(HEIGHT + 1);
        for (Heightmap.Types type : Heightmap.Types.values()) {
            if (!type.sendToClient()) {
                continue;
            }
            SimpleBitStorage storage = new SimpleBitStorage(bits, 256);
            JsonArray heights = new JsonArray();
            for (int z = 0; z < 16; z++) {
                for (int x = 0; x < 16; x++) {
                    int height = MIN_Y;
                    for (int y = MIN_Y + HEIGHT - 1; y >= MIN_Y; y--) {
                        int s = (y - MIN_Y) >> 4;
                        BlockState state = sections[s].getBlockState(x, y & 15, z);
                        if (type.isOpaque().test(state)) {
                            height = y + 1;
                            break;
                        }
                    }
                    storage.set(x + z * 16, height - MIN_Y);
                    heights.add(height);
                }
            }
            heightmaps.put(type, storage.getRaw());
            heightmapsJson.add(type.getSerializationKey(), heights);
        }

        CompoundTag signTag = new CompoundTag();
        signTag.putBoolean("is_waxed", true);
        signTag.putString("note", "fixture");
        List<Object> blockEntities = new ArrayList<>();
        JsonArray blockEntitiesJson = new JsonArray();
        blockEntities.add(blockEntity(blockEntitiesJson, 1, 2, -60, blockEntityType("chest"), Optional.empty()));
        blockEntities.add(blockEntity(blockEntitiesJson, 15, 0, 100, blockEntityType("sign"), Optional.of(signTag)));

        Constructor<ClientboundLevelChunkPacketData> dataCtor = ClientboundLevelChunkPacketData.class
            .getDeclaredConstructor(Map.class, byte[].class, List.class);
        dataCtor.setAccessible(true);
        ClientboundLevelChunkPacketData data = dataCtor.newInstance(heightmaps, sectionBytes, blockEntities);
        RegistryAccess access = RegistryAccess.fromRegistryOfRegistries(BuiltInRegistries.REGISTRY);
        RegistryFriendlyByteBuf wire = new RegistryFriendlyByteBuf(Unpooled.buffer(), access);
        ClientboundLevelChunkPacketData.STREAM_CODEC.encode(wire, data);
        byte[] payload = new byte[wire.writerIndex()];
        wire.getBytes(0, payload);

        RegistryFriendlyByteBuf reread = new RegistryFriendlyByteBuf(Unpooled.wrappedBuffer(payload), access);
        ClientboundLevelChunkPacketData decoded = ClientboundLevelChunkPacketData.STREAM_CODEC.decode(reread);
        RegistryFriendlyByteBuf again = new RegistryFriendlyByteBuf(Unpooled.buffer(), access);
        ClientboundLevelChunkPacketData.STREAM_CODEC.encode(again, decoded);
        byte[] payloadAgain = new byte[again.writerIndex()];
        again.getBytes(0, payloadAgain);
        if (!java.util.Arrays.equals(payload, payloadAgain) || reread.readableBytes() != 0) {
            throw new IllegalStateException("the payload does not round-trip through the vanilla codec");
        }

        @SuppressWarnings({"unchecked", "rawtypes"})
        LevelChunkSection check = new LevelChunkSection(
            new PalettedContainer<>(Blocks.AIR.defaultBlockState(), blockStrategy),
            (PalettedContainer) new PalettedContainer<>(Integer.valueOf(0), biomeStrategy));
        FriendlyByteBuf readBack = new FriendlyByteBuf(Unpooled.wrappedBuffer(sectionBytes));
        for (int s = 0; s < SECTIONS; s++) {
            check.read(readBack);
        }

        JsonObject root = new JsonObject();
        root.addProperty("version", SharedConstants.getCurrentVersion().name());
        root.addProperty("protocol", SharedConstants.getProtocolVersion());
        root.addProperty("stateCount", Block.BLOCK_STATE_REGISTRY.size());
        root.addProperty("biomeCount", biomeCount);
        root.addProperty("minY", MIN_Y);
        root.addProperty("height", HEIGHT);
        root.addProperty("payloadLength", payload.length);
        root.addProperty("bufferLength", sectionBytes.length);
        root.add("sections", sectionsJson);
        root.add("heightmaps", heightmapsJson);
        root.add("blockEntities", blockEntitiesJson);
        JsonArray probes = new JsonArray();
        int[][] probePositions = {
            {0, -64, 0}, {5, -63, 7}, {15, -49, 15}, {3, -40, 4}, {8, -20, 8}, {1, -10, 9},
            {3, 0, 5}, {4, 1, 5}, {7, 2, 7}, {0, 16, 0}, {9, 100, 9}, {2, 200, 3}, {15, 319, 15},
        };
        for (int[] p : probePositions) {
            int s = (p[1] - MIN_Y) >> 4;
            BlockState state = sections[s].getBlockState(p[0], p[1] & 15, p[2]);
            JsonObject probe = new JsonObject();
            probe.addProperty("x", p[0]);
            probe.addProperty("y", p[1]);
            probe.addProperty("z", p[2]);
            probe.addProperty("state", Block.BLOCK_STATE_REGISTRY.getId(state));
            probe.addProperty("name", state.toString());
            probes.add(probe);
        }
        root.add("probes", probes);

        Files.write(out.resolve("chunk_26.4.1.bin"), payload);
        Files.writeString(out.resolve("chunk_26.4.1.json"),
            new GsonBuilder().setPrettyPrinting().create().toJson(root) + "\n");
    }

    @SuppressWarnings({"unchecked", "rawtypes"})
    static PalettedContainer<Integer> biomesOf(LevelChunkSection section) {
        return (PalettedContainer) section.getBiomes();
    }

    static BlockEntityType<?> blockEntityType(String path) {
        for (BlockEntityType<?> type : BuiltInRegistries.BLOCK_ENTITY_TYPE) {
            if (BuiltInRegistries.BLOCK_ENTITY_TYPE.getKey(type).getPath().equals(path)) {
                return type;
            }
        }
        throw new IllegalArgumentException(path);
    }

    static long fnv(long hash, int value) {
        for (int i = 0; i < 4; i++) {
            hash ^= (value >>> (8 * i)) & 0xff;
            hash *= 0x100000001b3L;
        }
        return hash;
    }

    static Object blockEntity(JsonArray json, int x, int z, int y, BlockEntityType<?> type,
            Optional<CompoundTag> tag) throws Exception {
        Class<?> info = Class.forName(
            "net.minecraft.network.protocol.game.ClientboundLevelChunkPacketData$BlockEntityInfo");
        Constructor<?> ctor = info.getDeclaredConstructor(byte.class, short.class, BlockEntityType.class, Optional.class);
        ctor.setAccessible(true);
        byte packed = (byte) ((x & 15) << 4 | (z & 15));
        JsonObject o = new JsonObject();
        o.addProperty("packedXZ", packed & 0xff);
        o.addProperty("y", y);
        o.addProperty("type", BuiltInRegistries.BLOCK_ENTITY_TYPE.getId(type));
        o.addProperty("name", BuiltInRegistries.BLOCK_ENTITY_TYPE.getKey(type).toString());
        o.addProperty("hasTag", tag.isPresent());
        json.add(o);
        return ctor.newInstance(packed, (short) y, type, tag);
    }

    @SuppressWarnings({"unchecked", "rawtypes"})
    static LevelChunkSection buildSection(int s, Strategy<BlockState> blockStrategy, Strategy<Integer> biomeStrategy,
            int biomeCount) {
        int baseY = MIN_Y + s * 16;
        PalettedContainer<BlockState> states = switch (s) {
            case 4 -> new PalettedContainer<>(Blocks.STONE.defaultBlockState(), blockStrategy);
            case 5 -> new PalettedContainer<>(Blocks.WATER.defaultBlockState(), blockStrategy);
            default -> new PalettedContainer<>(Blocks.AIR.defaultBlockState(), blockStrategy);
        };
        PalettedContainer<Integer> biomeContainer = new PalettedContainer<>(Integer.valueOf(s % biomeCount), biomeStrategy);
        LevelChunkSection section = new LevelChunkSection(states, (PalettedContainer) biomeContainer);
        int stateCount = Block.BLOCK_STATE_REGISTRY.size();
        for (int y = 0; y < 16; y++) {
            for (int z = 0; z < 16; z++) {
                for (int x = 0; x < 16; x++) {
                    int i = (y * 16 + z) * 16 + x;
                    BlockState state = switch (s) {
                        case 0 -> y == 0 ? Blocks.BEDROCK.defaultBlockState() : Blocks.STONE.defaultBlockState();
                        case 1 -> Block.BLOCK_STATE_REGISTRY.byId(1 + (i * 31) % 40);
                        case 2 -> Block.BLOCK_STATE_REGISTRY.byId((i * 7919) % stateCount);
                        case 3 -> Block.BLOCK_STATE_REGISTRY.byId(1 + (i * 13) % 200);
                        case 4, 5 -> null;
                        case 6 -> y < 4 ? Blocks.DIRT.defaultBlockState()
                            : y == 4 ? Blocks.GRASS_BLOCK.defaultBlockState()
                            : (x == 3 && z == 5 && y < 9) ? Blocks.OAK_LOG.defaultBlockState()
                            : (y >= 9 && y < 12 && Math.abs(x - 3) <= 1 && Math.abs(z - 5) <= 1)
                                ? Blocks.OAK_LEAVES.defaultBlockState()
                            : (x == 10 && z == 10 && y == 5)
                                ? Blocks.OAK_SLAB.defaultBlockState().setValue(SlabBlock.WATERLOGGED, true)
                            : (x == 12 && y == 5) ? Blocks.TORCH.defaultBlockState()
                            : null;
                        case 10 -> (x == 9 && z == 9 && y == 4) ? Blocks.GLASS.defaultBlockState() : null;
                        case 16 -> (x == 2 && z == 3 && y == 8) ? Blocks.OAK_LEAVES.defaultBlockState() : null;
                        case 23 -> (x == 15 && z == 15 && y == 15) ? Blocks.STONE.defaultBlockState() : null;
                        default -> null;
                    };
                    if (state != null) {
                        section.setBlockState(x, y, z, state, false);
                    }
                }
            }
        }
        for (int y = 0; y < 16; y++) {
            for (int z = 0; z < 16; z++) {
                for (int x = 0; x < 16; x++) {
                    int i = (y * 16 + z) * 16 + x;
                    Integer biome = switch (s) {
                        case 1 -> i % 2;
                        case 2 -> 1 + i % 4;
                        case 3 -> 2 + i % 7;
                        case 4 -> (i * 5) % biomeCount;
                        default -> null;
                    };
                    if (biome != null) {
                        biomeContainer.set(x, y, z, biome);
                    }
                }
            }
        }
        section.recalcBlockCounts();
        return section;
    }

    static void writeBitStorage(Path path) throws Exception {
        Field magicField = SimpleBitStorage.class.getDeclaredField("MAGIC");
        magicField.setAccessible(true);
        int[] magic = (int[]) magicField.get(null);
        JsonObject root = new JsonObject();
        JsonArray magicJson = new JsonArray();
        for (int m : magic) {
            magicJson.add(m);
        }
        root.add("magic", magicJson);
        JsonArray vectors = new JsonArray();
        for (int bits = 1; bits <= 32; bits++) {
            int size = bits <= 8 ? 4096 : 77;
            long mask = bits == 32 ? 0x7fffffffL : (1L << bits) - 1L;
            SimpleBitStorage storage = new SimpleBitStorage(bits, size);
            JsonArray values = new JsonArray();
            for (int i = 0; i < size; i++) {
                int value = (int) (((long) i * 0x9E3779B1L + bits * 7L) & mask);
                storage.set(i, value);
                values.add(Integer.toUnsignedLong(value));
            }
            JsonArray raw = new JsonArray();
            for (long word : storage.getRaw()) {
                raw.add(Long.toHexString(word));
            }
            JsonObject vector = new JsonObject();
            vector.addProperty("bits", bits);
            vector.addProperty("size", size);
            vector.add("values", values);
            vector.add("raw", raw);
            vectors.add(vector);
        }
        root.add("vectors", vectors);
        Files.writeString(path, new GsonBuilder().create().toJson(root) + "\n");
    }
}
