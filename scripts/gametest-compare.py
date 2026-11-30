#!/usr/bin/env python3
"""Compares the traces of two runs of the case library, by default Paper's against vanilla's (scripts/gametest.sh).

    scripts/gametest-compare.py <work dir> [--base <dir>] [--against <dir>] [--report <file>] [--limit N]
    scripts/gametest-compare.py <work dir> --failures [glob] [--side <dir>]

<work dir>/manifest.txt is the selection. --base (vanilla) and --against (paper) name the directories under the work
dir that hold each side's `<id>.trace` and `<id>.packets` files: `--against vanilla-first` compares two vanilla runs
(`scripts/gametest.sh stable`), `--against paper-results` someone else's run of the jar.

One line per case, then the first difference of every failing case. With --report <file>, that goes to the file, and
the terminal gets only a tally per top-level directory and the totals: a run with hundreds of differences is a few dozen
lines, not thousands. A case is the same only if its trace is byte for byte the same, after canonicalize(), and so is its
`.packets` file when it has mock players: every frame a mock received, `<mock> <id> <length> <crc32>`
(MockPlayers.packets), compared as a multiset, the CRC masked for the packets in VOLATILE_PACKETS and in the case's own
`volatile-packets` line, CRC and length for LIGHT_TIMED_PACKETS; IGNORED_PACKETS and the ids after that line's
`uncounted` word are left out. Exit 1 if any case differs or is missing a trace.

--failures lists, per trace of one side (--side, vanilla by default), the failed asserts and malformed lines (`!`
records) and cases with no trace: a case that fails on vanilla is wrong about vanilla, and this is the list to fix.
"""
import difflib
import re
import sys
from pathlib import Path

# Lists vanilla writes in an order that is not a behaviour, sorted before comparing:
# - `attributes`: AttributeMap's identity hash sets (D18 Q3).
# - `recipes`, `toBeDisplayed`: ServerRecipeBook's hash sets of recipe keys.
# - `Gossips`: a villager's gossip types in an enum-keyed open hash map, identity hash order.
# - `active_effects`: LivingEntity's effects, a HashMap keyed by effect holders (identity hash).
# - `enchantments`, `stored_enchantments`: ItemEnchantments, an open hash map keyed by holders.
# - `memories`: a Brain's memories, a HashMap keyed by memory types (identity hash).
UNORDERED = ("memories: {", "attributes: [", "recipes: [", "toBeDisplayed: [", "Gossips: [", "active_effects: [", "enchantments: {",
             '"minecraft:enchantments": {', "stored_enchantments: {", '"minecraft:stored_enchantments": {')
# The same, printed bare by `data get ... <path>`: the path's last key says which.
# `/help`'s usage of /gamerule lists the rules in registration order of a hash set.
GAMERULE_USAGE = re.compile(r"/gamerule \(([^)]*)\)")
# Player names listed from identity-hashed sets: a boss bar's players (ServerBossEvent.players) and the waypoint
# transmitters (ServerWaypointManager.waypoints).
PLAYER_LISTS = re.compile(r"(player\(s\) currently online: |waypoint\(s\) in [a-z0-9_.:/-]+: )(.*)$")
UNORDERED_KEYS = {"memories", "attributes", "recipes", "toBeDisplayed", "Gossips", "active_effects", "enchantments", "stored_enchantments",
                  "minecraft:enchantments", "minecraft:stored_enchantments"}


def closing_bracket(text, start):
    """The index of the ']' closing the '[' at start, skipping quoted strings."""
    depth, quote, i = 0, None, start
    while i < len(text):
        c = text[i]
        if quote:
            if c == "\\":
                i += 1
            elif c == quote:
                quote = None
        elif c in "\"'":
            quote = c
        elif c in "[{":
            depth += 1
        elif c in "]}":
            depth -= 1
            if depth == 0:
                return i
        i += 1
    return -1


def split_top_level(text):
    """The comma separated items of a list body."""
    items, depth, quote, begin, i = [], 0, None, 0, 0
    while i < len(text):
        c = text[i]
        if quote:
            if c == "\\":
                i += 1
            elif c == quote:
                quote = None
        elif c in "\"'":
            quote = c
        elif c in "[{":
            depth += 1
        elif c in "]}":
            depth -= 1
        elif c == "," and depth == 0:
            items.append(text[begin:i].strip())
            begin = i + 1
        i += 1
    items.append(text[begin:].strip())
    return items


def canonicalize(line):
    """Sorts the UNORDERED lists and masks the wall clock in command block output: orders and times vanilla itself does
    not keep from one run to the next (`scripts/gametest.sh stable` finds them). Add a rewrite only for that."""
    for marker in UNORDERED:
        at = 0
        while (at := line.find(marker, at)) >= 0:
            start = at + len(marker) - 1
            end = closing_bracket(line, start)
            if end < 0:
                break
            body = ", ".join(sorted(split_top_level(line[start + 1:end])))
            line = line[:start + 1] + body + line[end:]
            at = start + 1
    line = GAMERULE_USAGE.sub(lambda m: "/gamerule (" + "|".join(sorted(m.group(1).split("|"))) + ")", line)
    line = PLAYER_LISTS.sub(lambda m: m.group(1) + ", ".join(sorted(m.group(2).split(", "))), line)
    return re.sub(r"\[\d\d:\d\d:\d\d\] ", "[hh:mm:ss] ", line)


# Keys Paper writes into an entity's data that vanilla has no counterpart for (spawn reason, origin, update level...,
# and Bukkit's world UID, random per world).
PAPER_KEYS = re.compile(r'"?((Paper|Bukkit|Spigot)\.|WorldUUID(Least|Most):)')


def paper_canonical(text):
    """A trace line as compared when one side is Paper: every compound's keys sorted and Paper's own keys left out, on both
    sides. Paper's CompoundTag is a fastutil open hash map, so `data get` lists keys in another order than vanilla's
    HashMap, which is no behaviour; two vanilla runs still compare the order."""
    out, at = [], 0
    while (start := text.find("{", at)) >= 0:
        end = closing_bracket(text, start)
        if end < 0:
            break
        entries = [paper_canonical(entry) for entry in split_top_level(text[start + 1:end]) if entry and not PAPER_KEYS.match(entry)]
        out.append(text[at:start] + "{" + ", ".join(sorted(entries)) + "}")
        at = end + 1
    out.append(text[at:])
    return "".join(out)


def sort_bare(line):
    """A `data get` answer that is an unordered list or map: its items sorted."""
    marker = " data: "
    at = line.find(marker)
    if at < 0:
        return line
    start = at + len(marker)
    if start >= len(line) or line[start] not in "[{":
        return line
    end = closing_bracket(line, start)
    if end < 0:
        return line
    body = ", ".join(sorted(split_top_level(line[start + 1:end])))
    return line[:start + 1] + body + line[end:]


def read(path, paper=False):
    if not path.exists():
        return None
    out, path_key = [], None
    for line in path.read_text(errors="replace").splitlines():
        head = line.split(" ", 2)
        if len(head) > 2 and head[1] == "$":
            words = head[2].split()
            last = words[-1].split(".")[-1].split("[")[0].strip('"') if len(words) >= 4 and words[0] == "data" and words[1] == "get" else None
            path_key = last if last in UNORDERED_KEYS else None
        elif path_key and len(head) > 2 and head[1] == ">":
            line = sort_bare(line)
        line = canonicalize(line)
        out.append(paper_canonical(line) if paper else line)
    return out


def fields(line):
    return line[1:].replace("{", ", ").replace("}", ", ").split(", ")


def key(line):
    """What identifies a trace record: its tick, its kind and, for an entity, the UUID."""
    return line[1:].split(" ")[:3]


def summarize(changed, first="vanilla", other="paper"):
    """Pairs each removed line with the added line of the same record and keeps the fields that differ: NBT lines run
    to 2 KB. A line with no partner is shown as it is."""
    added = [line for line in changed if line[0] == "+"]
    out = []
    for line in changed:
        if line[0] == "-":
            partner = next((other for other in added if key(other) == key(line)), None)
            if partner is None:
                out.append(line[:200])
                continue
            added.remove(partner)
            base, against = fields(line), fields(partner)
            only_base = [field for field in base if field not in against]
            only_against = [field for field in against if field not in base]
            out.append(f"{' '.join(key(line))[:40]}: {first} {only_base[:6]} {other} {only_against[:6]}")
    return out + [line[:200] for line in added]


# Clientbound game protocol ids (hex, as in the .packets files) whose bytes vanilla itself does not repeat from one run
# to the next (`stable` finds them). VOLATILE: the CRC is not compared, the length is.
VOLATILE_PACKETS = {
    "88",  # update_recipes: property sets in hash order
    "77",  # sound: the seed
    "85",  # update_advancements: when each criterion was obtained, on the wall clock
    "86",  # update_attributes: modifiers in identity hash order (the trace sorts `attributes` for the same reason)
    "76",  # sound_entity: the seed
    "42",  # player_chat: an unsigned message is stamped with the wall clock (SignedMessageBody.unsigned, Instant.now())
    # Item stacks: an item's enchantments are a hash map (the trace sorts `enchantments` for the same reason).
    "12",  # container_set_content
    "14",  # container_set_slot
    "62",  # set_cursor_item
    "65",  # set_entity_data (an item entity's stack)
    "68",  # set_equipment
    "6e",  # set_player_inventory
    "10",  # commands: the tree's argument nodes in hash order
    "09",  # boss_event: a boss bar's UUID (Mth.createInsecureUUID, a JDK random)
    # Found with `isolated`: what earlier cases left. Not yet pinned per case.
    "32",  # login: one of two byte variants, depending on the cases before
    "2c",  # initialize_border
}
# Neither CRC nor length compared, only how many: the light, as far as the light engine got when the chunk was sent, is
# a 2 KB array per lit section. Vanilla schedules light work in the Server thread's idle poll, after the tick's chunk
# sends; a server with another light engine (Paper's Starlight) runs it at other points, so a chunk sent in the tick a
# light source or a roof appears carries the new light on one and not the other. The blocks are in the traces.
LIGHT_TIMED_PACKETS = {
    "2e",  # level_chunk_with_light
}
# Left out: sent or not as the light thread's timing has it, or on the server's own clock.
IGNORED_PACKETS = {
    "31",  # light_update
    # Sent on the server's tick count, which runs on across cases (and while a case waits for its chunks, on the wall
    # clock): how many a case gets is not its own.
    "73",  # set_time, every 20 ticks
    "47",  # player_info_update: the latency, every 600 ticks, in wall clock milliseconds
}


def read_packets(path, volatile=frozenset(), uncounted=frozenset()):
    """`volatile`: the case's own `volatile-packets` ids, masked like VOLATILE_PACKETS; `uncounted`: the ids after its
    `uncounted` word, left out like IGNORED_PACKETS."""
    if not path.exists():
        return None
    out = []
    for line in path.read_text(errors="replace").splitlines():
        parts = line.split(" ")
        if len(parts) == 4 and (parts[1] in IGNORED_PACKETS or parts[1] in uncounted):
            continue
        if len(parts) == 4 and (parts[1] in VOLATILE_PACKETS or parts[1] in volatile):
            parts[3] = "-"
        if len(parts) == 4 and parts[1] in LIGHT_TIMED_PACKETS:
            parts[2] = parts[3] = "-"
        out.append(" ".join(parts))
    # The order is not compared: chunks go out as they are ready, on the wall clock, so what lands between them moves.
    # What each mock received, and how often, is.
    return sorted(out)


def parse_volatile_packets(words):
    """A `volatile-packets` line's ids, `(masked, uncounted)`, hex as in the `.packets` files: those before the word
    `uncounted` have their CRC masked, those after it are left out, how many included."""
    masked, uncounted, after = set(), set(), False
    for word in words:
        if word == "uncounted":
            after = True
        else:
            (uncounted if after else masked).add(f"{int(word, 16):02x}")
    return frozenset(masked), frozenset(uncounted)


def case_volatile_packets(work):
    """{case id: (masked, uncounted)} for the selected cases with a `volatile-packets <id>... [uncounted <id>...]` line:
    packets whose bytes, or whose number, vanilla does not repeat in that case alone (gametest/README.md, "Packets")."""
    out = {}
    for line in (work / "manifest.txt").read_text().splitlines():
        case_id, path = line.split("\t")[:2]
        for row in Path(path).read_text(errors="replace").splitlines():
            parts = row.split()
            if parts and parts[0] == "volatile-packets":
                out[case_id] = parse_volatile_packets(parts[1:])
    return out


def marks(lines):
    """A trace's `!` records: failed asserts and malformed lines."""
    return [line for line in lines if line.split(" ", 1)[-1].startswith("!")]


def failures(work, glob, side="vanilla"):
    import fnmatch
    ids = [line.split("\t")[0] for line in (work / "manifest.txt").read_text().splitlines()]
    bad = 0
    for case_id in ids:
        if not any(fnmatch.fnmatch(case_id, pattern) for pattern in glob.split()):
            continue
        path = work / side / f"{case_id}.trace"
        if not path.exists():
            print(f"{case_id}: no trace (the case threw or timed out; see {side}.log)")
            bad += 1
            continue
        found = marks(path.read_text(errors="replace").splitlines())
        if found:
            bad += 1
            print(f"{case_id}:")
            for mark in found:
                print(f"    {mark[:300]}")
    print(f"gametest: {bad} cases fail on {side}")
    return 1 if bad else 0


def main():
    work = Path(sys.argv[1])
    if "--failures" in sys.argv:
        at = sys.argv.index("--failures")
        glob = sys.argv[at + 1] if len(sys.argv) > at + 1 and not sys.argv[at + 1].startswith("--") else "*"
        side = sys.argv[sys.argv.index("--side") + 1] if "--side" in sys.argv else "vanilla"
        return failures(work, glob, side)
    limit = int(sys.argv[sys.argv.index("--limit") + 1]) if "--limit" in sys.argv else 6
    first = sys.argv[sys.argv.index("--base") + 1] if "--base" in sys.argv else "vanilla"
    other = sys.argv[sys.argv.index("--against") + 1] if "--against" in sys.argv else "paper"
    ids = [line.split("\t")[0] for line in (work / "manifest.txt").read_text().splitlines()]
    paper = any(side.startswith("paper") for side in (first, other))
    volatile = case_volatile_packets(work)
    same, different = [], []
    for case_id in ids:
        base = read(work / first / f"{case_id}.trace", paper)
        against = read(work / other / f"{case_id}.trace", paper)
        if base is None or against is None:
            missing = first if base is None else other
            different.append((case_id, [f"no {missing} trace"]))
        elif base != against:
            diff = difflib.unified_diff(base, against, first, other, lineterm="", n=0)
            different.append((case_id, list(diff)))
        else:
            masked, uncounted = volatile.get(case_id, (frozenset(), frozenset()))
            base_packets = read_packets(work / first / f"{case_id}.packets", masked, uncounted)
            other_packets = read_packets(work / other / f"{case_id}.packets", masked, uncounted)
            if base_packets == other_packets:
                same.append(case_id)
            elif base_packets is None or other_packets is None:
                different.append((case_id, [f"no {first if base_packets is None else other} .packets file"], "packets"))
            else:
                diff = difflib.unified_diff(base_packets, other_packets, first, other, lineterm="", n=0)
                different.append((case_id, list(diff), "packets"))

    # A side with no trace at all for many cases is one problem (a server that did not start), not many.
    missing = {}
    for case_id, lines, *kind in different:
        if not kind and len(lines) == 1 and lines[0].startswith("no ") and lines[0].endswith(" trace"):
            missing.setdefault(lines[0], []).append(case_id)
    grouped = {case_id for ids in missing.values() if len(ids) > limit for case_id in ids}
    report_path = Path(sys.argv[sys.argv.index("--report") + 1]) if "--report" in sys.argv else None
    out = report_path.open("w") if report_path else sys.stdout
    tally = {}
    for case_id, lines, *kind in different:
        what = kind[0] if kind else "missing" if lines[0].startswith("no ") else "trace"
        group = tally.setdefault(case_id.split("/")[0], {})
        group[what] = group.get(what, 0) + 1
        if case_id in grouped:
            continue
        changed = [line for line in lines if line[:1] in "+-" and line[:3] not in ("+++", "---")]
        print(f"DIFF {case_id}{' ' + kind[0] if kind else ''} ({len(changed or lines)} lines)", file=out)
        for line in (summarize(changed, first, other) if changed else lines)[:limit]:
            print(f"    {line}", file=out)
        if len(changed) > limit:
            print(f"    ... --limit {len(changed)} for the rest; both traces are in {work}", file=out)
    for what, ids in missing.items():
        if len(ids) > limit:
            print(f"MISSING {what}: {len(ids)} cases, {', '.join(ids[:limit])} ...", file=out)
    total = f"gametest: {other} against {first}: {len(same)} same, {len(different)} different, of {len(ids)} cases"
    if report_path:
        print(total, file=out)
        out.close()
        for group, counts in sorted(tally.items(), key=lambda item: -sum(item[1].values())):
            print(f"  {group:<14} {sum(counts.values()):4} different: {', '.join(f'{n} {what}' for what, n in sorted(counts.items()))}")
        print(f"gametest: every difference is in {report_path}")
    print(total)
    return 1 if different else 0


if __name__ == "__main__":
    sys.exit(main())
