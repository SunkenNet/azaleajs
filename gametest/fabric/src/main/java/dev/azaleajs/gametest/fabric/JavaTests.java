package dev.azaleajs.gametest.fabric;

import net.minecraft.core.BlockPos;
import net.minecraft.gametest.framework.GameTestHelper;
import net.minecraft.world.level.block.Blocks;

import net.fabricmc.fabric.api.gametest.v1.GameTest;

/**
 * GameTests written against {@code GameTestHelper}. They run on vanilla only and leave no trace: use one to check a
 * vanilla fact a case depends on. Anything to compare between servers is a {@code .case} file.
 */
public final class JavaTests {
	@GameTest(structure = "azaleajs_gametest:box8", maxTicks = 40)
	public void sandFalls(GameTestHelper helper) {
		BlockPos floor = new BlockPos(1, 0, 1);
		BlockPos landed = floor.above();
		helper.setBlock(floor, Blocks.STONE);
		helper.setBlock(new BlockPos(1, 5, 1), Blocks.SAND);
		helper.succeedWhenBlockPresent(Blocks.SAND, landed);
	}
}
