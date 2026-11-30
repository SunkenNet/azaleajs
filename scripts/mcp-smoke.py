#!/usr/bin/env python3
"""The MCP smoke test: a scripted MCP client does what an agent does.

1. lists the tools (every name plain snake_case) and the bundled scripts, reads one;
2. copies a bundled archetype into its own scripts folder and changes it (a new id, a new counter);
3. starts bots running its script against the server;
4. watches them: status, log tail, problems; the GOAP tools refuse a bot with no GOAP brain;
5. stops them, reads the report, and runs again (to show an edit is picked up);
6. runs two GOAP bots with the example GOAP scripts (js/examples/goap, js/examples/sample_greeter.ts) and calls the
   GOAP and run tools on them: goap_scripts, bot_predicates, bot_facts, bot_goals, bot_actions, bot_current,
   bot_set_goal, bot_clear_goal, bot_path_to, bot_cancel, pathfinder_stats, metrics_snapshot, bots_logs,
   types_snapshot, bots_runs and, last, bots_stop;
7. drives one player by hand: launch, state, look, walk, chat, screenshot, close;
8. calls every other mc_* tool on it, with what each needs set up through the server's console: mc_players,
   bots_list, mc_scroll, mc_key and mc_stop, a chest for mc_block, mc_mouse, mc_window, mc_click_slot and
   mc_close_window, a `say` for mc_wait_for, and `/dialog show` for mc_wait_for (dialog), mc_dialog, mc_dialog_click
   and mc_dialog_close;
9. deletes its script, and calls a tool there is none of (JSON-RPC error -32602).

usage: E2E_SERVER_DIR=<server dir> mcp-smoke.py <azaleajs binary> <host:port> [scripts dir]
E2E_SERVER_DIR is a server started by scripts/server.sh (its console takes the set-up commands); without it the
console steps fail.
Exits 0 when every step did what it should, 1 otherwise; prints each step.
"""

import base64
import json
import math
import os
import re
import subprocess
import sys
import tempfile
import threading
import time

BINARY = sys.argv[1]
SERVER = sys.argv[2]
RUN_DIR = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "run")
os.makedirs(RUN_DIR, exist_ok=True)
SCRIPTS = sys.argv[3] if len(sys.argv) > 3 else tempfile.mkdtemp(prefix="mcp-smoke-scripts-", dir=RUN_DIR)
ROOT = os.path.dirname(RUN_DIR)
SERVER_DIR = os.environ.get("E2E_SERVER_DIR")

process = subprocess.Popen(
    [BINARY, "mcp", "--server", SERVER, "--scripts", SCRIPTS],
    stdin=subprocess.PIPE,
    stdout=subprocess.PIPE,
    stderr=sys.stderr,
    text=True,
    bufsize=1,
)
next_id = 0
failures = []


def send(method, params=None):
    global next_id
    next_id += 1
    message = {"jsonrpc": "2.0", "id": next_id, "method": method}
    if params is not None:
        message["params"] = params
    process.stdin.write(json.dumps(message) + "\n")
    process.stdin.flush()
    while True:
        line = process.stdout.readline()
        if not line:
            raise RuntimeError("the MCP server closed its output")
        answer = json.loads(line)
        if answer.get("id") == next_id:
            return answer


def call(name, arguments=None):
    answer = send("tools/call", {"name": name, "arguments": arguments or {}})
    result = answer["result"]
    texts = [part["text"] for part in result["content"] if part["type"] == "text"]
    images = [part for part in result["content"] if part["type"] == "image"]
    value = None
    if texts:
        try:
            value = json.loads(texts[0])
        except json.JSONDecodeError:
            value = texts[0]
    return result.get("isError", False), value, images


def console(command):
    """Runs a command on the server's console (scripts/server.sh cmd); False when there is no console."""
    if not SERVER_DIR:
        return False
    done = subprocess.run([os.path.join(ROOT, "scripts", "server.sh"), "cmd", SERVER_DIR, command], capture_output=True)
    return done.returncode == 0


def console_later(seconds, command):
    """The console command a moment from now, while a tool call waits for what it does."""
    timer = threading.Timer(seconds, console, args=(command,))
    timer.start()
    return timer


def check(step, condition, detail=""):
    mark = "ok  " if condition else "FAIL"
    print(f"{mark} {step}" + (f": {detail}" if detail else ""), flush=True)
    if not condition:
        failures.append(step)


def main():
    init = send("initialize", {"protocolVersion": "2024-11-05", "capabilities": {}, "clientInfo": {"name": "mcp-smoke", "version": "1"}})
    check("initialize", init["result"]["serverInfo"]["name"] == "azaleajs")
    process.stdin.write(json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized"}) + "\n")
    tools = send("tools/list")["result"]["tools"]
    names = {tool["name"] for tool in tools}
    wanted = {"mc_launch", "mc_screenshot", "bots_run", "bots_play", "bots_status", "bots_logs", "bots_stop", "bots_report",
              "bots_runs", "script_list", "script_bundled", "script_read", "script_write", "script_copy", "script_delete",
              "script_check", "types_snapshot", "metrics_snapshot", "pathfinder_stats", "goap_scripts", "bot_facts"}
    check("tools/list", wanted <= names, f"{len(names)} tools; missing {sorted(wanted - names)}")
    odd = sorted(name for name in names if not re.fullmatch(r"(mc|bots|script|types|metrics|pathfinder|goap|bot)_[a-z_]+", name))
    check("tools/list: every name is <group>_<name>", not odd, str(odd))

    error, listing, _ = call("script_bundled")
    bundled = [entry["name"] for entry in listing]
    check("script_bundled shows the bundled examples", "azaleajs:archetypes/wanderer" in bundled and "azaleajs:player" in bundled, f"{len(bundled)} bundled")
    error, source, _ = call("script_read", {"name": "azaleajs:archetypes/wanderer"})
    check("script_read a bundled archetype (its text)", not error and "class Wanderer" in source)

    error, copied, _ = call("script_copy", {"from": "azaleajs:archetypes/wanderer", "to": "archetypes/pacer.js"})
    check("script_copy into the scripts folder", not error, str(copied))
    error, mine, _ = call("script_read", {"name": "archetypes/pacer.js"})
    changed = (mine
               .replace("class Wanderer", "class Pacer")
               .replace("static id = 'wanderer'", "static id = 'pacer'")
               .replace("{ radius: 24, restMillis: 2000", "{ radius: 6, restMillis: 500")
               .replace("this.count('arrived');", "this.count('arrived');\n      this.count('paced');"))
    error, written, _ = call("script_write", {"name": "archetypes/pacer.js", "content": changed})
    check("script_write the changed copy", not error and written == f"wrote archetypes/pacer.js ({len(changed.encode('utf-16-le')) // 2} chars)", str(written))
    error, listing, _ = call("script_list")
    check("script_list: the scripts folder's files", not error and "archetypes/pacer.js" in listing, str(listing)[:200])
    error, checked, _ = call("script_check", {"name": "archetypes/pacer.js"})
    check("script_check loads it", not error and checked["ok"] and "Pacer" in checked["exports"], str(checked))

    error, started, _ = call("bots_run", {"bots": "pacer:2", "seconds": 25})
    check("bots_run the changed script", not error and started["state"] == "running", str(started))
    run_id = started["run"]
    time.sleep(12)
    error, status, _ = call("bots_status", {"run": run_id})
    online = [bot for bot in status["botStatus"] if bot["online"]]
    check("bots_status shows both bots online", status["state"] == "running" and len(online) == 2, json.dumps(status["botStatus"]))
    error, logs, _ = call("bots_logs", {"run": run_id, "limit": 20})
    check("bots_logs tails the run", not error and len(logs["lines"]) > 0, f"{len(logs['lines'])} lines")
    # A pacer has no GOAP brain: the GOAP tools say so.
    pacer = online[0]["name"] if online else "nobody"
    error, facts, _ = call("bot_facts", {"username": pacer})
    check("bot_facts on a bot with no GOAP brain is an error", error and facts == f"no GOAP bot {pacer} in run {run_id}", str(facts)[:200])
    error, report, _ = call("bots_stop", {"run": run_id})
    counters = report["report"]["counters"]
    check("bots_stop ends it with a report", report["state"] in ("passed", "failed") and report["report"]["bots"], report["state"])
    check("the run used the changed script", counters.get("pacer.walk", 0) > 0 and counters.get("pacer.paced", 0) > 0, json.dumps(counters))

    # Edit again and rerun: the new counter must show up (scripts load fresh each run).
    error, _, _ = call("script_write", {"name": "archetypes/pacer.js", "content": changed.replace("this.count('paced');", "this.count('paced-again');")})
    error, again, _ = call("bots_play", {"bots": "pacer:1", "seconds": 15})
    check("bots_play answers passed, the summary and the report's path", not error and "passed" in again and "summary" in again
          and os.path.isfile(again["report"]), str(again)[:200])
    with open(again["report"]) as file:
        counters = json.load(file)["counters"]
    check("a rerun picks up the edit", counters.get("pacer.paced-again", 0) > 0, json.dumps(counters))

    goap_run = goap_tools()

    error, launched, _ = call("mc_launch", {"player": "mcp_driver"})
    check("mc_launch", not error and launched.get("joined"), str(launched))
    error, state, _ = call("mc_state", {"player": "mcp_driver"})
    check("mc_state", not error and "pose" in state, str(state))
    error, looked, _ = call("mc_look", {"player": "mcp_driver", "yaw": 90, "pitch": 20})
    check("mc_look", not error and abs(looked["pose"]["yaw"] - 90) < 2, str(looked["pose"]))
    pose = state["pose"]
    error, walked, _ = call("mc_goto", {"player": "mcp_driver", "x": pose["x"] + 4, "z": pose["z"] + 2})
    check("mc_goto", not error and walked["outcome"] == "arrived", str(walked))
    error, _, _ = call("mc_chat", {"player": "mcp_driver", "message": "hello from the mcp smoke test"})
    time.sleep(1)
    error, chat, _ = call("mc_chat_log", {"player": "mcp_driver", "limit": 10})
    check("mc_chat and mc_chat_log", any("hello from the mcp smoke test" in line["text"] for line in chat), str(chat)[-200:])
    error, text, images = call("mc_screenshot", {"player": "mcp_driver", "width": 320, "height": 180})
    png = base64.b64decode(images[0]["data"]) if images else b""
    check("mc_screenshot returns a PNG", png[:8] == b"\x89PNG\r\n\x1a\n" and len(png) > 1000, f"{len(png)} bytes")
    if png:
        with open(os.path.join(SCRIPTS, "mc_screenshot.png"), "wb") as file:
            file.write(png)
    error, entities, _ = call("mc_entities", {"player": "mcp_driver", "limit": 5})
    check("mc_entities", not error and isinstance(entities, list))
    error, hud, _ = call("mc_hud", {"player": "mcp_driver"})
    check("mc_hud", not error and "tabList" in hud)
    every_other_mc_tool("mcp_driver")
    error, closed, _ = call("mc_close", {"player": "mcp_driver"})
    check("mc_close", not error)

    error, runs, _ = call("bots_runs")
    check("bots_runs lists every run, by number", not error and [entry["run"] for entry in runs] == [run_id, run_id + 1, goap_run],
          str(runs)[:300])
    error, stopped, _ = call("bots_stop", {"run": goap_run})
    check("bots_stop ends the GOAP run", not error and stopped["state"] in ("passed", "failed"), str(stopped)[:200])
    counters = stopped["report"]["counters"] if not error and "report" in stopped else {}
    walks = {key: value for key, value in counters.items() if key.startswith(("goap.walk.", "goap.interrupted."))}
    # A running walk is never cut off by the brain's own bookkeeping (a backstop replan, a plan run out); a goal met
    # stops only a walk that has arrived (the sensor and the walk share one test).
    check("the GOAP run's walks arrive and are stopped only for a reason", counters.get("goap.walk.arrived", 0) > 0
          and not any(reason in key for key in walks for reason in (".backstop.", ".exhausted.")), json.dumps(walks))
    error, deleted, _ = call("script_delete", {"name": "archetypes/pacer.js"})
    check("script_delete", not error and deleted == "deleted archetypes/pacer.js", str(deleted))
    error, deleted, _ = call("script_delete", {"name": "archetypes/pacer.js"})
    check("script_delete of a file that is gone", not error and deleted == "not found: archetypes/pacer.js", str(deleted))
    answer = send("tools/call", {"name": "no_such_tool", "arguments": {}})
    check("an unknown tool is JSON-RPC error -32602", answer.get("error", {}).get("code") == -32602, str(answer)[:200])


def every_other_mc_tool(player):
    """The mc_* tools step 7 leaves out, each doing its job; the console sets up a chest, chat and dialogs."""
    error, players, _ = call("mc_players")
    check("mc_players", not error and any(entry["player"] == player and "pose" in entry for entry in players), str(players)[:200])
    error, catalog, _ = call("bots_list")
    ids = {entry["id"] for entry in catalog["archetypes"]} if not error else set()
    check("bots_list", {"wanderer", "goap", "squad"} <= ids and isinstance(catalog["scenarios"], list), f"{len(ids)} archetypes")
    error, scrolled, _ = call("mc_scroll", {"player": player, "slot": 3})
    # The slot changes on the engine's next pass: the answer may still show the old one, so read it back.
    slot = None
    for _ in range(20):
        slot = call("mc_state", {"player": player})[1]["hotbarSlot"]
        if slot == 3:
            break
        time.sleep(0.1)
    check("mc_scroll", not error and "hotbarSlot" in scrolled and slot == 3, f"answered {scrolled.get('hotbarSlot')}, then {slot}")

    # mc_key holds W: the player walks; mc_stop lets go: it stands.
    def pose():
        return call("mc_state", {"player": player})[1]["pose"]

    def apart(a, b):
        return math.hypot(a["x"] - b["x"], a["z"] - b["z"])

    call("mc_look", {"player": player, "yaw": 0, "pitch": 0})
    time.sleep(0.5)
    # A clear, level lane ahead (the player may face a hill or a tree): air at feet and head height, stone under it.
    console(f"execute as {player} at @s run fill ^-1 ^ ^1 ^1 ^2 ^8 minecraft:air")
    console(f"execute as {player} at @s run fill ^-1 ^-1 ^1 ^1 ^-1 ^8 minecraft:stone")
    time.sleep(0.5)
    start = pose()
    error, pressed, _ = call("mc_key", {"player": player, "key": "W", "action": "press"})
    time.sleep(1.5)
    walked = pose()
    error, stopped, _ = call("mc_stop", {"player": player})
    time.sleep(0.5)
    rested = pose()
    time.sleep(1)
    still = pose()
    check("mc_key W press walks", apart(start, walked) > 0.8, f"{apart(start, walked):.2f} blocks")
    check("mc_stop lets go of the keys", not error and "pose" in stopped and apart(rested, still) < 0.2,
          f"{apart(rested, still):.2f} blocks after")
    if not SERVER_DIR:
        check("the console steps (set E2E_SERVER_DIR)", False)
        return

    # A chest in front of the player's eyes, with bread in its first slot.
    call("mc_look", {"player": player, "yaw": 0, "pitch": 0})
    time.sleep(0.5)
    # Clear the way first (the walk may have ended under a tree).
    console(f"execute as {player} at @s anchored eyes run fill ^-1 ^-1 ^1 ^1 ^1 ^3 minecraft:air")
    console(f'execute as {player} at @s anchored eyes run setblock ^ ^ ^2 '
            'minecraft:chest{Items:[{Slot:0b,id:"minecraft:bread",count:3}]}')
    looking = None
    for _ in range(20):
        time.sleep(0.25)
        looking = call("mc_state", {"player": player})[1].get("lookingAt")
        if looking and looking["block"] == "minecraft:chest":
            break
    check("a chest from the console, under the crosshair", bool(looking) and looking["block"] == "minecraft:chest", str(looking))
    if looking:
        error, block, _ = call("mc_block", {"player": player, "x": looking["x"], "y": looking["y"], "z": looking["z"]})
        check("mc_block", not error and "chest" in str(block["block"]), str(block))
    error, clicked, _ = call("mc_mouse", {"player": player, "button": "right"})
    check("mc_mouse right opens the chest", not error and clicked.get("windowOpened") is not None, str(clicked)[:200])
    error, window, _ = call("mc_window", {"player": player})
    check("mc_window", not error and window["open"] and any("bread" in json.dumps(slot) for slot in window["slots"]), str(window)[:300])
    error, took, _ = call("mc_click_slot", {"player": player, "slot": 0})
    check("mc_click_slot takes the bread", not error and "bread" in json.dumps(took["window"].get("cursor")), str(took)[:300])
    error, closed, _ = call("mc_close_window", {"player": player})
    check("mc_close_window", not error and closed["closed"], str(closed))
    error, closed, _ = call("mc_close_window", {"player": player})
    check("mc_close_window with none open", not error and not closed["closed"], str(closed))

    console_later(1, "say mcp-wait-zz")
    error, waited, _ = call("mc_wait_for", {"player": player, "chat": "mcp-wait-zz", "seconds": 10})
    check("mc_wait_for chat", not error and waited["met"] and "mcp-wait-zz" in waited["by"]["chat"], str(waited)[:200])

    # A vanilla dialog: a notice with a body line, a text input and a button whose command uses the input.
    dialog = ('{type:"minecraft:notice",title:"MCP check",body:{type:"minecraft:plain_message",contents:"Which way?"},'
              'inputs:[{type:"minecraft:text",key:"side",label:"Side"}],action:{label:"Go",action:'
              '{type:"minecraft:dynamic/run_command",template:"msg ' + player + ' $(side)"}}}')
    console_later(1, f"dialog show {player} {dialog}")
    error, waited, _ = call("mc_wait_for", {"player": player, "dialog": True, "seconds": 10})
    check("mc_wait_for dialog", not error and waited["met"] and "dialog" in waited["by"], str(waited)[:200])
    error, shown, _ = call("mc_dialog", {"player": player})
    check("mc_dialog", not error and shown["open"] and shown["title"] == "MCP check" and shown["inputs"][0]["key"] == "side"
          and shown["buttons"][0]["label"] == "Go", str(shown)[:300])
    error, pressed, _ = call("mc_dialog_click", {"player": player, "button": "Go", "values": {"side": "mcp-north"}})
    check("mc_dialog_click runs the button's command", not error and "mcp-north" in json.dumps(pressed["chat"]), str(pressed)[:300])
    console_later(1, f"dialog show {player} {dialog}")
    error, waited, _ = call("mc_wait_for", {"player": player, "dialog": True, "seconds": 10})
    error, escaped, _ = call("mc_dialog_close", {"player": player})
    error, after, _ = call("mc_dialog", {"player": player})
    check("mc_dialog_close", waited["met"] and not error and escaped["closed"] and after == {"open": False}, f"{escaped} then {after}")


def goap_tools():
    """The GOAP and run tools against two GOAP bots that run the example GOAP scripts."""
    examples = os.path.join(ROOT, "js", "examples")
    scripts = [os.path.join(examples, "goap"), os.path.join(examples, "sample_greeter.ts")]
    error, started, _ = call("bots_run", {"bots": "goap:2", "seconds": 180, "options": {"scripts": scripts}})
    check("bots_run goap:2 with the example scripts", not error and started["state"] == "running", str(started))
    goap_run = started["run"]
    bots = []
    for _ in range(40):
        error, status, _ = call("bots_status", {"run": goap_run})
        bots = status.get("botStatus", []) if not error else []
        if len([bot for bot in bots if bot["online"]]) == 2:
            break
        time.sleep(1)
    online = [bot for bot in bots if bot["online"]]
    check("bots_status shows both GOAP bots", len(online) == 2 and all(bot["archetype"] == "goap" for bot in online), json.dumps(bots)[:300])
    name = online[0]["name"] if online else "missing"
    # While the brains choose for themselves (no tool has stopped a walk yet), their walks mostly arrive.
    stats = {}
    for _ in range(40):
        error, stats, _ = call("pathfinder_stats", {"run": goap_run})
        if not error and stats["total_successes"] >= 4:
            break
        time.sleep(1)
    check("pathfinder_stats: the GOAP bots' own searches mostly find a way",
          not error and stats["total_successes"] >= 4 and stats["total_successes"] > 2 * stats["total_failures"], str(stats))

    error, logs, _ = call("bots_logs", {"run": goap_run, "bot": name, "limit": 50})
    check("bots_logs for one bot", not error and logs["lines"] and all(line["bot"] == name for line in logs["lines"]),
          str(logs)[:200])

    error, registered, _ = call("goap_scripts", {"run": goap_run})
    names = {kind: sorted(entry["name"] for entry in entries) for kind, entries in registered.items()} if not error else {}
    check("goap_scripts lists the scripts' classes",
          "DefendAgainstHostiles" in names.get("goals", []) and "FleeFromHostile" in names.get("actions", [])
          and "SwarmSensor" in names.get("sensors", []) and "QuickEatController" in names.get("controllers", [])
          and "GreeterGoal" in names.get("utilityGoals", []), json.dumps(names)[:300])
    error, predicates, _ = call("bot_predicates", {"run": goap_run})
    check("bot_predicates", not error and {"nearHostile", "atObjective", "hasMineable", "swarmed"} <= set(predicates), str(predicates)[:200])

    # The brain's own shapes: the predicates that hold and the facts; goals with insistence and satisfied; actions
    # with preconditions_met and cost; the current goal, plan and step.
    error, facts, _ = call("bot_facts", {"username": name, "run": goap_run})
    check("bot_facts: predicates and facts", not error and isinstance(facts["predicates"], list)
          and 0 < facts["facts"].get("health", 0) <= 20, str(facts)[:300])
    error, goals, _ = call("bot_goals", {"username": name})
    by_id = {goal["id"]: goal for goal in goals} if not error else {}
    check("bot_goals: the scripted goals",
          {"defend", "eat_when_hungry", "clear_blocks", "reach_objective"} <= set(by_id) and by_id["defend"]["scripted"]
          and set(by_id["defend"]) == {"id", "insistence", "satisfied", "scripted", "source"}, json.dumps(goals)[:300])
    error, actions, _ = call("bot_actions", {"username": name})
    by_id = {action["id"]: action for action in actions} if not error else {}
    check("bot_actions: the scripted actions with cost and preconditions",
          {"flee", "quick_eat", "mine_block", "move_to_objective", "wander_to_objective", "attack_hostile"} <= set(by_id)
          and by_id["quick_eat"]["cost"] == 0.9 and isinstance(by_id["flee"]["preconditions_met"], bool), json.dumps(actions)[:300])
    error, current, _ = call("bot_current", {"username": name})
    check("bot_current", not error and set(current) == {"goal", "forcedGoal", "plan", "step", "controller", "objective"},
          str(current)[:200])

    error, forced, _ = call("bot_set_goal", {"username": name, "goal_id": "clear_blocks"})
    check("bot_set_goal forces a scripted goal", not error and forced["forcedGoal"] == "clear_blocks", str(forced)[:200])
    time.sleep(1)
    error, current, _ = call("bot_current", {"username": name})
    check("the forced goal holds", not error and current["forcedGoal"] == "clear_blocks", str(current)[:200])
    error, refused, _ = call("bot_set_goal", {"username": name, "goal_id": "no_such_goal"})
    check("bot_set_goal: an unknown goal is an error", error and "no_such_goal" in str(refused), str(refused)[:120])
    error, cleared, _ = call("bot_clear_goal", {"username": name})
    check("bot_clear_goal", not error and cleared["forcedGoal"] is None, str(cleared)[:200])

    error, status, _ = call("bots_status", {"run": goap_run})
    here = next((bot["position"] for bot in status["botStatus"] if bot["name"] == name), None)
    # Somewhere a player can stand: where the other GOAP bot is now (a point picked blind may be up a tree or a cliff),
    # or a few blocks off when the two stand together.
    other = next((bot["position"] for bot in status["botStatus"] if bot["name"] != name and bot["position"]), None)
    if other and here and abs(other["x"] - here["x"]) + abs(other["z"] - here["z"]) >= 4:
        target = {"x": math.floor(other["x"]), "z": math.floor(other["z"])}
    else:
        target = {"x": round(here["x"]) + 6, "z": round(here["z"]) + 4} if here else {"x": 0, "z": 0}
    error, sent, _ = call("bot_path_to", {"username": name, **target, "arrival_radius": 1.5})
    check("bot_path_to plans for the objective", not error and sent["goal"] == "reach_objective" and sent["objective"] == target,
          str(sent)[:200])
    arrived = False
    trail = []
    at = None
    # Sampled five times a second: the bot walks some 5 blocks a second, and once there its brain takes a new wander
    # objective and walks on, so a sample a second can miss the moment it was there.
    for sample in range(150):
        time.sleep(0.2)
        error, status, _ = call("bots_status", {"run": goap_run})
        at = next((bot["position"] for bot in status["botStatus"] if bot["name"] == name), None)
        if at and abs(at["x"] - target["x"]) <= 2 and abs(at["z"] - target["z"]) <= 2:
            arrived = True
            break
        if sample % 5 == 4:
            error, current, _ = call("bot_current", {"username": name})
            trail.append({"at": at and [round(at["x"]), round(at["z"])], "goal": current.get("goal"), "step": current.get("step")}
                         if isinstance(current, dict) else str(current)[:80])
    check("the bot walks there", arrived, f"target {target}, at {at}; trail {json.dumps(trail[:12])}")
    error, cancelled, _ = call("bot_cancel", {"username": name})
    check("bot_cancel drops the plan", not error and isinstance(cancelled, dict) and "plan" in cancelled, str(cancelled)[:200])
    error, missing, _ = call("bot_facts", {"username": "nobody_here", "run": goap_run})
    check("bot_facts: an unknown bot is an error", error and missing == f"no GOAP bot nobody_here in run {goap_run}", str(missing)[:160])

    # bot_set_goal, bot_path_to and bot_cancel stopped walks on purpose: a stopped walk counts as not reached.
    error, stats, _ = call("pathfinder_stats", {"run": goap_run})
    check("pathfinder_stats after the tools", not error and stats["total_successes"] >= 4 and stats["total_requests"] >= 4
          and set(stats) == {"in_flight", "total_requests", "total_successes", "total_failures", "total_cancels"}, str(stats))
    error, metrics, _ = call("metrics_snapshot", {"run": goap_run})
    check("metrics_snapshot", not error and metrics["run"] == goap_run and metrics["in_play"] == 2
          and metrics["pathfinder"]["searches"] > 0 and metrics["planner"]["searches"] > 0 and metrics["login_ms"]["max"] > 0,
          str(metrics)[:300])
    error, types, _ = call("types_snapshot")
    check("types_snapshot", not error and "declare module 'azaleajs:goap'" in types, f"{len(types or '')} chars")
    return goap_run


try:
    main()
finally:
    process.stdin.close()
    process.wait(timeout=60)

print(f"\n{'PASSED' if not failures else 'FAILED'}: mcp smoke ({len(failures)} failures)")
sys.exit(1 if failures else 0)
