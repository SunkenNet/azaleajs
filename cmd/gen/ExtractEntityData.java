import com.google.gson.stream.JsonWriter;
import java.io.IOException;
import java.io.Writer;
import java.lang.reflect.Field;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Map;
import net.minecraft.SharedConstants;
import net.minecraft.core.Holder;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.entity.Avatar;
import net.minecraft.world.entity.EntityDimensions;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.LivingEntity;
import net.minecraft.world.entity.Pose;
import net.minecraft.world.entity.ai.attributes.Attribute;
import net.minecraft.world.entity.ai.attributes.AttributeSupplier;
import net.minecraft.world.entity.ai.attributes.DefaultAttributes;
import net.minecraft.world.entity.ai.attributes.RangedAttribute;

public final class ExtractEntityData {
    private ExtractEntityData() {}

    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        Path out = Path.of(args[0]);
        try (Writer writer = Files.newBufferedWriter(out, StandardCharsets.UTF_8);
                JsonWriter json = new JsonWriter(writer)) {
            json.beginObject();
            writeAttributes(json);
            writeEntityAttributes(json);
            writeDimensions(json);
            json.endObject();
        }
    }

    private static void writeAttributes(JsonWriter json) throws IOException {
        json.name("attributes").beginArray();
        for (int id = 0; id < BuiltInRegistries.ATTRIBUTE.size(); id++) {
            Attribute attribute = BuiltInRegistries.ATTRIBUTE.byId(id);
            json.beginObject();
            json.name("name").value(BuiltInRegistries.ATTRIBUTE.getKey(attribute).toString());
            json.name("default").value(attribute.getDefaultValue());
            if (attribute instanceof RangedAttribute ranged) {
                json.name("min").value(ranged.getMinValue());
                json.name("max").value(ranged.getMaxValue());
            }
            json.name("syncable").value(attribute.isClientSyncable());
            json.endObject();
        }
        json.endArray();
    }

    @SuppressWarnings("unchecked")
    private static void writeEntityAttributes(JsonWriter json) throws IOException {
        json.name("entities").beginArray();
        for (int id = 0; id < BuiltInRegistries.ENTITY_TYPE.size(); id++) {
            EntityType<?> type = BuiltInRegistries.ENTITY_TYPE.byId(id);
            json.beginObject();
            json.name("name").value(BuiltInRegistries.ENTITY_TYPE.getKey(type).toString());
            if (DefaultAttributes.hasSupplier(type)) {
                AttributeSupplier supplier = DefaultAttributes.getSupplier((EntityType<? extends LivingEntity>) type);
                json.name("attributes").beginArray();
                for (int attributeId = 0; attributeId < BuiltInRegistries.ATTRIBUTE.size(); attributeId++) {
                    Attribute attribute = BuiltInRegistries.ATTRIBUTE.byId(attributeId);
                    Holder<Attribute> holder = BuiltInRegistries.ATTRIBUTE.wrapAsHolder(attribute);
                    if (!supplier.hasAttribute(holder)) {
                        continue;
                    }
                    json.beginObject();
                    json.name("name").value(BuiltInRegistries.ATTRIBUTE.getKey(attribute).toString());
                    json.name("base").value(supplier.getBaseValue(holder));
                    json.endObject();
                }
                json.endArray();
            }
            json.endObject();
        }
        json.endArray();
    }

    private static void writeDimensions(JsonWriter json) throws Exception {
        Field sleeping = LivingEntity.class.getDeclaredField("SLEEPING_DIMENSIONS");
        sleeping.setAccessible(true);
        json.name("sleeping");
        writeDimension(json, (EntityDimensions) sleeping.get(null));
        Field poses = Avatar.class.getDeclaredField("POSES");
        poses.setAccessible(true);
        @SuppressWarnings("unchecked")
        Map<Pose, EntityDimensions> avatarPoses = (Map<Pose, EntityDimensions>) poses.get(null);
        json.name("avatarPoses").beginArray();
        for (Pose pose : Pose.values()) {
            EntityDimensions dimensions = avatarPoses.get(pose);
            if (dimensions == null) {
                continue;
            }
            json.beginObject();
            json.name("pose").value(pose.name().toLowerCase());
            json.name("dimensions");
            writeDimension(json, dimensions);
            json.endObject();
        }
        json.endArray();
    }

    private static void writeDimension(JsonWriter json, EntityDimensions dimensions) throws IOException {
        json.beginObject();
        json.name("width").jsonValue(Float.toString(dimensions.width()));
        json.name("height").jsonValue(Float.toString(dimensions.height()));
        json.name("eyeHeight").jsonValue(Float.toString(dimensions.eyeHeight()));
        json.name("fixed").value(dimensions.fixed());
        json.endObject();
    }
}
