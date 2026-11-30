package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfoReturnable;

import net.minecraft.server.MinecraftServer;
import net.minecraft.server.commands.DataPackCommand;
import net.minecraft.server.packs.repository.Pack;
import net.minecraft.server.packs.repository.PackSource;

import dev.azaleajs.gametest.fabric.GameTestMod;

/**
 * {@code /datapack enable} and {@code disable} answer how many packs are enabled. Fabric's resource loader adds packs of
 * its own, always enabled (the {@code fabric} pack and one per mod with resources), which a vanilla server does not have:
 * the answer leaves them out, so it is the one vanilla's server gives. The packs themselves stay: the
 * case library's boxes are in them.
 */
@Mixin(DataPackCommand.class)
abstract class DataPackCommandMixin {
	@Inject(method = {"enablePack", "disablePack"}, at = @At("RETURN"), cancellable = true)
	private static void gametest$withoutLoaderPacks(CallbackInfoReturnable<Integer> cir) {
		MinecraftServer server = GameTestMod.server();
		if (server == null) {
			return;
		}

		int loaders = 0;
		for (Pack pack : server.getPackRepository().getSelectedPacks()) {
			PackSource source = pack.getPackSource();
			if (source != PackSource.DEFAULT && source != PackSource.BUILT_IN && source != PackSource.FEATURE && source != PackSource.WORLD
					&& source != PackSource.SERVER) {
				loaders++;
			}
		}

		cir.setReturnValue(cir.getReturnValue() - loaders);
	}
}
