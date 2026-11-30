package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfoReturnable;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

import net.minecraft.server.level.ServerLevel;
import net.minecraft.world.level.chunk.LevelChunk;

import dev.azaleajs.gametest.ForcedRandomTicks;
import dev.azaleajs.gametest.Pins;

/** A case's forced random ticks run where the level's own do: at the end of each ticking chunk's {@code tickChunk}. */
@Mixin(ServerLevel.class)
public class ServerLevelMixin {
	@Inject(method = "tickChunk", at = @At("TAIL"))
	private void gametest$forceRandomTicks(LevelChunk chunk, int tickSpeed, CallbackInfo info) {
		ForcedRandomTicks.tickChunk((ServerLevel) (Object) this, chunk);
	}

	/** The race check of {@code CaseFunction.Run.checkOffThreadIds}: who takes entity ids, and on which thread. */
	@Inject(method = "getNextEntityId", at = @At("HEAD"))
	private void gametest$countEntityId(CallbackInfoReturnable<Integer> info) {
		Pins.countEntityId();
	}
}
