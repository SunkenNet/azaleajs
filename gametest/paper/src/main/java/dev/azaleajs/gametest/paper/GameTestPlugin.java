package dev.azaleajs.gametest.paper;

import org.bukkit.event.EventHandler;
import org.bukkit.event.Listener;
import org.bukkit.event.server.ServerLoadEvent;
import org.bukkit.plugin.java.JavaPlugin;

import io.papermc.paper.configuration.GlobalConfiguration;

import net.minecraft.server.MinecraftServer;

import dev.azaleajs.gametest.CaseRunner;

/**
 * The Paper loader of the case library: the same runner as Fabric's mod. {@link GameTestBootstrap} has put the cases in;
 * this starts them once the server has ({@link ServerLoadEvent}), and the runner halts the server when they are done.
 */
public final class GameTestPlugin extends JavaPlugin implements Listener {
	@Override
	public void onEnable() {
		// The rates a player's chunk loader loads and sends at are per second of wall time, and the runner ticks at
		// 10000 a second: unlimited, the chunks a case forced go out in the same tick of every run.
		GlobalConfiguration.get().chunkLoadingBasic.playerMaxChunkSendRate = -1.0;
		GlobalConfiguration.get().chunkLoadingBasic.playerMaxChunkLoadRate = -1.0;
		GlobalConfiguration.get().chunkLoadingBasic.playerMaxChunkGenerateRate = -1.0;
		getServer().getPluginManager().registerEvents(this, this);
	}

	@EventHandler
	public void onServerLoad(ServerLoadEvent event) {
		if (event.getType() == ServerLoadEvent.LoadType.STARTUP) {
			CaseRunner.runAll(MinecraftServer.getServer());
		}
	}
}
