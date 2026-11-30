package dev.azaleajs.gametest.fabric.mixin;

import java.util.List;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

import net.minecraft.core.Registry;
import net.minecraft.core.registries.Registries;
import net.minecraft.gametest.framework.GameTestInstance;
import net.minecraft.gametest.framework.TestEnvironmentDefinition;
import net.minecraft.resources.RegistryLoadTask;

import net.fabricmc.fabric.impl.gametest.FabricGameTestModInitializer;

import dev.azaleajs.gametest.CaseRunner;

/** Fabric already hooks the moment the dynamic registries freeze, so the cases ride on its hook. */
@Mixin(value = FabricGameTestModInitializer.class, remap = false)
abstract class FabricGameTestModInitializerMixin {
	@Inject(method = "registerDynamicEntries", at = @At("TAIL"))
	@SuppressWarnings("unchecked")
	private static void gametest$registerCases(List<RegistryLoadTask<?>> loadTasks, CallbackInfo ci) {
		Registry<GameTestInstance> instances = null;
		Registry<TestEnvironmentDefinition<?>> environments = null;
		for (RegistryLoadTask<?> task : loadTasks) {
			Registry<?> registry = ((RegistryLoadTaskAccessor<?>) task).gametest$registry();
			if (registry.key() == Registries.TEST_INSTANCE) {
				instances = (Registry<GameTestInstance>) registry;
			} else if (registry.key() == Registries.TEST_ENVIRONMENT) {
				environments = (Registry<TestEnvironmentDefinition<?>>) registry;
			}
		}

		CaseRunner.registerInstances(instances, environments);
	}
}
