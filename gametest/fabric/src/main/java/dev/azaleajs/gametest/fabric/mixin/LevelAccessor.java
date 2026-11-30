package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

import net.minecraft.world.level.Level;

@Mixin(Level.class)
public interface LevelAccessor {
	@Accessor("randValue")
	void gametest$setRandValue(int value);
}
