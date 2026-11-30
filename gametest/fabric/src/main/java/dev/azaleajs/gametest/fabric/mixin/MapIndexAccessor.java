package dev.azaleajs.gametest.fabric.mixin;

import net.minecraft.world.level.saveddata.maps.MapIndex;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

@Mixin(MapIndex.class)
public interface MapIndexAccessor {
	@Accessor("lastMapId")
	void gametest$setLastMapId(int value);
}
