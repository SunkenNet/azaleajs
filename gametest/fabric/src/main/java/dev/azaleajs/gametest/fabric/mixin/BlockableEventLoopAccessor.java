package dev.azaleajs.gametest.fabric.mixin;

import java.util.Queue;

import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.gen.Accessor;
import org.spongepowered.asm.mixin.gen.Invoker;

import net.minecraft.util.thread.BlockableEventLoop;

/**
 * The server's own task queue, without the levels' chunk tasks {@code MinecraftServer.pollTask} adds: what a mock's packet
 * posted ({@code server.execute} from the IO thread) runs before the case's next line.
 */
@Mixin(BlockableEventLoop.class)
public interface BlockableEventLoopAccessor {
	@Accessor("pendingRunnables")
	Queue<Runnable> gametest$pending();

	@Invoker("doRunTask")
	void gametest$doRunTask(Runnable task);
}
