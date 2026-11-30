package dev.azaleajs.gametest.fabric.mixin;

import java.util.concurrent.atomic.AtomicBoolean;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

import com.mojang.datafixers.util.Pair;

import it.unimi.dsi.fastutil.objects.ObjectList;

import net.minecraft.server.level.ThreadedLevelLightEngine;

/** What says the light thread has caught up: queued tasks and a batch in flight. */
@Mixin(ThreadedLevelLightEngine.class)
public interface ThreadedLevelLightEngineAccessor {
	@Accessor("lightTasks")
	ObjectList<Pair<?, Runnable>> gametest$lightTasks();

	@Accessor("scheduled")
	AtomicBoolean gametest$scheduled();
}
