package engine

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"azaleajs/internal/block"
	"azaleajs/internal/core"
	"azaleajs/internal/js"
	"azaleajs/internal/js/jsonv"
	"azaleajs/internal/protocol/packets/game"
	"azaleajs/internal/registry"
)

func minerSetBlock(t *testing.T, bot *SimulatedBot, x, y, z int32, kind registry.BlockKind) {
	t.Helper()
	if err := bot.Receive(&game.ClientboundBlockUpdate{Pos: core.BlockPos{X: x, Y: y, Z: z}, BlockState: block.Default(kind)}); err != nil {
		t.Fatal(err)
	}
}

func minerJSONEqual(t *testing.T, got jsonv.Value, want string) bool {
	t.Helper()
	var left, right any
	if err := json.Unmarshal([]byte(jsonv.Marshal(got)), &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &right); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(left, right)
}

func minerStart(t *testing.T) (*js.Host, *SimulatedBot) {
	t.Helper()
	e := StartSimulated()
	t.Cleanup(e.Close)
	host := startJSHost(t, e, "miner")
	bot := jsSimBot(t, e, host, `
		const { Client } = await import('azaleajs:client');
		const client = Client.join({ username: 'sim_miner', simulated: true });
		globalThis.client = client;
		globalThis.spawned = false;
		client.on('spawn', () => { globalThis.spawned = true; });
		return client._id;
	`, 0, 0)
	waitJS(t, host, "return globalThis.spawned;", 10*time.Second)
	waitJS(t, host, "return client.position().y < 64.1 && client.physics().onGround;", 10*time.Second)
	return host, bot
}

func TestMinerPicksOpenBlocksAndAStopEndsAHopelessWalk(t *testing.T) {
	host, bot := minerStart(t)

	// A dirt block buried under the floor, stone on every side, nearer than a dirt block lying on the floor; and a
	// coal ore on the floor nearer still, which a bare hand takes 15 s on.
	minerSetBlock(t, bot, 3, 62, 0, registry.BlockKindDirt)
	for _, pos := range [][3]int32{{2, 62, 0}, {4, 62, 0}, {3, 62, 1}, {3, 62, -1}, {3, 61, 0}} {
		minerSetBlock(t, bot, pos[0], pos[1], pos[2], registry.BlockKindStone)
	}
	minerSetBlock(t, bot, 5, 64, 0, registry.BlockKindDirt)
	minerSetBlock(t, bot, 2, 64, 2, registry.BlockKindCoalOre)
	waitJS(t, host, "return client.world().getBlockState({ x: 2, y: 64, z: 2 })?.kind === 'coal_ore';", 5*time.Second)

	chosen := evalJS(t, host, `
		const { Player } = await import('azaleajs:player');
		const { Miner } = await import('azaleajs:archetypes/miner');
		const player = new Player({ name: 'sim_miner' });
		player.client = client;
		const miner = new Miner(player, { report: null, options: {} });
		await miner.setup();
		const patient = new Miner(player, { report: null, options: { maxDigSeconds: 20 } });
		await patient.setup();
		const where = (block) => (block ? [block.kind, block.position.x, block.position.y, block.position.z] : null);
		const feet = client.position().floored();
		return {
		  feet: [feet.x, feet.y, feet.z],
		  nearestDirt: where(player.nearestBlock(['dirt'], 16)),
		  dirt: where(miner.nearestOpenBlock(['dirt'], 16)),
		  stone: where(miner.nearestOpenBlock(['stone'], 16)),
		  oreOrDirt: where(miner.nearestOpenBlock(['coal_ore', 'dirt'], 16)),
		  slowAllowed: where(patient.nearestOpenBlock(['coal_ore'], 16)),
		};
	`)
	shown := jsonv.Marshal(chosen)
	// The plain nearest dirt is the buried one, which no walk reaches; the miner takes the one it can see.
	if !minerJSONEqual(t, jsonv.Get(chosen, "nearestDirt"), `["dirt", 3, 62, 0]`) {
		t.Errorf("nearestDirt: %s", shown)
	}
	if !minerJSONEqual(t, jsonv.Get(chosen, "dirt"), `["dirt", 5, 64, 0]`) {
		t.Errorf("dirt: %s", shown)
	}
	// Stone: the floor, but not the block under its own feet.
	stone, ok := jsonv.AsArray(jsonv.Get(chosen, "stone"))
	if !ok {
		t.Fatalf("a stone block: %s", shown)
	}
	if !minerJSONEqual(t, jsonv.At(stone, 2), "63") {
		t.Errorf("stone y: %s", shown)
	}
	feet := jsonv.Get(chosen, "feet")
	if minerJSONEqual(t, jsonv.At(stone, 1), jsonv.Marshal(jsonv.At(feet, 0))) &&
		minerJSONEqual(t, jsonv.At(stone, 3), jsonv.Marshal(jsonv.At(feet, 2))) {
		t.Errorf("under its feet: %s", shown)
	}
	// Coal ore takes a bare hand 15 s: left alone (the limit is 8 s), unless the option allows it.
	if !minerJSONEqual(t, jsonv.Get(chosen, "oreOrDirt"), `["dirt", 5, 64, 0]`) {
		t.Errorf("oreOrDirt: %s", shown)
	}
	if !minerJSONEqual(t, jsonv.Get(chosen, "slowAllowed"), `["coal_ore", 2, 64, 2]`) {
		t.Errorf("slowAllowed: %s", shown)
	}

	// A goal in the air over the floor: the search finds no step closer, so no path is held. A stop must still end
	// the walk (it was ignored without a path, and the walk ran to the 15 s stall).
	stopped := evalJS(t, host, `
		const { BlockPosGoal } = await import('azaleajs:client');
		const started = Date.now();
		const walking = client.goto(new BlockPosGoal({ x: 0, y: 90, z: 0 }));
		// Stop once the path finder has the goal: a stop handled in the same frame as the goto it follows leaves that
		// goto running, which a starved test machine can make happen with any fixed delay.
		while (!client.pathfinderState().hasGoal && Date.now() - started < 4000) await client.waitTicks(1);
		await new Promise((resolve) => setTimeout(resolve, 1000));
		client.stopPathfinding(true);
		const result = await walking;
		await client.waitTicks(2);
		const state = client.pathfinderState();
		return { millis: Date.now() - started, reached: result.reached, stalled: result.stalled ?? false,
		  hasGoal: state.hasGoal, calculating: state.calculating };
	`)
	shown = jsonv.Marshal(stopped)
	if millis, ok := jsonv.AsF64(jsonv.Get(stopped, "millis")); !ok || millis >= 5000 {
		t.Errorf("the stop did not end the walk: %s", shown)
	}
	for _, key := range []string{"reached", "stalled", "hasGoal", "calculating"} {
		if !minerJSONEqual(t, jsonv.Get(stopped, key), "false") {
			t.Errorf("%s: %s", key, shown)
		}
	}
}
