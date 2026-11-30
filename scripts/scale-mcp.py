#!/usr/bin/env python3
"""Thousands of bots in one process: one `azaleajs mcp` process starts a run of <count> bots on each of the given
servers (bots_run, all at once) and watches them to the end. One 26.3 server on this machine stalls past roughly 900
players, so the bots are spread over several servers; the process holding them is one.

Every 5 s it prints the bots online in each run and in all, and the process's RSS and CPU over the last 5 s (from
/proc). At the end every run must have passed, with every bot joined and no problems.

usage: scale-mcp.py <azaleajs binary> <count per server> <seconds> <join rate> <mix> <host:port>...
Exits 0 when all of that held.
"""

import json
import os
import subprocess
import sys
import time

BINARY, COUNT, SECONDS, RATE, MIX = sys.argv[1], int(sys.argv[2]), float(sys.argv[3]), float(sys.argv[4]), sys.argv[5]
SERVERS = sys.argv[6:]
RUN_DIR = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "run")
os.makedirs(RUN_DIR, exist_ok=True)

# The process's stderr (its warnings, and AZALEAJS_DIAG's lines) goes to SCALE_STDERR when that names a file.
STDERR = open(os.environ["SCALE_STDERR"], "w") if os.environ.get("SCALE_STDERR") else subprocess.DEVNULL
process = subprocess.Popen([BINARY, "mcp", "--scripts", RUN_DIR], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=STDERR,
                           text=True, bufsize=1)
next_id = 0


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


def call(name, arguments):
    result = send("tools/call", {"name": name, "arguments": arguments})["result"]
    text = next((part["text"] for part in result["content"] if part["type"] == "text"), "null")
    try:
        value = json.loads(text)
    except json.JSONDecodeError:
        value = text
    if result.get("isError"):
        raise RuntimeError(f"{name}: {value}")
    return value


def usage(pid, last):
    """RSS in MB, and CPU in % of one core since `last` (ticks, time)."""
    with open(f"/proc/{pid}/stat") as file:
        fields = file.read().rsplit(")", 1)[1].split()
    ticks = int(fields[11]) + int(fields[12])
    rss = 0
    with open(f"/proc/{pid}/status") as file:
        for line in file:
            if line.startswith("VmRSS:"):
                rss = int(line.split()[1]) / 1024
    now = time.monotonic()
    cpu = None
    if last is not None:
        cpu = (ticks - last[0]) / os.sysconf("SC_CLK_TCK") / (now - last[1]) * 100
    return rss, cpu, (ticks, now)


def main():
    send("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "scale", "version": "1"}})
    runs = []
    for server in SERVERS:
        started = call("bots_run", {"mix": MIX, "count": COUNT, "seconds": SECONDS, "server": server, "threads": 8,
                                    "join_rate": RATE})
        runs.append((server, started["run"]))
        print(f"run {started['run']}: {COUNT} bots ({MIX}) to {server}, {RATE} joins a second, {SECONDS:.0f} s", flush=True)
    peak_rss, peak_cpu, peak_online, last = 0.0, 0.0, 0, None
    begun = time.monotonic()
    while True:
        time.sleep(5)
        rss, cpu, last = usage(process.pid, last)
        statuses = [call("bots_status", {"run": run}) for _, run in runs]
        online = [status.get("online", 0) for status in statuses]
        peak_rss = max(peak_rss, rss)
        peak_cpu = max(peak_cpu, cpu or 0)
        peak_online = max(peak_online, sum(online))
        print(f"t={time.monotonic() - begun:.0f} online={sum(online)} ({'+'.join(map(str, online))}) rss={rss:.0f}MB"
              f" cpu={cpu or 0:.0f}%", flush=True)
        if all(status["state"] != "running" for status in statuses):
            break
    print(f"scale: peak {peak_online} bots online in one process, peak RSS {peak_rss:.0f} MB, peak CPU {peak_cpu:.0f}%"
          " (of one core)", flush=True)
    ok = True
    for server, run in runs:
        report = call("bots_report", {"run": run})
        body = report.get("report", report)
        bots = body.get("bots", [])
        joined = sum(1 for bot in bots if bot.get("joined"))
        problems = body.get("problems", {})
        passed = body.get("passed")
        print(f"run {run} ({server}): {joined}/{len(bots)} joined, passed {passed}, problems {sorted(problems)}", flush=True)
        if not passed or joined != COUNT or len(bots) != COUNT or problems:
            ok = False
    process.stdin.close()
    process.wait(timeout=60)
    print("ok   scale" if ok else "FAIL scale", flush=True)
    sys.exit(0 if ok else 1)


try:
    main()
finally:
    if process.poll() is None:
        process.kill()
