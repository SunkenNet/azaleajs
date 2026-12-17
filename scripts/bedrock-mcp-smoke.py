#!/usr/bin/env python3
"""Drive the shared script fixture through the same stdio tools used by agents."""
import base64
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

# A generated script: the same checks for any actor type, controller alias and
# states, filled in from the fixture so nothing in the client is specific to it.
GENERATED = """import {{ Client }} from 'azaleajs:client';
import {{ report }} from 'azaleajs:report';

const client = Client.join({{ username: 'GeneratedTest' }});
const kind = {kind!r};
const alias = {alias!r};

async function until(stage, id, predicate) {{
  for (let tick = 0; tick < 200; tick++) {{
    await client.waitTicks(1);
    const actor = id === null ? client.nearestEntity(e => e.kind === kind, 10) : client.entity(id);
    if (actor?.model && predicate(actor.model, actor)) return actor;
  }}
  throw new Error(stage + ' timed out');
}}

client.once('spawn', async () => {{
  try {{
    await client.waitTicks(15);
    client.sendCommand('fill ~-2 230 ~-2 ~4 230 ~5 white_concrete');
    client.sendCommand('execute align xz run tp @s ~0.5 231 ~0.5 0 0');
    await client.waitTicks(15);
    client.setDirection(0, 0);
    client.sendCommand('summon ' + kind + ' ~ ~1 ~3 180 0');
    const actor = await until('spawn', null, m => !m.fallback && m.controllers[alias]?.state === {idle!r});
    const shot = client.screenshot({{}}).actors.find(a => a.runtime_id === actor.id);
    if (!shot?.model || shot.pixels < 100) throw new Error('model not drawn ' + JSON.stringify(shot));
    if (!client.entityInteract(actor.id)) throw new Error('interaction failed');
    const grown = await until('growth', actor.id, m => m.controllers[alias].state === {growth!r});
    client.sendCommand({recover!r});
    const back = await until('recovery', actor.id, m => m.controllers[alias].state === {rest!r} && m.controllers[alias].entered >= 2);
    client.sendCommand({remove!r});
    report.section('generated', {{ kind, growth: grown.model.controllers[alias].entered, rest: back.model.controllers[alias].entered }});
  }} catch (error) {{
    report.problem('generated', client.username(), String(error));
  }} finally {{
    client.disconnect();
  }}
}});
"""


def smoke(process):
    def rpc(method, params):
        request = {"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
        process.stdin.write(json.dumps(request) + "\n")
        process.stdin.flush()
        reply = json.loads(process.stdout.readline())
        if "error" in reply or reply["result"].get("isError"):
            raise RuntimeError(reply)
        return reply["result"]

    def call(tool, /, **args):
        parts = rpc("tools/call", {"name": tool, "arguments": args})["content"]
        if tool == "mc_screenshot":
            return base64.b64decode(parts[1]["data"])
        try:
            return json.loads(parts[0]["text"])
        except json.JSONDecodeError:
            return parts[0]["text"]

    rpc("initialize", {"protocolVersion": "2024-11-05", "capabilities": {},
                       "clientInfo": {"name": "bedrock-smoke", "version": "1"}})
    process.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
    fixture = "azaleajs:examples/bedrock-visual"
    assert fixture in {s["name"] for s in call("script_bundled")}
    call("script_copy", **{"from": fixture, "to": "camera.js"})
    result = call("bots_play", bots="camera.js", edition="bedrock", seconds=90)
    assert result["passed"], result
    report = json.loads(Path(result["report"]).read_text())
    assert report["edition"] == "bedrock" and len(report["views"]) == 6, report
    if trace := os.getenv("AZALEAJS_BEDROCK_TRACE"):
        assert len(list(Path(trace).glob("view-*.gz"))) == len(report["views"])
    print("Verified the bundled fixture through script_copy and bots_play")

    call("script_copy", **{"from": "azaleajs:examples/bedrock-entities", "to": "actors.js"})
    result = call("bots_play", bots="actors.js", edition="bedrock", seconds=45)
    report = json.loads(Path(result["report"]).read_text())
    assert result["passed"] and report.get("actorTest", {}).get("removed"), report
    logs = call("bots_logs", run=result["run"], kind="console")
    assert any("Verified add-on entity spawn" in line["text"] for line in logs["lines"]), logs
    print("Verified add-on component changes and actor lifecycle", report["actorTest"])
    assert report.get("modelTest"), report
    print("Verified pack models, landmarks, occlusion and animation controllers for both asset variants")

    # The second asset variant through a script written by the agent.
    for spec in ({"kind": "labtest:lantern", "alias": "phases", "idle": "rest", "growth": "growing", "rest": "rest",
                  "recover": "event entity @e[type=labtest:lantern] labtest:recover",
                  "remove": "event entity @e[type=labtest:lantern] labtest:remove"},
                 {"kind": "azaleajs:probe", "alias": "motion", "idle": "idle", "growth": "raise", "rest": "idle",
                  "recover": "event entity @e[type=azaleajs:probe] azaleajs:idle",
                  "remove": "event entity @e[type=azaleajs:probe] azaleajs:remove"}):
        name = "generated-" + spec["kind"].split(":")[1] + ".js"
        call("script_write", name=name, content=GENERATED.format(**spec))
        result = call("bots_play", bots=name, edition="bedrock", seconds=60)
        generated = json.loads(Path(result["report"]).read_text())
        assert result["passed"] and generated.get("generated"), generated
    print("Verified generated scripts for both asset variants through script_write and bots_play")

    call("script_copy", **{"from": "azaleajs:examples/bedrock-entity-stage", "to": "stage.js"})
    result = call("bots_play", bots="stage.js", edition="bedrock", seconds=150)
    stage = json.loads(Path(result["report"]).read_text())
    assert result["passed"] and stage.get("stage", {}).get("frames", 0) > 1400, stage.get("stage")
    print("Recorded the entity stage movie trace", stage["stage"]["frames"], "ticks")

    player = "McpTest"
    joined = call("mc_launch", player=player, edition="bedrock")
    assert joined["joined"], joined
    state = call("mc_state", player=player)
    assert state["loadedChunks"] > 0, state
    pose = state["pose"]
    block = call("mc_block", player=player, x=pose["x"], y=pose["y"] - .5, z=pose["z"])
    assert block["block"].startswith("minecraft:"), block
    # Check the server's block update after using an item through the interactive API.
    for command in ("give @s stone 5", "setblock ~ 200 ~ white_concrete",
                    "setblock ~ 202 ~2 air", "setblock ~ 202 ~3 red_concrete",
                    "execute align xz run tp @s ~0.5 201 ~0.5 0 0"):
        call("mc_chat", player=player, message="/" + command)

    def block_at(distance):
        return call("mc_block", player=player, x=pose["x"], y=202, z=pose["z"] + distance)["block"]

    for _ in range(50):
        if block_at(3) == "minecraft:red_concrete" and call("mc_state", player=player)["heldItem"]:
            break
        time.sleep(.1)
    assert block_at(2) == "minecraft:air" and block_at(3) == "minecraft:red_concrete"
    call("mc_look", player=player, yaw=0, pitch=0)
    call("mc_mouse", player=player, button="right")
    assert block_at(2) == "minecraft:stone", block_at(2)
    call("mc_mouse", player=player, button="left")
    assert call("mc_screenshot", player=player).startswith(b"\x89PNG")
    # Spawn a new probe in a clear lane. Only a real use-on-entity
    # transaction can trigger the behavior pack's growth event here.
    call("mc_chat", player=player, message="/summon azaleajs:probe ~ ~1 ~-3")
    call("mc_look", player=player, yaw=180, pitch=0)

    def probe_at(height, name=None):
        for _ in range(50):
            nearby = call("mc_entities", player=player)
            for actor in nearby:
                if (actor["kind"] == "azaleajs:probe" and abs(actor["height"] - height) < .01
                        and (name is None or actor["name"] == name)):
                    assert abs(actor["width"] - 1.25) < .01, actor
                    return actor["id"]
            time.sleep(.1)
        raise AssertionError((height, nearby))

    probe = probe_at(1.5)

    def probe_state():
        for actor in call("mc_entities", player=player):
            if actor["id"] == probe:
                return actor.get("model", {}).get("states", {}).get("motion")
        return None

    def wait_state(state):
        # The model summary appears once the client has animated the new actor.
        for _ in range(50):
            if probe_state() == state:
                return
            time.sleep(.1)
        raise AssertionError((state, call("mc_entities", player=player)))

    wait_state("idle")
    call("mc_mouse", player=player, button="right")
    assert probe_at(3, "Probe 1") == probe
    wait_state("raise")
    print("Verified mc_entities, model state and server-confirmed add-on interaction via mc_mouse")
    text = rpc("tools/call", {"name": "mc_screenshot", "arguments": {"player": player}})["content"][0]["text"]
    shots = json.loads(text.split("actors ", 1)[1])
    assert any(a["id"] == probe and a["model"] and a["pixels"] > 0 for a in shots), shots
    print("Verified mc_screenshot reports the drawn pack model")
    call("mc_close", player=player)
    print("Verified mc_launch, mc_state, mc_block, mouse placement, mc_screenshot and mc_close")


if __name__ == "__main__":
    binary, server = sys.argv[1:]
    with tempfile.TemporaryDirectory() as scripts:
        with subprocess.Popen([binary, "mcp", "--edition", "bedrock", "--server", server, "--scripts", scripts],
                              text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as child:
            try:
                smoke(child)
            finally:
                child.stdin.close()
