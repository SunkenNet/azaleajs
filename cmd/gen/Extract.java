import com.google.gson.stream.JsonWriter;
import java.io.IOException;
import java.io.Writer;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.lang.reflect.ParameterizedType;
import java.lang.reflect.Type;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.OptionalInt;
import java.util.TreeMap;
import net.minecraft.SharedConstants;
import net.minecraft.core.BlockPos;
import net.minecraft.core.Holder;
import net.minecraft.core.Rotations;
import net.minecraft.core.particles.ParticleOptions;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.network.chat.Component;
import net.minecraft.network.syncher.EntityDataAccessor;
import net.minecraft.network.syncher.EntityDataSerializer;
import net.minecraft.network.syncher.EntityDataSerializers;
import net.minecraft.network.syncher.SyncedDataHolder;
import net.minecraft.network.syncher.SynchedEntityData;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.level.ServerPlayer;
import net.minecraft.world.entity.Entity;
import net.minecraft.world.entity.EntityDimensions;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.EntityTypes;
import net.minecraft.world.entity.MobCategory;
import net.minecraft.world.entity.Pose;
import net.minecraft.world.entity.npc.villager.VillagerData;
import net.minecraft.world.entity.player.Player;
import net.minecraft.world.item.component.ResolvableProfile;
import net.minecraft.world.item.ItemStack;
import net.minecraft.world.level.EmptyBlockGetter;
import net.minecraft.world.level.block.Block;
import net.minecraft.world.level.block.state.BlockBehaviour;
import net.minecraft.world.level.block.state.BlockState;
import net.minecraft.world.level.material.FlowingFluid;
import net.minecraft.world.level.material.FluidState;
import net.minecraft.world.phys.AABB;
import net.minecraft.world.phys.Vec3;
import net.minecraft.world.phys.shapes.VoxelShape;
import org.joml.Quaternionfc;
import org.joml.Vector3fc;
import sun.misc.Unsafe;

public final class Extract {
    private Extract() {}

    record Box(double minX, double minY, double minZ, double maxX, double maxY, double maxZ) {}

    record DataField(int index, int serializer, String name) {}

    @FunctionalInterface
    interface ShapeAt {
        VoxelShape at(BlockPos pos);
    }

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        Path out = Path.of(args[0]);
        try (Writer writer = Files.newBufferedWriter(out, StandardCharsets.UTF_8);
                JsonWriter json = new JsonWriter(writer)) {
            json.beginObject();
            json.name("protocol").value(SharedConstants.getProtocolVersion());
            writeBlocks(json);
            writeStates(json);
            writeSerializers(json);
            writeEntities(json);
            json.endObject();
        }
    }

    private static void floatValue(JsonWriter json, float value) throws IOException {
        json.jsonValue(Float.toString(value));
    }

    private static void writeBlocks(JsonWriter json) throws Exception {
        Field hasCollision = BlockBehaviour.class.getDeclaredField("hasCollision");
        hasCollision.setAccessible(true);
        Field bounce = BlockBehaviour.Properties.class.getDeclaredField("bounceRestitution");
        bounce.setAccessible(true);
        Field fallReduction = BlockBehaviour.Properties.class.getDeclaredField("fallDistanceReduction");
        fallReduction.setAccessible(true);
        Field dynamicShape = BlockBehaviour.Properties.class.getDeclaredField("dynamicShape");
        dynamicShape.setAccessible(true);
        Method maxHorizontal = BlockBehaviour.class.getDeclaredMethod("getMaxHorizontalOffset");
        maxHorizontal.setAccessible(true);
        Method maxVertical = BlockBehaviour.class.getDeclaredMethod("getMaxVerticalOffset");
        maxVertical.setAccessible(true);

        json.name("blocks").beginArray();
        for (int id = 0; id < BuiltInRegistries.BLOCK.size(); id++) {
            Block block = BuiltInRegistries.BLOCK.byId(id);
            BlockState defaultState = block.defaultBlockState();
            BlockBehaviour.Properties properties = block.properties();
            json.beginObject();
            json.name("name").value(BuiltInRegistries.BLOCK.getKey(block).toString());
            json.name("destroyTime");
            floatValue(json, block.defaultDestroyTime());
            json.name("explosionResistance");
            floatValue(json, block.getExplosionResistance());
            json.name("friction");
            floatValue(json, block.getFriction());
            json.name("speedFactor");
            floatValue(json, block.getSpeedFactor());
            json.name("jumpFactor");
            floatValue(json, block.getJumpFactor());
            json.name("bounceRestitution");
            floatValue(json, bounce.getFloat(properties));
            json.name("fallDistanceReduction");
            floatValue(json, fallReduction.getFloat(properties));
            json.name("hasCollision").value(hasCollision.getBoolean(block));
            json.name("dynamicShape").value(dynamicShape.getBoolean(properties));
            json.name("offsetType").value(offsetType(block));
            json.name("maxHorizontalOffset");
            floatValue(json, (Float) maxHorizontal.invoke(block));
            json.name("maxVerticalOffset");
            floatValue(json, (Float) maxVertical.invoke(block));
            json.name("item").value(BuiltInRegistries.ITEM.getId(block.asItem()));
            json.name("defaultState").value(Block.getId(defaultState));
            json.endObject();
        }
        json.endArray();
    }

    private static int offsetType(Block block) {
        int type = 0;
        for (BlockState state : block.getStateDefinition().getPossibleStates()) {
            if (!state.hasOffsetFunction()) {
                continue;
            }
            for (int x = 0; x < 16; x++) {
                for (int z = 0; z < 16; z++) {
                    Vec3 offset = state.getOffset(new BlockPos(x, 0, z));
                    if (offset.y != 0) {
                        return 2;
                    }
                    if (offset.x != 0 || offset.z != 0) {
                        type = 1;
                    }
                }
            }
        }
        return type;
    }

    private static void writeStates(JsonWriter json) throws IOException {
        json.name("stateFlags").beginArray();
        for (String name : FLAG_NAMES) {
            json.value(name);
        }
        json.endArray();
        json.name("states").beginArray();
        for (int id = 0; id < Block.BLOCK_STATE_REGISTRY.size(); id++) {
            BlockState state = Block.BLOCK_STATE_REGISTRY.byId(id);
            FluidState fluid = state.getFluidState();
            json.beginObject();
            json.name("block").value(BuiltInRegistries.BLOCK.getId(state.getBlock()));
            json.name("collision");
            writeBoxes(json, baseShape(state, pos -> state.getCollisionShape(EmptyBlockGetter.INSTANCE, pos)));
            json.name("outline");
            writeBoxes(json, baseShape(state, pos -> state.getShape(EmptyBlockGetter.INSTANCE, pos)));
            json.name("flags").value(stateFlags(state));
            json.name("lightEmission").value(state.getLightEmission());
            json.name("lightDampening").value(state.getLightDampening());
            json.name("fluid").value(BuiltInRegistries.FLUID.getId(fluid.getType()));
            json.name("fluidAmount").value(fluid.getAmount());
            json.name("fluidFalling").value(fluid.hasProperty(FlowingFluid.FALLING) && fluid.getValue(FlowingFluid.FALLING));
            json.endObject();
        }
        json.endArray();
    }

    private static final List<String> FLAG_NAMES = List.of(
            "air",
            "solid",
            "can_occlude",
            "replaceable",
            "liquid",
            "ignited_by_lava",
            "requires_correct_tool_for_drops",
            "randomly_ticking",
            "signal_source",
            "has_block_entity",
            "redstone_conductor",
            "suffocating",
            "propagates_skylight_down",
            "has_large_collision_shape",
            "solid_render");

    @SuppressWarnings("deprecation")
    private static int stateFlags(BlockState state) {
        BlockPos origin = BlockPos.ZERO;
        boolean[] bits = {
            state.isAir(),
            state.isSolid(),
            state.canOcclude(),
            state.canBeReplaced(),
            state.liquid(),
            state.ignitedByLava(),
            state.requiresCorrectToolForDrops(),
            state.isRandomlyTicking(),
            state.isSignalSource(),
            state.hasBlockEntity(),
            state.isRedstoneConductor(EmptyBlockGetter.INSTANCE, origin),
            state.isSuffocating(EmptyBlockGetter.INSTANCE, origin),
            state.propagatesSkylightDown(),
            state.hasLargeCollisionShape(),
            state.isSolidRender(),
        };
        if (bits.length != FLAG_NAMES.size()) {
            throw new IllegalStateException("state flags and their names disagree");
        }
        int flags = 0;
        for (int bit = 0; bit < bits.length; bit++) {
            if (bits[bit]) {
                flags |= 1 << bit;
            }
        }
        return flags;
    }

    private static boolean isDyadic(double value) {
        double scaled = value * 1024;
        return scaled == Math.rint(scaled);
    }

    private static boolean isDyadic(Vec3 offset) {
        return isDyadic(offset.x) && isDyadic(offset.y) && isDyadic(offset.z);
    }

    // Offsets like (3/15 - 0.5) * 0.5 are not exact in binary, so the shape is
    // un-offset only at positions whose offset is a dyadic fraction.
    private static List<Box> baseShape(BlockState state, ShapeAt shapeAt) {
        if (!state.hasOffsetFunction()) {
            return boxes(shapeAt.at(BlockPos.ZERO));
        }
        List<BlockPos> exact = new ArrayList<>();
        for (int x = 0; x < 64 && exact.size() < 2; x++) {
            for (int z = 0; z < 64 && exact.size() < 2; z++) {
                BlockPos pos = new BlockPos(x, 0, z);
                Vec3 offset = state.getOffset(pos);
                if (!isDyadic(offset)) {
                    continue;
                }
                if (exact.isEmpty() || !state.getOffset(exact.getFirst()).equals(offset)) {
                    exact.add(pos);
                }
            }
        }
        if (exact.size() < 2) {
            throw new IllegalStateException("no exact offset positions for " + state);
        }
        BlockPos first = exact.get(0);
        BlockPos second = exact.get(1);
        VoxelShape firstShape = shapeAt.at(first);
        VoxelShape secondShape = shapeAt.at(second);
        List<Box> firstBase = boxes(firstShape.move(state.getOffset(first).reverse()));
        List<Box> secondBase = boxes(secondShape.move(state.getOffset(second).reverse()));
        if (firstBase.equals(secondBase)) {
            return firstBase;
        }
        List<Box> unmoved = boxes(firstShape);
        if (unmoved.equals(boxes(secondShape))) {
            return unmoved;
        }
        throw new IllegalStateException("shape of " + state + " depends on position other than by its offset");
    }

    private static List<Box> boxes(VoxelShape shape) {
        List<Box> boxes = new ArrayList<>();
        for (AABB aabb : shape.toAabbs()) {
            boxes.add(new Box(aabb.minX, aabb.minY, aabb.minZ, aabb.maxX, aabb.maxY, aabb.maxZ));
        }
        return boxes;
    }

    private static void writeBoxes(JsonWriter json, List<Box> boxes) throws IOException {
        json.beginArray();
        for (Box box : boxes) {
            json.beginArray();
            json.value(box.minX()).value(box.minY()).value(box.minZ());
            json.value(box.maxX()).value(box.maxY()).value(box.maxZ());
            json.endArray();
        }
        json.endArray();
    }

    private static Map<Integer, String> serializerNames() throws IllegalAccessException {
        Map<Integer, String> names = new TreeMap<>();
        for (Field field : EntityDataSerializers.class.getDeclaredFields()) {
            if (!Modifier.isStatic(field.getModifiers()) || field.getType() != EntityDataSerializer.class) {
                continue;
            }
            EntityDataSerializer<?> serializer = (EntityDataSerializer<?>) field.get(null);
            names.put(EntityDataSerializers.getSerializedId(serializer), field.getName().toLowerCase());
        }
        return names;
    }

    private static void writeSerializers(JsonWriter json) throws Exception {
        Map<Integer, String> names = serializerNames();
        json.name("serializers").beginArray();
        int expected = 0;
        for (Map.Entry<Integer, String> entry : names.entrySet()) {
            if (entry.getKey() != expected) {
                throw new IllegalStateException("serializer ids are not contiguous at " + expected);
            }
            json.value(entry.getValue());
            expected++;
        }
        json.endArray();
    }

    private static Map<EntityType<?>, Class<?>> entityClasses() throws IllegalAccessException {
        Map<EntityType<?>, Class<?>> classes = new LinkedHashMap<>();
        for (Field field : EntityTypes.class.getFields()) {
            if (!Modifier.isStatic(field.getModifiers()) || field.getType() != EntityType.class) {
                continue;
            }
            Type generic = field.getGenericType();
            if (!(generic instanceof ParameterizedType parameterized)
                    || !(parameterized.getActualTypeArguments()[0] instanceof Class<?> entityClass)) {
                throw new IllegalStateException("entity type field without a class: " + field.getName());
            }
            classes.put((EntityType<?>) field.get(null), entityClass);
        }
        return classes;
    }

    private static List<DataField> declaredFields(Class<?> owner) throws IllegalAccessException {
        List<DataField> fields = new ArrayList<>();
        for (Field field : owner.getDeclaredFields()) {
            if (!Modifier.isStatic(field.getModifiers()) || field.getType() != EntityDataAccessor.class) {
                continue;
            }
            field.setAccessible(true);
            EntityDataAccessor<?> accessor = (EntityDataAccessor<?>) field.get(null);
            fields.add(new DataField(accessor.id(), EntityDataSerializers.getSerializedId(accessor.serializer()), field.getName()));
        }
        fields.sort(Comparator.comparingInt(DataField::index));
        return fields;
    }

    private static void writeEntities(JsonWriter json) throws Exception {
        json.name("mobCategories").beginArray();
        for (MobCategory category : MobCategory.values()) {
            json.value(category.getName());
        }
        json.endArray();
        Map<EntityType<?>, Class<?>> classes = entityClasses();
        Map<String, Class<?>> owners = new TreeMap<>();
        json.name("entities").beginArray();
        for (int id = 0; id < BuiltInRegistries.ENTITY_TYPE.size(); id++) {
            EntityType<?> type = BuiltInRegistries.ENTITY_TYPE.byId(id);
            Class<?> entityClass = classes.get(type);
            if (entityClass == null) {
                throw new IllegalStateException("no class for entity type " + BuiltInRegistries.ENTITY_TYPE.getKey(type));
            }
            EntityDimensions dimensions = type.getDimensions();
            json.beginObject();
            json.name("name").value(BuiltInRegistries.ENTITY_TYPE.getKey(type).toString());
            json.name("class").value(entityClass.getName());
            json.name("width");
            floatValue(json, dimensions.width());
            json.name("height");
            floatValue(json, dimensions.height());
            json.name("eyeHeight");
            floatValue(json, dimensions.eyeHeight());
            json.name("fixed").value(dimensions.fixed());
            json.name("category").value(type.getCategory().getName());
            json.name("fireImmune").value(type.fireImmune());
            json.name("clientTrackingRange").value(type.clientTrackingRange());
            json.name("updateInterval").value(type.updateInterval());
            json.name("defaults");
            writeDefaults(json, entityClass);
            json.endObject();
            for (Class<?> owner = entityClass; owner != null && Entity.class.isAssignableFrom(owner); owner = owner.getSuperclass()) {
                owners.put(owner.getName(), owner);
            }
        }
        json.endArray();

        json.name("classes").beginArray();
        for (Class<?> owner : owners.values()) {
            json.beginObject();
            json.name("name").value(owner.getName());
            Class<?> parent = owner.getSuperclass();
            json.name("parent").value(parent != null && Entity.class.isAssignableFrom(parent) ? parent.getName() : "");
            json.name("fields").beginArray();
            for (DataField field : declaredFields(owner)) {
                json.beginObject();
                json.name("index").value(field.index());
                json.name("serializer").value(field.serializer());
                json.name("name").value(field.name());
                json.endObject();
            }
            json.endArray();
            json.endObject();
        }
        json.endArray();
    }

    // Entities are not constructed: their constructors need a live level. An
    // allocated but unconstructed instance is enough for defineSynchedData,
    // which only reads static accessors for nearly every entity. Player is
    // abstract, so its server subclass stands in; it defines no data of its own.
    private static void writeDefaults(JsonWriter json, Class<?> entityClass) throws Exception {
        json.beginArray();
        try {
            Field unsafeField = Unsafe.class.getDeclaredField("theUnsafe");
            unsafeField.setAccessible(true);
            Unsafe unsafe = (Unsafe) unsafeField.get(null);
            Class<?> concrete = entityClass == Player.class ? ServerPlayer.class : entityClass;
            Object instance = unsafe.allocateInstance(concrete);
            SynchedEntityData.Builder builder = new SynchedEntityData.Builder((SyncedDataHolder) instance);
            defineBase(builder, (Entity) instance);
            Method define = Entity.class.getDeclaredMethod("defineSynchedData", SynchedEntityData.Builder.class);
            define.setAccessible(true);
            define.invoke(instance, builder);
            Field itemsField = SynchedEntityData.Builder.class.getDeclaredField("itemsById");
            itemsField.setAccessible(true);
            Object[] items = (Object[]) itemsField.get(builder);
            List<String> rendered = new ArrayList<>();
            for (Object item : items) {
                if (item == null) {
                    throw new IllegalStateException("undefined data item");
                }
                rendered.add(render(((SynchedEntityData.DataItem<?>) item).getValue()));
            }
            for (String value : rendered) {
                json.value(value);
            }
        } catch (ReflectiveOperationException | RuntimeException failure) {
            Throwable cause = failure.getCause() != null ? failure.getCause() : failure;
            System.err.println("no metadata defaults for " + entityClass.getName() + ": " + cause);
        }
        json.endArray();
    }

    @SuppressWarnings("unchecked")
    private static <T> void defineEntityField(SynchedEntityData.Builder builder, String field, T value) throws ReflectiveOperationException {
        Field accessorField = Entity.class.getDeclaredField(field);
        accessorField.setAccessible(true);
        builder.define((EntityDataAccessor<T>) accessorField.get(null), value);
    }

    // Mirrors the define calls in Entity's constructor, which cannot run
    // without a live level; the air supply still comes from the entity class.
    private static void defineBase(SynchedEntityData.Builder builder, Entity entity) throws ReflectiveOperationException {
        Method maxAirSupply = Entity.class.getDeclaredMethod("getMaxAirSupply");
        maxAirSupply.setAccessible(true);
        defineEntityField(builder, "DATA_SHARED_FLAGS_ID", (byte) 0);
        defineEntityField(builder, "DATA_AIR_SUPPLY_ID", (Integer) maxAirSupply.invoke(entity));
        defineEntityField(builder, "DATA_CUSTOM_NAME_VISIBLE", false);
        defineEntityField(builder, "DATA_CUSTOM_NAME", Optional.empty());
        defineEntityField(builder, "DATA_SILENT", false);
        defineEntityField(builder, "DATA_NO_GRAVITY", false);
        defineEntityField(builder, "DATA_POSE", Pose.STANDING);
        defineEntityField(builder, "DATA_TICKS_FROZEN", 0);
    }

    private static String render(Object value) {
        return switch (value) {
            case null -> "null";
            case Optional<?> optional -> optional.map(Extract::render).orElse("none");
            case OptionalInt optional -> optional.isPresent() ? Integer.toString(optional.getAsInt()) : "none";
            case Float number -> Float.toString(number);
            case Number number -> number.toString();
            case Boolean bool -> bool.toString();
            case String text -> text;
            case Component component -> component.getString();
            case BlockState state -> "state:" + Block.getId(state);
            case ItemStack stack -> stack.isEmpty() ? "empty" : stack.getCount() + " " + BuiltInRegistries.ITEM.getKey(stack.getItem());
            case Enum<?> constant -> constant.name().toLowerCase();
            case Vector3fc vector -> vector.x() + "," + vector.y() + "," + vector.z();
            case Quaternionfc quaternion -> quaternion.x() + "," + quaternion.y() + "," + quaternion.z() + "," + quaternion.w();
            case BlockPos pos -> pos.getX() + "," + pos.getY() + "," + pos.getZ();
            case Rotations rotations ->rotations.x() + "," + rotations.y() + "," + rotations.z();
            case Holder<?> holder -> holder.getRegisteredName();
            case VillagerData villager -> render(villager.type()) + "/" + render(villager.profession()) + "/" + villager.level();
            case ResolvableProfile _ -> "profile";
            case ParticleOptions particle -> BuiltInRegistries.PARTICLE_TYPE.getKey(particle.getType()).toString();
            case List<?> list -> "[" + String.join(",", list.stream().map(Extract::render).toList()) + "]";
            default -> value.toString();
        };
    }
}
