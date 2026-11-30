#!/usr/bin/env python3
"""DrivenPlayer smoke test over the drive control channel.

usage: E2E_SERVER_DIR=<server dir> drive-smoke.py <azaleajs binary> <host:port>
Starts `azaleajs drive`, connects to the port it prints, and drives the player: state, keys, mouse turn, look,
walk, chat, wait for the chat echo, window, HUD, a dialog shown from the server's console (E2E_SERVER_DIR, a server
started by scripts/server.sh: waited for, read, clicked), screenshot, quit. Exits 0 when every step answered as it
should.
"""

import base64
import json
import os
import socket
import subprocess
import sys
import threading

BINARY = sys.argv[1]
SERVER = sys.argv[2]
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SERVER_DIR = os.environ.get("E2E_SERVER_DIR")
PLAYER = "drive_smoke"
failures = []


def console_later(seconds, command):
    """Runs a command on the server's console a moment from now (while a wait_for is pending)."""
    def run():
        subprocess.run([os.path.join(ROOT, "scripts", "server.sh"), "cmd", SERVER_DIR, command], capture_output=True)
    threading.Timer(seconds, run).start()

process = subprocess.Popen([BINARY, "drive", "--server", SERVER, "--name", PLAYER], stdout=subprocess.PIPE, text=True)
line = process.stdout.readline().strip()
if not line.startswith("listening "):
    print("FAIL drive did not start:", line)
    sys.exit(1)
host, port = line.split(" ", 1)[1].rsplit(":", 1)
connection = socket.create_connection((host, int(port)))
reader = connection.makefile("r")
next_id = 0


def send(message):
    global next_id
    next_id += 1
    message["id"] = next_id
    connection.sendall((json.dumps(message) + "\n").encode())
    return json.loads(reader.readline())


def check(step, answer, condition=lambda result: True):
    ok = answer.get("ok") and condition(answer.get("result"))
    print(("ok   " if ok else "FAIL ") + step + ("" if ok else ": " + json.dumps(answer)), flush=True)
    if not ok:
        failures.append(step)
    return answer.get("result")


state = check("state", send({"op": "state"}), lambda result: "pose" in result)
check("key press W", send({"op": "key", "key": "W", "action": "press"}))
check("key release W", send({"op": "key", "key": "W", "action": "release"}))
check("key tap SPACE", send({"op": "key", "key": "SPACE"}))
check("look", send({"op": "look", "yaw": 180, "pitch": 10}), lambda result: abs(abs(result["pose"]["yaw"]) - 180) < 2)
check("turn relative", send({"tool": "mc_look", "input": {"yaw": -30, "pitch": 0, "relative": True}}))
pose = state["pose"]
check("goto", send({"op": "goto", "x": pose["x"] + 3, "z": pose["z"] - 3}), lambda result: result["outcome"] == "arrived")
check("chat", send({"op": "chat", "message": "driven over the control channel"}))
check("wait_for chat", send({"op": "wait_for", "chat": "control channel", "seconds": 5}), lambda result: result["met"] or result.get("earlierChatMatch"))
check("mouse right", send({"op": "mouse", "button": "right"}), lambda result: "result" in result)
check("window", send({"op": "window", "inventory": True}))
check("hud", send({"op": "hud"}), lambda result: "tabList" in result)
check("entities", send({"op": "entities", "limit": 3}), lambda result: isinstance(result, list))
# A dialog from the console: waited for, read, then its button clicked with the input filled (its command echoes).
if SERVER_DIR:
    dialog = ('{type:"minecraft:notice",title:"Drive check",body:{type:"minecraft:plain_message",contents:"Which way?"},'
              'inputs:[{type:"minecraft:text",key:"side",label:"Side"}],action:{label:"Go",action:'
              '{type:"minecraft:dynamic/run_command",template:"msg ' + PLAYER + ' $(side)"}}}')
    console_later(1, f"dialog show {PLAYER} {dialog}")
    check("wait_for dialog", send({"op": "wait_for", "dialog": True, "seconds": 10}),
          lambda result: result["met"] and result["by"]["dialog"]["title"] == "Drive check")
    check("dialog", send({"op": "dialog"}),
          lambda result: result["open"] and result["inputs"][0]["key"] == "side" and result["buttons"][0]["label"] == "Go")
    check("dialog_click", send({"op": "dialog_click", "button": "Go", "values": {"side": "drive-north"}}),
          lambda result: "drive-north" in json.dumps(result["chat"]) and result["dialog"] == {"open": False})
else:
    print("FAIL dialog: set E2E_SERVER_DIR so the console can show one", flush=True)
    failures.append("dialog")
shot = check("screenshot", send({"op": "screenshot", "width": 160, "height": 90}),
             lambda result: base64.b64decode(result["pngs"][0])[:4] == b"\x89PNG")
check("quit", send({"op": "quit"}))
process.wait(timeout=30)
print(f"\n{'PASSED' if not failures else 'FAILED'}: drive smoke ({len(failures)} failures)")
sys.exit(1 if failures else 0)
