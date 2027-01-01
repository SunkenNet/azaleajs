package mcp

import (
	"fmt"

	"azaleajs/internal/js/jsonv"
)

const protocolVersion = "2024-11-05"

// runSecondsMax is bots_run's and bots_play's longest run, in seconds.
const runSecondsMax = 3600.0

const instructions = "JavaScript bots for Java and local offline Bedrock. Use edition bedrock on mc_launch, bots_run or bots_play for a headless player. Use mc_particles and mc_screenshot for resource pack tests, mc_entities, mc_use_entity and mc_use_block for behavior pack tests, mc_dialog for forms and NPCs, mc_ui for where the packs' UI files put things, and mc_bedrock_state for everything else a server can show (camera, sky, shapes, sounds, HUD, packets). Bedrock walks straight and plays no crowds. Java supports two uses. (1) Capacity stress tests: crowds of broad archetypes whose goals the gamemode defines; the default, survival, plays from nothing on a stock server (home, wood, stone and iron tools, food, a furnace, a shelter and a bed, the night under cover, with reflexes and a small weight on every other goal) (bots_list, then bots_run or bots_play with a crowd or mix such as survival:200). (2) Feature tests and A/B tests: write a script for exactly what you changed, run it against each build and compare the reports. Read the bundled scripts (script_bundled, script_read) as worked examples, copy one (script_copy) or write your own (script_write) into your scripts folder, start bots with bots_run (or bots_play to wait for the result), watch with bots_status/bots_logs, stop with bots_stop, read bots_report. Drive a single player by hand with the mc_* tools."

func strs(items ...string) []jsonv.Value {
	out := make([]jsonv.Value, len(items))
	for index, item := range items {
		out[index] = item
	}
	return out
}

func kind(name string) *jsonv.Object {
	return jsonv.Obj("type", name)
}

func intRange(minimum, maximum int64) *jsonv.Object {
	return jsonv.Obj("type", "integer", "minimum", jsonv.Int(minimum), "maximum", jsonv.Int(maximum))
}

func assetsSchema() *jsonv.Object {
	return jsonv.Obj("type", "string", "description",
		"Bedrock only: a folder or zip with the game's vanilla resource pack (an unpacked bedrock-samples) to put under the server's packs. Pictures then have the textures, models and screens of the client. Defaults to the MCP server's --bedrock-assets.")
}

func editionSchema() *jsonv.Object {
	return jsonv.Obj("type", "string", "enum", strs("java", "bedrock"), "description",
		"Bedrock uses a headless client for local offline BDS. Defaults to the MCP server's edition.")
}

func player() *jsonv.Object {
	return jsonv.Obj("type", "string", "description", "the player name, as given to mc_launch")
}

func tool(name, description string, properties *jsonv.Object, required ...string) *jsonv.Object {
	return jsonv.Obj(
		"name", name,
		"description", description,
		"inputSchema", jsonv.Obj("type", "object", "properties", properties, "required", strs(required...)),
	)
}

// withRamp adds bots_run's and bots_play's ramp: `ramp`, `hold_seconds`, and what `seconds` means with one.
func withRamp(properties *jsonv.Object) *jsonv.Object {
	properties.Set("edition", editionSchema())
	properties.Set("bedrock_assets", assetsSchema())
	properties.Set("seconds", jsonv.Obj("type", "number", "minimum", jsonv.Int(1), "maximum", jsonv.Float(runSecondsMax),
		"description", fmt.Sprintf("how long the bots play once the last one started joining (default: the scenario's, else 60); with a ramp (ramp, or the scenario's), the longest the whole run may take from the first join (default: the scenario's, else %s). Never more than %s.",
			displaySeconds(runSecondsMax), displaySeconds(runSecondsMax))))
	properties.Set("ramp", jsonv.Obj("type", "string", "description",
		"join in steps 'BOTS:EVERY' (e.g. '10:2m': 10 more bots every 2 minutes until the crowd is in); the report gets a curve (players, TPS, ping, kicks by reason, client load every 5 s) and bots_play writes it as a CSV beside the report"))
	properties.Set("hold_seconds", jsonv.Obj("type", "number", "minimum", jsonv.Int(0), "description",
		"with ramp: how long the full crowd plays once the last bot started joining (default: one step)"))
	properties.Set("sprint", jsonv.Obj("type", "boolean", "description",
		"tick as fast as the server's lockstep lets the bots (a server with a ticksync lockstep plugin) instead of every 50 ms; seconds, the ramp and every script clock are then game time (50 ms a tick), the hour's cap stays wall time; fails at once against a server that does not lockstep (default: the scenario's)"))
	return properties
}

func runProperties(described bool) *jsonv.Object {
	joinRate := jsonv.Obj("type", "number", "exclusiveMinimum", jsonv.Int(0))
	options := jsonv.Obj("type", "object")
	if described {
		joinRate.Set("description", "logins a second (default: the scenario's, else 10)")
		options.Set("description", "archetype options for every bot (e.g. { \"radius\": 8 })")
	}
	return withRamp(jsonv.Obj(
		"bots", kind("string"),
		"mix", kind("string"),
		"count", jsonv.Obj("type", "integer", "minimum", jsonv.Int(1)),
		"seconds", jsonv.Obj("type", "number", "minimum", jsonv.Int(1), "maximum", jsonv.Float(runSecondsMax), "default", jsonv.Int(60)),
		"server", kind("string"),
		"threads", intRange(1, 64),
		"join_rate", joinRate,
		"options", options,
	))
}

func position() []any {
	return []any{"x", kind("number"), "y", kind("number"), "z", kind("number")}
}

func slotSchema() *jsonv.Object {
	return jsonv.Obj("type", "object", "properties", jsonv.Obj(
		"container", jsonv.Obj("type", "string", "enum", strs("inventory", "hotbar", "armor", "offhand", "cursor", "window", "crafting")),
		"slot", jsonv.Obj("type", "integer", "minimum", jsonv.Int(0))), "required", strs("container", "slot"))
}

func playerWith(pairs ...any) *jsonv.Object {
	return jsonv.Obj(append([]any{"player", player()}, pairs...)...)
}

func tools() []jsonv.Value {
	keys := "Movement: W A S D, SPACE (jump), SHIFT (sneak), CTRL (sprint); Q drops the held stack; 1 to 9 pick a hotbar slot."
	runID := func() *jsonv.Object {
		return jsonv.Obj("type", "integer", "description", "the run id bots_run returned (default: the newest run)")
	}
	username := func() *jsonv.Object {
		return jsonv.Obj("type", "string", "description", "a bot of the run")
	}
	runOnly := func() *jsonv.Object { return jsonv.Obj("run", runID()) }
	runBot := func(pairs ...any) *jsonv.Object {
		return jsonv.Obj(append([]any{"run", runID(), "username", username()}, pairs...)...)
	}
	return []jsonv.Value{
		tool("mc_launch",
			"Join as a Java or Bedrock test player. Returns once it has spawned. server (host:port) picks the server, else the one the MCP was started for.",
			jsonv.Obj("player", player(), "edition", editionSchema(), "server", kind("string"), "bedrock_assets", assetsSchema(), "handshake_host",
				jsonv.Obj("type", "string", "description", "the host the handshake names instead of the server's, for a proxy that reads a login ticket from it")),
			"player"),
		tool("mc_close", "Disconnect a player.", playerWith(), "player"),
		tool("mc_players", "List the players this MCP has on the server, with their positions.", jsonv.NewObject()),
		tool("mc_state",
			"Position, rotation, dimension, game mode, health, food, held item and hotbar slot, the block in reach under the crosshair, loaded chunks and entity count.",
			playerWith(), "player"),
		tool("mc_particles", "Read live Bedrock particle emitters, sample world positions and draw counts.", playerWith(), "player"),
		tool("mc_record_start", "Record this Bedrock view in .azaleajs/media using FFmpeg.",
			playerWith("fps", intRange(1, 60)), "player"),
		tool("mc_record_stop", "Finish recording and return the MP4 path.", playerWith(), "player"),
		tool("mc_screenshot",
			"Bedrock returns the CPU-rendered PNG of the world and the screen: blocks with the textures and models of the server's resource packs, client entity models (geometry, animation controllers; the collision box when a model does not resolve), players, particles, shapes, sky and fog, and over it the HUD and the open form (overlay: false leaves these out; with bedrock_assets both are laid out as the client does from its UI files and the packs'), and a line listing each actor's drawn pixels and visible bones. Java is drawn from the blocks and entities its client knows (block models and textures, --resource-packs laid over vanilla; no GUI or HUD: mc_window reads an open menu, mc_hud the HUD): a PNG, plus where it stands and what it looks at.",
			playerWith(
				"width", jsonv.Obj("type", "integer", "minimum", jsonv.Int(64), "maximum", jsonv.Int(1280), "default", jsonv.Int(640)),
				"height", jsonv.Obj("type", "integer", "minimum", jsonv.Int(64), "maximum", jsonv.Int(720), "default", jsonv.Int(360)),
				"overlay", jsonv.Obj("type", "boolean", "default", true)),
			"player"),
		tool("mc_goto", "Walk to a position with the path finder, until within a block of it or a minute passes.",
			playerWith(position()...), "player", "x", "z"),
		tool("mc_stop", "Stop walking and release every held key.", playerWith(), "player"),
		tool("mc_chat", "Send a chat message; a leading / runs it as a command. Read the answer with mc_chat_log.",
			playerWith("message", kind("string")), "player", "message"),
		tool("mc_chat_log", "Chat and system messages shown to the player, oldest first.",
			playerWith("limit", jsonv.Obj("type", "integer", "minimum", jsonv.Int(1), "maximum", jsonv.Int(200), "default", jsonv.Int(30))),
			"player"),
		tool("mc_key", "Press, release or tap a key. "+keys,
			playerWith("key", kind("string"), "action",
				jsonv.Obj("type", "string", "enum", strs("press", "release", "tap"), "default", "tap")),
			"player", "key"),
		tool("mc_mouse",
			"Right-click uses an entity, block or held item. Left-click hits an entity or breaks a block. Middle-click picks (Bedrock only). windowOpened gives the title of a window the click opened.",
			playerWith("button", jsonv.Obj("type", "string", "enum", strs("left", "right", "middle"))), "player", "button"),
		tool("mc_use_entity", "Use, attack or pick (Bedrock only) an entity in reach by its id from mc_entities, without aiming.",
			playerWith("id", kind("integer"), "action", jsonv.Obj("type", "string", "enum", strs("use", "attack", "pick"), "default", "use")),
			"player", "id"),
		tool("mc_use_block",
			"Use a block in reach by its position: places the held block against its face or opens it. break mines it and waits until it is gone (on Bedrock give seconds where a bare hand is not what it takes); pick is Bedrock only. Returns the block before and after and the one beside the face.",
			playerWith(append(position(), "action", jsonv.Obj("type", "string", "enum", strs("use", "break", "pick"), "default", "use"),
				"face", jsonv.Obj("type", "string", "enum", strs("down", "up", "north", "south", "west", "east"), "default", "up"),
				"seconds", jsonv.Obj("type", "number", "minimum", jsonv.Int(0), "maximum", jsonv.Int(30)))...),
			"player", "x", "y", "z"),
		tool("mc_look",
			"Turn the view. Absolute by default (yaw 0 = south/+z, 90 = west/-x, 180 = north, -90 = east; pitch 90 = down, -90 = up); relative adds to the current angles.",
			playerWith("yaw", kind("number"), "pitch", jsonv.Obj("type", "number", "default", jsonv.Int(0)), "relative",
				jsonv.Obj("type", "boolean", "default", false)),
			"player", "yaw"),
		tool("mc_scroll", "Pick a hotbar slot (0 to 8).", playerWith("slot", intRange(0, 8)), "player", "slot"),
		tool("mc_block", "The block state at a position as this player's client knows it. On Bedrock also its properties, boxes, light, biome, block entity (the texts of a sign) and the components of a custom block.",
			playerWith(position()...), "player", "x", "y", "z"),
		tool("mc_window",
			"The open window: title, type, size and its filled slots (slot, name, label, lore, count), the cursor, or { open: false }. inventory: true adds the player's own slots.",
			playerWith("inventory", jsonv.Obj("type", "boolean", "default", false)), "player"),
		tool("mc_click_slot",
			"Click a slot of the open window (or the inventory): left, right, or shift. Waits up to a second for the server's answer and returns it, the window afterwards and new chat.",
			playerWith(
				"slot", jsonv.Obj("type", "integer", "minimum", jsonv.Int(0)),
				"button", jsonv.Obj("type", "string", "enum", strs("left", "right"), "default", "left"),
				"shift", jsonv.Obj("type", "boolean", "default", false)),
			"player", "slot"),
		tool("mc_close_window", "Close the open window, as Escape does.", playerWith(), "player"),
		tool("mc_move_item",
			"Bedrock only: move items between two slots, or drop them without to. Containers: inventory (0 to 8 the hotbar, 9 to 35 the rest), armor, offhand, cursor, window, crafting. Different items change places. Returns what the server answered and the slots afterwards.",
			playerWith("from", slotSchema(), "to", slotSchema(), "count", jsonv.Obj("type", "integer", "minimum", jsonv.Int(1), "description", "default: the whole stack")),
			"player", "from"),
		tool("mc_map", "Bedrock only: the held map, or the one with this id, as a PNG file with its decorations.",
			playerWith("id", kind("string")), "player"),
		tool("mc_hud", "The HUD as text: sidebar, tab list, last title/subtitle/action bar, boss bars. On Bedrock also popups, toasts, effects, hidden elements, input locks and the locator bar.", playerWith(), "player"),
		tool("mc_bedrock_state",
			"What a Bedrock player knows, by topic: actors, asserts (what a debug build of the client would stop at, with the packet and why), audio, camera, chunks, data_screens, data_store, dialog, dialog_answers, form, frame, hud, inventory, latest (other packets by name), level_events, maps, messages, npc, packets (how many of each came, which this client ignores), particles, player, players, problems (what it could not show and why), registry, screens, session, settings_form, shapes, sign, sky, sounds, world. Without topics the parts that change every tick.",
			playerWith("topics", jsonv.Obj("type", "array", "items", kind("string"))), "player"),
		tool("mc_ui",
			"Bedrock only, with bedrock_assets: the screen in front (a form, chest, NPC) or the HUD as the client lays out its JSON UI files and those of the server's packs. Without x and y every part that shows, with its name, text or texture, and its place in pixels of the interface (size tells how many there are; a picture shows the same layout, larger); name leaves only the parts with it. With x and y it moves the mouse there (point), clicks or scrolls, and returns what was under the mouse, its hover text and what the click did.",
			playerWith("name", jsonv.Obj("type", "string", "description", "part of a name, type, text, texture or button"),
				"x", kind("number"), "y", kind("number"), "action", jsonv.Obj("type", "string", "enum", strs("point", "click", "scroll"), "default", "point"),
				"button", jsonv.Obj("type", "string", "enum", strs("left", "right"), "default", "left"), "shift", jsonv.Obj("type", "boolean", "default", false),
				"text", jsonv.Obj("type", "string", "description", "typed into the field that is clicked"),
				"by", jsonv.Obj("type", "number", "description", "how many pixels to scroll, down when positive", "default", jsonv.Int(20))),
			"player"),
		tool("mc_bedrock_registry",
			"What a Bedrock server registered: the names of a kind, or with name one entry in full (a custom block's states, components and boxes; an item's components; an entity's properties). packets is what this client does with each packet.",
			playerWith("kind", jsonv.Obj("type", "string", "enum", strs("blocks", "items", "biomes", "dimensions", "entities", "commands", "recipes", "trims", "rules", "shapes", "packets")),
				"name", kind("string")), "player", "kind"),
		tool("mc_dialog", "The open dialog as text: title, body, inputs (a dropdown with its options) and buttons with what each does; or { open: false }. On Bedrock a form, an NPC's dialogue, a data driven screen, a sign to write or the death screen; what is disabled says so.",
			playerWith(), "player"),
		tool("mc_dialog_click",
			"Press a dialog button (number or label) after setting inputs by key (on Bedrock also by label; any button submits a form of inputs, and a data driven screen takes values without a button). Refuses what the client would not let the player use, such as a disabled button. Returns what the click did, the dialog afterwards and new chat.",
			playerWith("button", jsonv.Obj("type", strs("integer", "string")), "values",
				jsonv.Obj("type", "object", "default", jsonv.NewObject())),
			"player"),
		tool("mc_dialog_close", "Close the open dialog as Escape does. busy answers a Bedrock form as a player who cannot see it now.",
			playerWith("busy", jsonv.Obj("type", "boolean", "default", false)), "player"),
		tool("mc_wait_for",
			"Wait until a chat line matches chat (case-insensitive regex), a window opens, a dialog is shown, or the player comes near a point; at most seconds.",
			playerWith(
				"chat", kind("string"),
				"window", jsonv.Obj("type", "boolean", "default", false),
				"dialog", jsonv.Obj("type", "boolean", "default", false),
				"near", jsonv.Obj("type", "object", "properties", jsonv.Obj(append(position(), "distance",
					jsonv.Obj("type", "number", "default", jsonv.Int(2)))...)),
				"seconds", jsonv.Obj("type", "number", "minimum", jsonv.Int(1), "maximum", jsonv.Int(60), "default", jsonv.Int(10))),
			"player"),
		tool("mc_entities",
			"Entities near the player, nearest first: id, type, name and position. On Bedrock also flags, name tag, equipment, effects, rider and seat, animations the server played, recent events, the synced variant and properties, and the client model: animation controller states, landmarks (bone pivots in world coordinates) and resolution problems.",
			playerWith("limit", jsonv.Obj("type", "integer", "minimum", jsonv.Int(1), "maximum", jsonv.Int(200), "default", jsonv.Int(20))),
			"player"),
		tool("bots_list",
			"The archetypes and scenarios a run can use: the bundled ones (worked examples you can read with script_read and copy with script_copy) and your scripts folder's.",
			jsonv.NewObject()),
		tool("bots_run",
			"Start bots in the background and return a run id at once. bots is a scenario name, an ad hoc crowd 'archetype[:count],...', or a script file (e.g. one you wrote with script_write: 'archetypes/my-miner.js' resolves in your scripts folder); or give mix 'archetype:weight,...' with count. Watch with bots_status / bots_logs, stop with bots_stop, read bots_report.",
			runProperties(true)),
		tool("bots_play",
			"Like bots_run, but wait for the end: returns passed, the summary table (every problem a player should never see) and the JSON report's path (.azaleajs/reports/).",
			runProperties(false)),
		tool("bots_status",
			"A run's state (running, passed, failed or broken), each bot's archetype, current step, position, health and whether it is online, and the counters so far.",
			runOnly()),
		tool("bots_logs",
			"A run's log lines after `since` (chat the bots saw, joins, problems, errors), newest last; filter by bot or kind (chat, problem, error, join, ended).",
			jsonv.Obj("run", runID(), "since", jsonv.Obj("type", "integer", "default", jsonv.Int(0)), "limit",
				jsonv.Obj("type", "integer", "default", jsonv.Int(100)), "bot", kind("string"), "kind", kind("string"))),
		tool("bots_report", "The run's report (JSON and the summary table); while it runs, the report so far.", runOnly()),
		tool("bots_stop", "Stop a run's bots (their teardown runs) and wait for the report.", runOnly()),
		tool("bots_runs", "Every run this MCP has, newest last.", jsonv.NewObject()),
		tool("script_list", "The files in your scripts folder, by path.", jsonv.NewObject()),
		tool("script_bundled",
			"Bundled scripts (azaleajs:... specifiers: the library modules, every archetype and scenario, examples), each with what it is about.",
			jsonv.NewObject()),
		tool("script_read",
			"A script's source as text: a file in your scripts folder by relative path, or a bundled one by specifier (azaleajs:archetypes/miner, azaleajs:player).",
			jsonv.Obj("name", kind("string")), "name"),
		tool("script_write",
			"Write (or replace) a file in your scripts folder (a name with no extension gets .ts). archetypes/<x>.js holds archetype classes, scenarios/<x>.js scenarios, goals/<facet>/<x>.js goals, reactions/<x>.js reactions, classes/<x>.js class rules (a later id wins), azaleajs/<x>.js overrides the bundled azaleajs:<x>. The next bots_run loads it; running GOAP brains reload it.",
			jsonv.Obj("name", kind("string"), "content", kind("string")), "name", "content"),
		tool("script_copy",
			"Copy a bundled script into your scripts folder to change it (default: the same relative path, which overrides the bundled one; give `to` for a new name).",
			jsonv.Obj("from", kind("string"), "to", kind("string")), "from"),
		tool("script_delete", "Delete a file from your scripts folder.", jsonv.Obj("name", kind("string")), "name"),
		tool("script_check", "Load a script (bundled or yours) and report what it exports, or the syntax / import error.",
			jsonv.Obj("name", kind("string")), "name"),
		tool("types_snapshot", "The TypeScript declarations of the script API (azaleajs.d.ts).", jsonv.NewObject()),
		tool("metrics_snapshot",
			"A run's metrics: bots in play, connects, logins, spawns, disconnects, kicks, errors, packets, path and plan searches, login, path and plan latencies, kicks by reason, client ticks given up, memory, and over the last 10 to 20 s the server TPS, rtt and ack p50/p99, client tick p99 and CPU.",
			runOnly()),
		tool("pathfinder_stats",
			"A run's path finder: searches under way and the totals (requests, successes, failures, cancels).", runOnly()),
		tool("goap_scripts", "The GOAP goals, actions, sensors and controllers your scripts registered (azaleajs:goap).",
			runOnly()),
		tool("bot_facts", "A GOAP bot's blackboard: the predicates that hold and the facts, what the planner sees.",
			runBot(), "username"),
		tool("bot_goals",
			"A bot's goals: a GOAP bot's with their insistence and whether each is satisfied; a goal-pursuing bot's (survival) with weight, params, score now and whether done.",
			runBot(), "username"),
		tool("bot_actions", "A GOAP bot's actions with whether their preconditions hold and their cost.", runBot(),
			"username"),
		tool("bot_current",
			"A bot's current goal, plan and step (a survival bot's also its need-tree, progress and recent log).", runBot(),
			"username"),
		tool("bot_set_goal",
			"Force a bot's goal; a goal-pursuing bot (survival) takes `params`, e.g. {\"item\": \"iron_pickaxe\"} for obtain or {\"class\": \"hostile\", \"tier\": [1, 4]} for hunt.",
			runBot("goal_id", kind("string"), "params", kind("object")), "username", "goal_id"),
		tool("bot_clear_goal", "Clear a forced goal.", runBot(), "username"),
		tool("bot_path_to", "Send a GOAP bot to x, z.",
			runBot("x", kind("number"), "z", kind("number"), "arrival_radius", jsonv.Obj("type", "number", "default", jsonv.Float(1.5))),
			"username", "x", "z"),
		tool("bot_cancel", "Stop a GOAP bot's walk and plan.", runBot(), "username"),
		tool("bot_predicates", "The GOAP predicate names.", runOnly()),
	}
}

var toolNames = func() map[string]bool {
	names := map[string]bool{}
	for _, entry := range tools() {
		name, _ := jsonv.AsString(jsonv.Get(entry, "name"))
		names[name] = true
	}
	return names
}()

func knownTool(name string) bool {
	return toolNames[name]
}
