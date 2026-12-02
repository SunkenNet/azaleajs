#!/usr/bin/env python3
"""One self-contained HTML page comparing capacity runs (scripts/capacity.sh): players online against the server's TPS,
against ping p99 and against ping p50, a line per server kind, from each run's curve CSV.

usage: capacity-chart.py <out.html> <kind>=<curve.csv> [<kind>=<curve.csv> ...]

Each sample is a point (hover for its numbers); the line goes through each ramp step's mean, in step order. Samples
where the client itself fell behind (client_behind) are drawn hollow: there a slow server may be a slow client. No
dependencies but Python 3; nothing loaded from elsewhere (an SVG per chart, a table per kind and one of every sample).
"""

import csv
import html
import sys

# The validated default categorical palette (dataviz skill), light and dark, in fixed order.
LIGHT = ["#257de0", "#f47230", "#00b894", "#f2a600", "#ee7fac", "#008a17", "#6a4ce2", "#ec4647"]
DARK = ["#338ced", "#e76624", "#00a888", "#d28e05", "#e24d8b", "#0aac23", "#9887ef", "#eb6263"]
WIDTH, HEIGHT = 720, 300
LEFT, RIGHT, TOP, BOTTOM = 56, 88, 16, 40
# Direct labels at the line ends only for this many kinds or fewer (the legend is always there).
DIRECT_LABELS_MAX = 4


def number(text):
    try:
        return float(text)
    except (TypeError, ValueError):
        return None


def load(path):
    with open(path, newline="") as handle:
        return list(csv.DictReader(handle))


def nice_top(value):
    """A round axis top at or above value."""
    if value <= 0:
        return 1.0
    step = 10 ** (len(str(int(value))) - 1)
    for multiple in (1, 2, 2.5, 4, 5, 10):
        if multiple * step >= value:
            return multiple * step
    return 10 * step


def ticks(top, count=5):
    return [top * index / count for index in range(count + 1)]


def label(value):
    return f"{value:g}" if value < 10 else f"{value:.0f}"


def samples_of(rows, column):
    """(online, value, behind, t, step, settled) of every sample that measured `column`; settled: every bot of its
    step had started joining."""
    points = []
    for row in rows:
        online, value = number(row.get("online")), number(row.get(column))
        if online is not None and value is not None:
            behind = row.get("client_behind") == "1"
            settled = (number(row.get("started")) or 0) >= (number(row.get("target")) or 0)
            step = int(number(row.get("step")) or 1)
            points.append((online, value, behind, number(row.get("t")) or 0, step, settled))
    return points


def step_means(points):
    """Each step's mean online and value, in step order, over its settled samples (all of them when none is)."""
    steps = {}
    for online, value, _, _, step, settled in points:
        steps.setdefault(step, []).append((online, value, settled))
    means = []
    for _, samples in sorted(steps.items()):
        pairs = [(o, v) for o, v, settled in samples if settled] or [(o, v) for o, v, _ in samples]
        means.append((sum(o for o, _ in pairs) / len(pairs), sum(v for _, v in pairs) / len(pairs)))
    return means


def chart(title, unit, series, y_top=None):
    """An SVG: x = players online, y = the measure; series = [(kind, slot, points)]."""
    points = [point for _, _, line in series for point in line]
    x_top = nice_top(max((point[0] for point in points), default=1))
    y_top = y_top or nice_top(max((point[1] for point in points), default=1) * 1.05)
    plot_w, plot_h = WIDTH - LEFT - RIGHT, HEIGHT - TOP - BOTTOM

    def x(value):
        return LEFT + plot_w * value / x_top

    def y(value):
        return TOP + plot_h * (1 - min(value, y_top) / y_top)

    out = [f'<svg viewBox="0 0 {WIDTH} {HEIGHT}" role="img" aria-label="{html.escape(title)}">']
    for value in ticks(y_top):
        out.append(f'<line class="grid" x1="{LEFT}" x2="{WIDTH - RIGHT}" y1="{y(value):.1f}" y2="{y(value):.1f}"/>')
        out.append(f'<text class="tick" x="{LEFT - 8}" y="{y(value) + 4:.1f}" text-anchor="end">{label(value)}</text>')
    for value in ticks(x_top):
        out.append(
            f'<text class="tick" x="{x(value):.1f}" y="{HEIGHT - BOTTOM + 18}" text-anchor="middle">{label(value)}</text>'
        )
    out.append(f'<line class="axis" x1="{LEFT}" x2="{WIDTH - RIGHT}" y1="{TOP + plot_h}" y2="{TOP + plot_h}"/>')
    out.append(f'<text class="tick" x="{LEFT + plot_w / 2}" y="{HEIGHT - 4}" text-anchor="middle">players online</text>')
    middle = TOP + plot_h / 2
    out.append(
        f'<text class="tick" x="12" y="{middle}" text-anchor="middle" transform="rotate(-90 12 {middle})">{html.escape(unit)}</text>'
    )
    labels = []
    for kind, slot, line in series:
        if not line:
            continue
        means = step_means(line)
        path = " ".join(f"{'M' if index == 0 else 'L'}{x(o):.1f},{y(v):.1f}" for index, (o, v) in enumerate(means))
        out.append(f'<path class="line l{slot}" d="{path}"/>')
        for online, value, behind, t, step, _ in line:
            fill = "hollow" if behind else f"f{slot}"
            note = ", client behind" if behind else ""
            out.append(
                f'<circle class="dot {fill} r{slot}" cx="{x(online):.1f}" cy="{y(value):.1f}" r="4">'
                f"<title>{html.escape(kind)}: {value:g} {html.escape(unit)} with {online:.0f} online "
                f"(step {step}, {t:g} s{note})</title></circle>"
            )
        labels.append([y(means[-1][1]), kind])
    if len(labels) <= DIRECT_LABELS_MAX:
        # In the right margin at the height of each line's end, nudged apart and kept inside the chart.
        labels.sort()
        for index in range(1, len(labels)):
            labels[index][0] = max(labels[index][0], labels[index - 1][0] + 14)
        overflow = max(0.0, (labels[-1][0] if labels else 0) - (TOP + plot_h))
        for position, kind in labels:
            out.append(
                f'<text class="direct" x="{WIDTH - RIGHT + 12}" y="{position - overflow + 4:.1f}">{html.escape(kind)}</text>'
            )
    out.append("</svg>")
    return "\n".join(out)


def main(argv):
    if len(argv) < 3 or any("=" not in item for item in argv[2:]):
        sys.exit("usage: capacity-chart.py <out.html> <kind>=<curve.csv> [<kind>=<curve.csv> ...]")
    runs = []
    for item in argv[2:]:
        kind, path = item.split("=", 1)
        runs.append((kind, load(path)))
    slots = [(kind, slot % len(LIGHT), rows) for slot, (kind, rows) in enumerate(runs)]
    tps = [(kind, slot, samples_of(rows, "tps")) for kind, slot, rows in slots]
    rtt99 = [(kind, slot, samples_of(rows, "rtt_p99_ms")) for kind, slot, rows in slots]
    rtt50 = [(kind, slot, samples_of(rows, "rtt_p50_ms")) for kind, slot, rows in slots]
    legend = "".join(
        f'<span class="key"><span class="swatch b{slot}"></span>{html.escape(kind)}</span>' for kind, slot, _ in slots
    ) + '<span class="key"><span class="hollow-key"></span>client behind</span>'
    summary_rows = []
    for kind, rows in runs:
        online = [number(row["online"]) or 0 for row in rows]
        tps_values = [value for value in (number(row.get("tps")) for row in rows) if value is not None]
        rtt = [value for value in (number(row.get("rtt_p99_ms")) for row in rows) if value is not None]
        kicks = {
            reason: sum(int(number(row.get(f"kicks_{reason}")) or 0) for row in rows)
            for reason in ("timeout", "refused", "other")
        }
        behind = sum(1 for row in rows if row.get("client_behind") == "1")
        summary_rows.append(
            f"<tr><td>{html.escape(kind)}</td><td>{max(online, default=0):.0f}</td>"
            f"<td>{min(tps_values, default=0):.2f}</td><td>{max(rtt, default=0):.1f}</td>"
            f"<td>{kicks['timeout']} / {kicks['refused']} / {kicks['other']}</td><td>{behind} of {len(rows)}</td></tr>"
        )
    columns = list(runs[0][1][0].keys()) if runs and runs[0][1] else []
    samples = []
    for kind, rows in runs:
        for row in rows:
            cells = "".join(f"<td>{html.escape(row.get(column) or '')}</td>" for column in columns)
            samples.append(f"<tr><td>{html.escape(kind)}</td>{cells}</tr>")
    palette = "\n".join(
        f"  .l{index} {{ stroke: var(--series-{index}); }} .f{index} {{ fill: var(--series-{index}); }}"
        f" .r{index}.hollow {{ stroke: var(--series-{index}); }} .b{index} {{ background: var(--series-{index}); }}"
        for index in range(len(LIGHT))
    )
    light = " ".join(f"--series-{index}: {color};" for index, color in enumerate(LIGHT))
    dark = " ".join(f"--series-{index}: {color};" for index, color in enumerate(DARK))
    sections = [
        ("Server TPS against players online", "TPS", tps, nice_top(20.0)),
        ("Ping (rtt) p99 against players online", "ms", rtt99, None),
        ("Ping (rtt) p50 against players online", "ms", rtt50, None),
    ]
    charts = "".join(
        f'<section>\n<h2>{html.escape(title)}</h2>\n<div class="legend">{legend}</div>\n'
        f"{chart(title, unit, series, y_top)}\n</section>\n"
        for title, unit, series, y_top in sections
    )
    page = f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Capacity curves</title>
<style>
  :root {{ --surface: #ffffff; --page: #f9f9f9; --ink: #191919; --ink-2: #666666; --grid: #e7e7e7; --axis: #c2c2c2; {light} }}
  @media (prefers-color-scheme: dark) {{
    :root {{ --surface: #191919; --page: #0b0b0b; --ink: #efefef; --ink-2: #9c9c9c; --grid: #303030; --axis: #474747; {dark} }}
  }}
  body {{ background: var(--page); color: var(--ink); font: 14px/1.4 system-ui, sans-serif; margin: 0; padding: 16px; }}
  main {{ max-width: 760px; margin: 0 auto; }}
  section {{ background: var(--surface); border-radius: 8px; padding: 12px 16px; margin: 0 0 16px; }}
  h1 {{ font-size: 20px; margin: 0 0 4px; }} h2 {{ font-size: 15px; margin: 0 0 8px; }}
  p {{ color: var(--ink-2); margin: 0 0 12px; }}
  svg {{ width: 100%; height: auto; display: block; }}
  .grid {{ stroke: var(--grid); stroke-width: 1; }} .axis {{ stroke: var(--axis); stroke-width: 1; }}
  .tick {{ fill: var(--ink-2); font-size: 11px; }} .direct {{ fill: var(--ink); font-size: 11px; }}
  .line {{ fill: none; stroke-width: 2; }}
  .dot {{ stroke: var(--surface); stroke-width: 2; }} .dot.hollow {{ fill: var(--surface); stroke-width: 2; }}
  .dot:hover {{ r: 6; }}
{palette}
  .legend {{ display: flex; flex-wrap: wrap; gap: 12px; margin: 0 0 8px; color: var(--ink-2); }}
  .key {{ display: inline-flex; align-items: center; gap: 6px; }}
  .swatch {{ width: 12px; height: 12px; border-radius: 3px; display: inline-block; }}
  .hollow-key {{ width: 8px; height: 8px; border-radius: 50%; border: 2px solid var(--ink-2); display: inline-block; }}
  table {{ border-collapse: collapse; font-size: 12px; font-variant-numeric: tabular-nums; }}
  td, th {{ padding: 2px 8px; text-align: right; border-bottom: 1px solid var(--grid); white-space: nowrap; }}
  td:first-child, th:first-child {{ text-align: left; }}
  .scroll {{ overflow-x: auto; }}
</style>
</head>
<body>
<main>
<h1>Capacity curves</h1>
<p>The same ramp, seed and crowd against each server kind. A point is a sample (hover for it); the line goes through
each ramp step's mean. A hollow point is a sample where the client itself fell behind (ticks given up, or a client
tick over 50 ms): its server numbers may be the client's.</p>
{charts}<section>
<h2>Per kind</h2>
<div class="scroll"><table>
<tr><th>kind</th><th>most online</th><th>lowest TPS</th><th>worst rtt p99 (ms)</th><th>kicks timeout / refused / other</th><th>client behind</th></tr>
{"".join(summary_rows)}
</table></div>
</section>
<section>
<h2>Every sample</h2>
<div class="scroll"><table>
<tr><th>kind</th>{"".join(f"<th>{html.escape(column)}</th>" for column in columns)}</tr>
{"".join(samples)}
</table></div>
</section>
</main>
</body>
</html>
"""
    with open(argv[1], "w") as handle:
        handle.write(page)


if __name__ == "__main__":
    main(sys.argv)
