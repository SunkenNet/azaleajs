#!/usr/bin/env python3
"""Checks e2e runs: every bot joined, nobody was kicked, no problems, each archetype's own sign of work, and what the
run printed where.

usage:
  e2e-check.py archetype <archetype> <report.json>      one archetype run alone
  e2e-check.py goap-scripts <report.json>               goap with the example GOAP scripts: all registered, each ran
  e2e-check.py mix <report.json> <count> [<log>]        the big mix: everyone joined, zero problems (kicks included);
                                                        with its log, the progress lines show tps and rtt over 0
  e2e-check.py run-lines <stdout> <stderr> <report.json> <host:port>
                                                        a two-bot mix: start line and progress lines on stderr, the
                                                        summary and report path on stdout, bot_0 and bot_1, totals
  e2e-check.py scenario-server <stdout> <stderr> <report.json> <host:port>
                                                        a --json --quiet run of a scenario naming its server: the
                                                        report on stdout, the start line to that server, no progress
  e2e-check.py sessions <report.json>                   the session run: rejoins happened, nothing broke
  e2e-check.py counter <report.json> <name>             a run that counted <name> at least once
  e2e-check.py problem <report.json> <kind>             a run that reported a problem of <kind>
  e2e-check.py builtin-checks <report.json>             the five built-in chat checks, each tripped by the server's line
                                                        and by no bot's own line
  e2e-check.py brain-profiles <report.json> <id> <a,b>  a GOAP run with -o profiles=[a,b]: one bot each, each planned,
                                                        and each ran as its profile (only the skirmisher fights)
  e2e-check.py squads <report.json>                     a squad of four placed small_shelter blocks and, once husks
                                                        came, ran DefendArea: a lookout scanned, combatants fought
  e2e-check.py drifter-homes <log> <report.json>        drifter bots St_0 and St_1 reached their hashed homes, with a
                                                        progress line every 4 s and the logins timed
  e2e-check.py prometheus <bin> <host:port> <log>       runs two roam bots with --prometheus-port on a free port,
                                                        scrapes /metrics during the run and checks it
  e2e-check.py mcp-port <bin> <host:port> <log>         runs two idle bots with --mcp-port on a free port and calls
                                                        the MCP tools on the live run through `azaleajs mcp-bridge`
  e2e-check.py png <file.png>                           a screenshot that is not one solid colour
Prints one line (ok/FAIL) and exits 0/1.
"""

import json
import os
import re
import socket
import struct
import subprocess
import sys
import time
import urllib.request
import zlib

# What an archetype must have counted (any of the patterns, each with a value > 0) to show it did its job.
SIGNS = {
    "afk": [r"^afk\.look$"],
    "autonomous": [r"^autonomous\.plans$"],
    "brawler": [r"^brawler\.chose\."],
    "builder": [r"^builder\.placed$"],
    "casual": [r"^casual\.chose\."],
    "chaos": [r"^chaos\.(slot|sneak|swing|use|look|drop|text|command|badSlot|offhand)$"],
    "chatter": [r"^chatter\.say$"],
    "clicker": [r"^clicker\.(use-item|use-block|use-npc|menus|click-slot)$"],
    "commander": [r"^commander\.run$"],
    "crowd": [r"^crowd\.mill$"],
    "eat": [r"^eat\.ate\."],
    "explorer": [r"^explorer\.blocks-travelled$"],
    "fighter": [r"^fighter\.hits$"],
    "flee": [r"^flee\.run$"],
    "follower": [r"^follower\.follow$"],
    "fuzzer": [r"^fuzzer\.run$"],
    "gatherer": [r"^gatherer\.(pick-up|opened)$"],
    "goap": [r"^goap\.plans$"],
    "hide": [r"^hide\.(take-cover|in-cover|no-cover)$"],
    "hopper": [r"^hopper\.rejoin$"],
    "hunter": [r"^hunter\.hits$"],
    "idle": [r"^idle\.stood$"],
    "idler": [r"^idler\.look$"],
    "investigate": [r"^investigate\.go-look$"],
    "lumberjack": [r"^lumberjack\.logs$"],
    "miner": [r"^miner\.broken$"],
    "random-walk": [r"^random-walk\.blocks-walked$"],
    "roam": [r"^roam\.roam$"],
    "scout": [r"^scout\.chose\."],
    "socialite": [r"^socialite\.chose\."],
    "squad": [r"^squad\.(placed|gathered|hits)$"],
    "drifter": [r"^drifter\.(roam|mine)$"],
    "survival": [r"^survival\.chose\."],
    "survivor": [r"^survivor\.chose\."],
    "wanderer": [r"^wanderer\.(arrived|blocks-walked)$"],
}


def load(path):
    with open(path) as file:
        return json.load(file)


def read_lines(path):
    with open(path, errors="replace") as file:
        return file.read().splitlines()


def fail(message):
    print("FAIL " + message)
    sys.exit(1)


def ok(message):
    print("ok   " + message)
    sys.exit(0)


def free_port():
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        return probe.getsockname()[1]


def check_archetype(archetype, path):
    report = load(path)
    bots = report["bots"]
    joined = [bot for bot in bots if bot["joined"]]
    counters = report["counters"]
    problems = report["problems"]
    if len(joined) != len(bots) or not bots:
        fail(f"{archetype}: {len(joined)}/{len(bots)} joined")
    kicks = problems.get("kick", {}).get("count", 0)
    if kicks:
        fail(f"{archetype}: kicked: {problems['kick']['examples']}")
    if problems:
        detail = {kind: entry["examples"][:2] for kind, entry in problems.items()}
        fail(f"{archetype}: problems {json.dumps(detail)}")
    signs = SIGNS.get(archetype)
    if signs is None:
        fail(f"{archetype}: no sign of work defined")
    shown = {name: value for name, value in counters.items() if value > 0 and any(re.search(sign, name) for sign in signs)}
    if not shown:
        fail(f"{archetype}: no sign of work ({signs}); counters {json.dumps(counters)}")
    ok(f"{archetype}: {len(joined)} joined, signs {json.dumps(shown)}")


# The example GOAP scripts (js/examples/goap, js/examples/sample_greeter.ts) on the goap archetype: what each
# registered (goap.registered.<kind>.<id>, one per bot) and a sign that each ran.
GOAP_SCRIPTS_REGISTERED = [
    "goal.defend", "goal.eat_when_hungry", "goal.clear_blocks", "goal.reach_objective",
    "action.flee", "action.mine_block", "action.move_to_objective", "action.wander_to_objective", "action.quick_eat",
    "controller.quickEat", "sensor.SwarmSensor", "utility.scripted_greeter",
]
GOAP_SCRIPTS_RAN = {
    "ReachObjective (chosen)": r"^goap\.scripted\.goal\.reach_objective$",
    "MoveToObjective/WanderToObjective (walked)": r"^goap\.scripted\.step\.(move_to_objective|wander_to_objective)$",
    "ClearNearbyBlocks (chosen)": r"^goap\.scripted\.goal\.clear_blocks$",
    "MineBlock (mined)": r"^goap\.scripted\.step\.mine_block$",
    "EatWhenHungry (chosen)": r"^goap\.scripted\.goal\.eat_when_hungry$",
    "QuickEat (stepped)": r"^goap\.scripted\.step\.quick_eat$",
    "QuickEatController (ran)": r"^goap\.scripted\.controller\.quickEat$",
    "DefendAgainstHostiles (chosen)": r"^goap\.scripted\.goal\.defend$",
    "FleeFromHostile (fled)": r"^goap\.scripted\.step\.flee$",
    "SwarmSensor (sensed)": r"^goap\.scripted\.sensor\.SwarmSensor$",
    "GreeterGoal (ran)": r"^goap\.utility\.scripted_greeter$",
}


def check_goap_scripts(path):
    report = load(path)
    bots = report["bots"]
    joined = [bot for bot in bots if bot["joined"]]
    counters = report["counters"]
    problems = report["problems"]
    if len(joined) != len(bots) or not bots:
        fail(f"goap scripts: {len(joined)}/{len(bots)} joined")
    if problems:
        detail = {kind: entry["examples"][:2] for kind, entry in problems.items()}
        fail(f"goap scripts: problems {json.dumps(detail)[:600]}")
    missing = [name for name in GOAP_SCRIPTS_REGISTERED if counters.get("goap.registered." + name, 0) != len(bots)]
    if missing:
        fail(f"goap scripts: not registered: {missing}; counters {json.dumps(counters)[:600]}")
    ran = {}
    idle = []
    for label, pattern in GOAP_SCRIPTS_RAN.items():
        total = sum(value for name, value in counters.items() if re.search(pattern, name))
        if total > 0:
            ran[label] = total
        else:
            idle.append(label)
    if idle:
        scripted = {name: value for name, value in counters.items() if ".scripted." in name or ".utility." in name}
        fail(f"goap scripts: never ran: {idle}; scripted counters {json.dumps(scripted)[:600]}")
    ok(f"goap scripts: {len(joined)} joined, {len(GOAP_SCRIPTS_REGISTERED)} registered, ran {json.dumps(ran)}")


# The progress line: t, online and joined, tps from the server's game time, rtt p50/p99 from the bots' pings.
PROGRESS_LINE = re.compile(
    r"^t=(\d+)s online=(\d+) joined=(\d+) lost=\d+ kicks=\d+ errors=\d+ tps=([\d.]+) rtt=([\d.]+)/([\d.]+)ms "
    r"login_p99=(\d+)ms moves=[\d.]+/s digs=[\d.]+/s places=[\d.]+/s attacks=[\d.]+/s chat=[\d.]+/s paths=[\d.]+/s "
    r"goals=\d+/\d+ plan=[\d.]+ms/s chunks=\d+ rx=[\d.]+MB/s deaths=\d+ cpu_max=\d+% rss=\d+MB$")


def progress_lines(lines, what):
    """The progress lines among `lines`, each in the progress line's format."""
    found = [line for line in lines if line.startswith("t=")]
    bad = [line for line in found if not PROGRESS_LINE.match(line)]
    if bad:
        fail(f"{what}: progress lines not in the progress line's format: {bad[:2]}")
    return [PROGRESS_LINE.match(line) for line in found]


def check_progress(lines, what):
    """Progress lines with bots online: at least three; rtt over 0 on most of them (the pings answered within the
    interval) and tps over 0 on at least half (the server sends its game time every second, every few when it lags).
    Returns a short summary."""
    online = [match for match in progress_lines(lines, what) if int(match.group(2)) > 0]
    if len(online) < 3:
        fail(f"{what}: only {len(online)} progress lines with bots online")
    no_tps = [match.group(0) for match in online if float(match.group(4)) <= 0]
    no_rtt = [match.group(0) for match in online if float(match.group(5)) <= 0]
    if len(no_rtt) * 4 > len(online):
        fail(f"{what}: {len(no_rtt)} of {len(online)} progress lines read rtt 0: {no_rtt[:2]}")
    if len(no_tps) * 2 > len(online):
        fail(f"{what}: most progress lines read tps 0 ({len(no_tps)} of {len(online)}): {no_tps[:2]}")
    tps = [float(match.group(4)) for match in online]
    rtt = [float(match.group(5)) for match in online]
    return f"{len(online)} progress lines: tps {min(tps)}-{max(tps)}, rtt p50 {min(rtt)}-{max(rtt)} ms"


def check_totals(report, what, in_play):
    """The report's totals: every bot in play, the server's tps and the rtt over 0, the logins timed."""
    totals = report.get("totals")
    if not isinstance(totals, dict):
        fail(f"{what}: the report has no totals")
    counters = totals["counters"]
    if counters.get("in_play") != in_play:
        fail(f"{what}: totals in_play {counters.get('in_play')}, wanted {in_play}")
    login = totals["loginMillis"]
    if not totals["serverTps"] > 0 or not totals["rttMillis"]["p50"] > 0:
        fail(f"{what}: totals serverTps {totals['serverTps']}, rtt {totals['rttMillis']}")
    if not login["max"] > 0 or login["avg"] > login["max"] or login["p99"] > login["max"]:
        fail(f"{what}: totals loginMillis {login}")
    return f"totals tps {totals['serverTps']}, rtt {totals['rttMillis']}, login {login}"


def check_mix(path, count, log=None):
    report = load(path)
    bots = report["bots"]
    joined = [bot for bot in bots if bot["joined"]]
    problems = report["problems"]
    if len(bots) != count or len(joined) != count:
        fail(f"mix: {len(joined)}/{count} joined")
    if problems:
        detail = {kind: {"count": entry["count"], "examples": entry["examples"][:2]} for kind, entry in problems.items()}
        fail(f"mix: problems {json.dumps(detail)}")
    lines = check_progress(read_lines(log), "mix") if log else "progress lines not checked"
    archetypes = sorted({bot["archetype"] for bot in bots})
    acted = sorted({bot["archetype"] for bot in bots if bot["actions"] > 0})
    ok(f"mix: {len(joined)}/{count} joined, {len(archetypes)} archetypes, {len(acted)} acted; {lines}")


SUMMARY = re.compile(r"^scenario \S+: (PASSED|FAILED) after \d+ s$")


def check_run_lines(out, err, path, address):
    report = load(path)
    out_lines = [line for line in read_lines(out) if line.strip()]
    err_lines = read_lines(err)
    start = f"{report['scenario']}: 2 bots to {address} for 30s, 4 threads"
    if start not in err_lines:
        fail(f"run lines: no start line {start!r} on stderr: {err_lines[:3]}")
    summary = check_progress(err_lines, "run lines")
    if not out_lines or not SUMMARY.match(out_lines[0]) or "PASSED" not in out_lines[0]:
        fail(f"run lines: stdout does not start with the summary: {out_lines[:2]}")
    if out_lines[-1] != f"report: {path}":
        fail(f"run lines: stdout does not end with 'report: {path}': {out_lines[-1:]}")
    strays = [line for line in out_lines if line.startswith("t=") or line == start]
    if strays or any(SUMMARY.match(line) for line in err_lines):
        fail(f"run lines: progress on stdout or the summary on stderr: {strays[:2]}")
    names = sorted(bot["name"] for bot in report["bots"])
    if names != ["bot_0", "bot_1"]:
        fail(f"run lines: names {names}, wanted bot_0, bot_1")
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if len(joined) != 2 or not report["passed"]:
        fail(f"run lines: {len(joined)}/2 joined, passed {report['passed']}")
    totals = check_totals(report, "run lines", 2)
    ok(f"run lines: {start!r}; {summary}; {out_lines[0]!r}; {', '.join(names)}; {totals}")


def check_scenario_server(out, err, path, address):
    report = load(path)
    with open(out) as file:
        try:
            printed = json.load(file)
        except json.JSONDecodeError as error:
            fail(f"scenario server: stdout is not the report as JSON: {error}")
    if printed.get("scenario") != report["scenario"] or printed.get("startedAt") != report["startedAt"]:
        fail(f"scenario server: stdout's report is not the one written: {str(printed)[:200]}")
    lines = read_lines(err)
    told = [line for line in lines if re.match(r"^\S+: 1 bot to " + re.escape(address) + r" for 10s, ", line)]
    if not told:
        fail(f"scenario server: no start line to {address} on stderr: {lines[:3]}")
    if any(line.startswith("t=") for line in lines):
        fail("scenario server: progress lines with --quiet")
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if not report["bots"] or len(joined) != len(report["bots"]):
        fail(f"scenario server: {len(joined)}/{len(report['bots'])} joined")
    ok(f"scenario server: {told[0]}")


def check_sessions(path):
    report = load(path)
    counters = report["counters"]
    problems = report["problems"]
    rejoins = counters.get("rejoins", 0)
    ended = counters.get("sessions-ended", 0)
    if rejoins <= 0 or ended <= 0:
        fail(f"sessions: rejoins {rejoins}, sessions ended {ended}")
    if "join-failed" in problems:
        fail(f"sessions: failed joins {problems['join-failed']['examples']}")
    ok(f"sessions: {ended} sessions ended, {rejoins} rejoins, passed {report['passed']}")


def check_counter(path, name):
    value = load(path)["counters"].get(name, 0)
    if value <= 0:
        fail(f"counter {name}: {value}")
    ok(f"counter {name}: {value}")


def check_strict(path):
    """The survival crowd on a stock server: everyone joined, no problems, Stone Age by the server's own advancement
    packets, a facets section in the report; the story stages, deaths and stuck counts printed."""
    report = load(path)
    bots = report["bots"]
    counters = report["counters"]
    joined = [bot for bot in bots if bot["joined"]]
    if not bots or len(joined) != len(bots):
        fail(f"strict: {len(joined)}/{len(bots)} joined")
    if report["problems"]:
        detail = {kind: entry["examples"][:2] for kind, entry in report["problems"].items()}
        fail(f"strict: problems {json.dumps(detail)}")
    stone = counters.get("survival.advancement.story/mine_stone", 0)
    if stone <= 0:
        fail("strict: no bot reached Stone Age (story/mine_stone)")
    facets = report.get("facets")
    if not facets or "story" not in facets.get("goals", {}):
        fail("strict: no facets section with the story goals")
    furthest = {name.split(".")[-1]: value for name, value in counters.items() if name.startswith("survival.furthest.")}
    deaths = {name.split(".", 2)[-1]: value for name, value in counters.items() if name.startswith("survival.death.")}
    stuck = counters.get("survival.stuck", 0)
    ok(f"strict: Stone Age {stone}/{len(bots)}, furthest stage {furthest}, deaths {deaths}, stuck {stuck}, "
       f"iron tools {counters.get('survival.advancement.story/iron_tools', 0)}")


def check_problem(path, kind):
    problems = load(path)["problems"]
    if kind not in problems:
        fail(f"problem {kind}: not reported; problems {sorted(problems)}")
    ok(f"problem {kind}: {problems[kind]['count']}x, e.g. {problems[kind]['examples'][:1]}")


BUILTIN_CHECKS = ["missing-lang", "raw-minimessage", "unfilled-placeholder", "internal-error", "null-shown"]


def check_builtin_checks(path):
    """tests/e2e/scripts/scenarios/builtin-checks.scenario.mjs: the run failed with exactly the five built-in kinds,
    each seen once by each bot, and every example is the server's line ("[Server] ..."), none a bot's own (echo
    suppression)."""
    report = load(path)
    problems = report["problems"]
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if report["passed"]:
        fail("builtin checks: the run passed")
    if len(joined) != 2:
        fail(f"builtin checks: {len(joined)}/2 joined")
    if sorted(problems) != sorted(BUILTIN_CHECKS):
        fail(f"builtin checks: kinds {sorted(problems)}, wanted exactly {sorted(BUILTIN_CHECKS)}; "
             f"{json.dumps({kind: entry['examples'][:2] for kind, entry in problems.items()})[:800]}")
    said = report["counters"].get("e2e-echo-sayer.say", 0)
    seen = report["counters"].get("chat-lines", 0)
    if said < 5 or seen < 2 * (5 + 5):
        fail(f"builtin checks: the sayer said {said}/5 of its lines and the bots saw {seen}/20 chat lines, so echo "
             f"suppression was not tried")
    for kind in BUILTIN_CHECKS:
        entry = problems[kind]
        texts = [json.dumps(example) for example in entry["examples"]]
        if entry["count"] != len(joined) or not all("[Server]" in text for text in texts):
            fail(f"builtin checks: {kind} {entry['count']}x (wanted once per bot, from the server only): {texts}")
    ok(f"builtin checks: the five kinds, once per bot, from the server's lines only (the sayer's {said} lines tripped "
       f"nothing); e.g. {json.dumps(problems['null-shown']['examples'][:1])}")


def check_brain_profiles(path, archetype, profiles):
    """A GOAP run with -o profiles=[a,b]: the profiles were dealt one to a bot (`<id>.profile.<name>` once each, no
    other), each brain planned, and each acted as its profile: the skirmisher (hostile sensor, attack controller)
    attacked the husks, the forager (neither) never did."""
    report = load(path)
    counters = report["counters"]
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if len(joined) != len(profiles) or report["problems"]:
        fail(f"brain profiles: {len(joined)}/{len(profiles)} joined, problems {sorted(report['problems'])}")
    prefix = archetype + ".profile."
    dealt = {name[len(prefix):]: value for name, value in counters.items()
             if name.startswith(prefix) and "." not in name[len(prefix):]}
    if dealt != {profile: 1 for profile in profiles}:
        fail(f"brain profiles: dealt {dealt}, wanted one bot each of {profiles}")
    planned = {profile: counters.get(f"{prefix}{profile}.plans", 0) for profile in profiles}
    if not all(planned.values()):
        fail(f"brain profiles: plans {planned}")
    steps = {profile: {name.split(".step.")[1]: value for name, value in counters.items()
                       if name.startswith(f"{prefix}{profile}.step.")} for profile in profiles}
    if "skirmisher" in profiles and not steps["skirmisher"].get("attack_hostile"):
        fail(f"brain profiles: the skirmisher never attacked; steps {steps}")
    if "forager" in profiles and steps["forager"].get("attack_hostile"):
        fail(f"brain profiles: the forager (no hostile sensor, no attack controller) attacked; steps {steps}")
    ok(f"brain profiles: dealt {dealt}, plans {planned}, steps {json.dumps(steps)}")


def check_squads(path):
    report = load(path)
    counters = report["counters"]
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if len(joined) != 4 or report["problems"]:
        fail(f"squads: {len(joined)}/4 joined, problems {json.dumps(report['problems'])[:300]}")
    squad = {name: value for name, value in counters.items() if name.startswith("squad.")}
    wanted = {
        "small_shelter blocks placed (BuildBase)": counters.get("squad.placed", 0) >= 4,
        "builders and gatherers (BuildBase roles)": counters.get("squad.role.builder", 0) > 0
        and counters.get("squad.role.gatherer", 0) > 0,
        "a lookout once an enemy was spotted (DefendArea)": counters.get("squad.role.lookout", 0) > 0,
        "combatants (DefendArea)": counters.get("squad.role.combatant", 0) > 0,
        "the lookout scanned (its defend step)": counters.get("squad.scan", 0) > 0,
        "the combatants went for the husks (their defend step)":
            counters.get("squad.chase", 0) + counters.get("squad.swing", 0) > 0,
    }
    missing = [what for what, met in wanted.items() if not met]
    if missing:
        fail(f"squads: no {missing}; counters {json.dumps(squad)}")
    ok(f"squads: {counters['squad.placed']} blocks placed, then DefendArea: {json.dumps(squad)}")


def check_drifter_homes(log, path):
    report = load(path)
    names = sorted(bot["name"] for bot in report["bots"])
    if names != ["St_0", "St_1"]:
        fail(f"drifter homes: names {names}, wanted St_0, St_1 (--name St_)")
    joined = [bot for bot in report["bots"] if bot["joined"]]
    if len(joined) != 2 or report["problems"]:
        fail(f"drifter homes: {len(joined)}/2 joined, problems {sorted(report['problems'])}")
    homes = report["counters"].get("drifter.home", 0)
    if homes < 2:
        fail(f"drifter homes: {homes}/2 bots reached their hashed home; counters {json.dumps(report['counters'])[:400]}")
    # --progress-every 4s over a 30 s run (and the joins): about eight lines, where the default 5 s would give six.
    progress = progress_lines(read_lines(log), "drifter homes")
    if len(progress) < 7:
        fail(f"drifter homes: {len(progress)} progress lines for --progress-every 4s")
    login = report["totals"]["loginMillis"]
    if not login["max"] > 0 or login["avg"] > login["max"] or login["p99"] > login["max"]:
        fail(f"drifter homes: login times {login}")
    ok(f"drifter homes: {', '.join(names)}, {homes} homes, {len(progress)} progress lines, login {login}")


# The exporter's metrics and types (metrics.rs), in order.
PROMETHEUS = [
    ("azaleajs_in_play", "gauge"),
    ("azaleajs_connect_attempts_total", "counter"),
    ("azaleajs_logins_total", "counter"),
    ("azaleajs_spawns_total", "counter"),
    ("azaleajs_disconnects_total", "counter"),
    ("azaleajs_reconnects_total", "counter"),
    ("azaleajs_kicks_total", "counter"),
    ("azaleajs_errors_total", "counter"),
    ("azaleajs_position_packets_total", "counter"),
    ("azaleajs_pathfinder_invocations_total", "counter"),
    ("azaleajs_pathfinder_failures_total", "counter"),
    ("azaleajs_planner_invocations_total", "counter"),
    ("azaleajs_planner_failures_total", "counter"),
    ("azaleajs_place_attempts_total", "counter"),
    ("azaleajs_break_attempts_total", "counter"),
    ("azaleajs_login_latency_p99_ms", "gauge"),
    ("azaleajs_login_latency_avg_ms", "gauge"),
    ("azaleajs_login_latency_max_ms", "gauge"),
    ("azaleajs_pathfinder_latency_p99_ms", "gauge"),
    ("azaleajs_pathfinder_latency_avg_ms", "gauge"),
    ("azaleajs_planner_latency_p99_ms", "gauge"),
    ("azaleajs_planner_latency_avg_ms", "gauge"),
]


def parse_prometheus(text):
    values, types = {}, {}
    for line in text.splitlines():
        if line.startswith("# TYPE "):
            _, _, name, kind = line.split()
            types[name] = kind
        elif line and not line.startswith("#"):
            name, value = line.split()
            values[name] = int(value)
    return values, types


def check_prometheus(binary, address, log):
    """Runs two roam bots with --prometheus-port on a free port, scrapes /metrics while they play, and checks the text
    and the run's line naming the exporter."""
    exporter = free_port()
    report = os.path.splitext(log)[0] + ".json"
    command = [binary, "run", "roam:2", "--server", address, "--name", "Pm_", "--duration", "20s", "--join-rate", "1",
               "-o", "radius=8", "-o", "changeMillis=3000", "--quiet", "--prometheus-port", str(exporter),
               "--report", report]
    scraped = None
    with open(log, "w") as out:
        process = subprocess.Popen(command, stdout=out, stderr=subprocess.STDOUT)
        try:
            deadline = time.time() + 60
            while time.time() < deadline and process.poll() is None:
                time.sleep(1)
                try:
                    with urllib.request.urlopen(f"http://127.0.0.1:{exporter}/metrics", timeout=5) as response:
                        content_type = response.headers.get("Content-Type")
                        text = response.read().decode()
                except OSError:
                    continue
                values, types = parse_prometheus(text)
                scraped = (content_type, text, values, types)
                if values.get("azaleajs_spawns_total", 0) >= 2 and values.get("azaleajs_position_packets_total", 0) > 0 \
                        and values.get("azaleajs_pathfinder_invocations_total", 0) > 0:
                    break
            code = process.wait(timeout=120)
        finally:
            if process.poll() is None:
                process.kill()
                process.wait()
    if scraped is None:
        fail(f"prometheus: nothing served on port {exporter}; {log}")
    content_type, text, values, types = scraped
    if content_type != "text/plain; version=0.0.4; charset=utf-8":
        fail(f"prometheus: Content-Type {content_type!r}")
    names = [name for name, _ in PROMETHEUS]
    if list(types) != names or any(types[name] != kind for name, kind in PROMETHEUS):
        fail(f"prometheus: names and types {types}, wanted {PROMETHEUS}")
    for name in ["azaleajs_in_play", "azaleajs_connect_attempts_total", "azaleajs_logins_total",
                 "azaleajs_spawns_total", "azaleajs_position_packets_total",
                 "azaleajs_pathfinder_invocations_total", "azaleajs_login_latency_max_ms"]:
        if values.get(name, 0) <= 0:
            fail(f"prometheus: {name} is {values.get(name)}; {text}")
    if code != 0:
        fail(f"prometheus: the run exited {code}; {log}")
    listening = f"metrics: http://0.0.0.0:{exporter}/metrics"
    if listening not in read_lines(log):
        fail(f"prometheus: no line {listening!r}")
    ok(f"prometheus: {len(types)} metrics on :{exporter} (spawns {values['azaleajs_spawns_total']}, position packets "
       f"{values['azaleajs_position_packets_total']}, searches {values['azaleajs_pathfinder_invocations_total']})")


def check_mcp_port(binary, address, log):
    """Runs two idle bots with --mcp-port on a free port and, through `azaleajs mcp-bridge`, calls the MCP tools on
    the live run (run 1): bots_status, metrics_snapshot, bots_runs, and an unknown tool (JSON-RPC error -32602). The
    run then plays out and passes."""
    port = free_port()
    report = os.path.splitext(log)[0] + ".json"
    command = [binary, "run", "idle:2", "--server", address, "--name", "Mp_", "--duration", "30s", "--join-rate", "2",
               "--quiet", "--mcp-port", str(port), "--report", report]
    with open(log, "w") as out:
        process = subprocess.Popen(command, stdout=out, stderr=subprocess.STDOUT)
    bridge = None
    try:
        listening = f"mcp: listening on port {port}"
        deadline = time.time() + 30
        while listening not in read_lines(log):
            if time.time() > deadline or process.poll() is not None:
                fail(f"mcp port: no line {listening!r}; {log}")
            time.sleep(0.5)
        bridge = subprocess.Popen([binary, "mcp-bridge", "--port", str(port)], stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, text=True, bufsize=1)
        next_id = [0]

        def send(method, params=None):
            next_id[0] += 1
            message = {"jsonrpc": "2.0", "id": next_id[0], "method": method}
            if params is not None:
                message["params"] = params
            bridge.stdin.write(json.dumps(message) + "\n")
            bridge.stdin.flush()
            while True:
                line = bridge.stdout.readline()
                if not line:
                    fail("mcp port: the bridge closed its output")
                answer = json.loads(line)
                if answer.get("id") == next_id[0]:
                    return answer

        def call(name, arguments=None):
            result = send("tools/call", {"name": name, "arguments": arguments or {}})["result"]
            text = next((part["text"] for part in result["content"] if part["type"] == "text"), "null")
            try:
                value = json.loads(text)
            except json.JSONDecodeError:
                value = text
            if result.get("isError"):
                fail(f"mcp port: {name} answered an error: {value}")
            return value

        init = send("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                   "clientInfo": {"name": "e2e-check", "version": "1"}})
        if init["result"]["serverInfo"]["name"] != "azaleajs":
            fail(f"mcp port: initialize {init}")
        status = {}
        for _ in range(60):
            status = call("bots_status", {"run": 1})
            if status.get("online") == 2:
                break
            time.sleep(0.5)
        online = [bot["name"] for bot in status.get("botStatus", []) if bot.get("online")]
        if status.get("state") != "running" or sorted(online) != ["Mp_0", "Mp_1"]:
            fail(f"mcp port: bots_status {json.dumps(status)[:300]}")
        metrics = call("metrics_snapshot", {"run": 1})
        if metrics.get("in_play") != 2 or not metrics["login_ms"]["max"] > 0:
            fail(f"mcp port: metrics_snapshot {metrics}")
        runs = call("bots_runs")
        if not any(run.get("run") == 1 for run in runs):
            fail(f"mcp port: bots_runs {runs}")
        unknown = send("tools/call", {"name": "no_such_tool", "arguments": {}})
        if unknown.get("error", {}).get("code") != -32602:
            fail(f"mcp port: an unknown tool answered {unknown}")
        bridge.stdin.close()
        bridge.wait(timeout=30)
        code = process.wait(timeout=120)
        if code != 0:
            fail(f"mcp port: the run exited {code}; {log}")
    finally:
        for child in (bridge, process):
            if child is not None and child.poll() is None:
                child.kill()
                child.wait()
    ok(f"mcp port: run 1 on :{port}, {', '.join(sorted(online))} online, in_play {metrics['in_play']}")


def png_pixels(path):
    with open(path, "rb") as file:
        data = file.read()
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        fail("png: not a PNG")
    offset = 8
    idat = b""
    width = height = depth = colour = 0
    while offset < len(data):
        length, kind = struct.unpack(">I4s", data[offset:offset + 8])
        chunk = data[offset + 8:offset + 8 + length]
        if kind == b"IHDR":
            width, height, depth, colour = struct.unpack(">IIBB", chunk[:10])
        elif kind == b"IDAT":
            idat += chunk
        offset += 12 + length
    raw = zlib.decompress(idat)
    channels = {2: 3, 6: 4}.get(colour)
    if depth != 8 or channels is None:
        fail(f"png: unsupported format depth {depth} colour {colour}")
    stride = width * channels
    colours = set()
    previous = bytearray(stride)
    position = 0
    for _ in range(height):
        kind = raw[position]
        line = bytearray(raw[position + 1:position + 1 + stride])
        position += 1 + stride
        for index in range(stride):
            left = line[index - channels] if index >= channels else 0
            up = previous[index]
            corner = previous[index - channels] if index >= channels else 0
            if kind == 1:
                line[index] = (line[index] + left) & 0xFF
            elif kind == 2:
                line[index] = (line[index] + up) & 0xFF
            elif kind == 3:
                line[index] = (line[index] + (left + up) // 2) & 0xFF
            elif kind == 4:
                estimate = left + up - corner
                pa, pb, pc = abs(estimate - left), abs(estimate - up), abs(estimate - corner)
                predictor = left if pa <= pb and pa <= pc else (up if pb <= pc else corner)
                line[index] = (line[index] + predictor) & 0xFF
        for pixel in range(0, stride, channels * 7):
            colours.add(bytes(line[pixel:pixel + 3]))
        previous = line
    return width, height, colours


def check_png(path):
    width, height, colours = png_pixels(path)
    if len(colours) < 16:
        fail(f"png: {width}x{height} with only {len(colours)} colours")
    ok(f"png: {width}x{height}, {len(colours)} distinct colours sampled")


def check_png(path):
    width, height, colours = png_pixels(path)
    if len(colours) < 16:
        fail(f"png: {width}x{height} with only {len(colours)} colours")
    ok(f"png: {width}x{height}, {len(colours)} distinct colours sampled")


def main():
    mode, args = sys.argv[1], sys.argv[2:]
    if mode == "archetype":
        check_archetype(args[0], args[1])
    elif mode == "goap-scripts":
        check_goap_scripts(args[0])
    elif mode == "mix":
        check_mix(args[0], int(args[1]), args[2] if len(args) > 2 else None)
    elif mode == "run-lines":
        check_run_lines(args[0], args[1], args[2], args[3])
    elif mode == "scenario-server":
        check_scenario_server(args[0], args[1], args[2], args[3])
    elif mode == "sessions":
        check_sessions(args[0])
    elif mode == "counter":
        check_counter(args[0], args[1])
    elif mode == "strict":
        check_strict(args[0])
    elif mode == "problem":
        check_problem(args[0], args[1])
    elif mode == "builtin-checks":
        check_builtin_checks(args[0])
    elif mode == "brain-profiles":
        check_brain_profiles(args[0], args[1], args[2].split(","))
    elif mode == "squads":
        check_squads(args[0])
    elif mode == "drifter-homes":
        check_drifter_homes(args[0], args[1])
    elif mode == "prometheus":
        check_prometheus(args[0], args[1], args[2])
    elif mode == "mcp-port":
        check_mcp_port(args[0], args[1], args[2])
    elif mode == "png":
        check_png(args[0])
    else:
        fail("unknown mode " + mode)


main()
