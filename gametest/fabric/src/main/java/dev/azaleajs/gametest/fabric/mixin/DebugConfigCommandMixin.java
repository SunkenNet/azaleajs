package dev.azaleajs.gametest.fabric.mixin;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

import com.mojang.brigadier.CommandDispatcher;

import net.minecraft.SharedConstants;
import net.minecraft.commands.CommandBuildContext;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.server.commands.DebugConfigCommand;

/**
 * Fabric's networking module registers {@code /debugconfig} in a development environment (its {@code CommandsMixin}),
 * where vanilla registers it only with its dev commands ({@code Commands}: {@code DEBUG_DEV_COMMANDS} or
 * {@code IS_RUNNING_IN_IDE}, neither set here). Without it an operator's command tree is a vanilla server's.
 */
@Mixin(DebugConfigCommand.class)
abstract class DebugConfigCommandMixin {
	@Inject(method = "register", at = @At("HEAD"), cancellable = true)
	private static void gametest$onlyWithDevCommands(CommandDispatcher<CommandSourceStack> dispatcher, CommandBuildContext context, CallbackInfo ci) {
		if (!SharedConstants.DEBUG_DEV_COMMANDS && !SharedConstants.IS_RUNNING_IN_IDE) {
			ci.cancel();
		}
	}
}
