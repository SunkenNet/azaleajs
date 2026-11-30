package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfoReturnable;

import net.minecraft.world.level.levelgen.RandomSupport;

import dev.azaleajs.gametest.Pins;

/** {@code generateUniqueSeed} mixes in {@code System.nanoTime()}: every entity's random would differ run to run. */
@Mixin(RandomSupport.class)
abstract class RandomSupportMixin {
	@Inject(method = "generateUniqueSeed", at = @At("HEAD"), cancellable = true)
	private static void gametest$pinSeed(CallbackInfoReturnable<Long> cir) {
		Long seed = Pins.nextUniqueSeed();
		if (seed != null) {
			cir.setReturnValue(seed);
		}
	}
}
