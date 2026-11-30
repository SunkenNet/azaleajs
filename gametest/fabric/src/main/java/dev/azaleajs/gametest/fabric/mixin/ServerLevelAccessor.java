package dev.azaleajs.gametest.fabric.mixin;

import java.util.concurrent.atomic.AtomicInteger;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;

import net.minecraft.server.level.ServerLevel;
import net.minecraft.server.players.SleepStatus;

@Mixin(ServerLevel.class)
public interface ServerLevelAccessor {
	@Accessor("ENTITY_COUNTER")
	static AtomicInteger gametest$entityCounter() {
		throw new AssertionError();
	}

	@Accessor("sleepStatus")
	SleepStatus gametest$sleepStatus();
}
